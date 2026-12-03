package server_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/library"
	"github.com/Klear-project/Eiga/internal/server"
	"github.com/Klear-project/Eiga/internal/subtitles"
)

func makeZip(t *testing.T, name, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSubtitleHandlers_SearchDownloadAndConfig(t *testing.T) {
	tmp := t.TempDir()
	mediaRoot := filepath.Join(tmp, "Media")
	moviesDir := filepath.Join(mediaRoot, "Movies")
	if err := os.MkdirAll(moviesDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moviesDir, "Inception.mp4"), []byte("video"), 0644); err != nil {
		t.Fatal(err)
	}

	zipData := makeZip(t, "Inception.srt", "1\n00:00:01,000 --> 00:00:02,000\nDownloaded cue\n")
	ssMux := http.NewServeMux()
	ssMux.HandleFunc("/api/v1/movies/search", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"movieId": 7, "title": "Inception"}}})
	})
	ssMux.HandleFunc("/api/v1/subtitles", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"subtitleId": 88, "language": "english", "releaseName": "Inception.WEB"}}})
	})
	ssMux.HandleFunc("/api/v1/subtitles/88/download", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipData)
	})
	ssSrv := httptest.NewServer(ssMux)
	defer ssSrv.Close()

	cfg := config.DefaultConfig()
	cfg.Database.Path = filepath.Join(tmp, "sub.db")
	cfg.Media.Root = mediaRoot
	cfg.Media.CachePath = filepath.Join(tmp, "remux-cache")
	cfg.Subtitles.CachePath = filepath.Join(tmp, "sub-cache")
	cfg.Subtitles.OpenSubtitles.APIKey = "secret-os-key"
	cfg.Subtitles.OpenSubtitles.Password = "secret-os-pass"
	cfg.Subtitles.SubSource.APIKey = "secret-ss-key"
	cfg.Plugins.Enabled = false

	store, err := auth.OpenWithSecret(cfg.Database.Path, "secret")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	libMgr, err := library.NewManagerWithCache(cfg.Media.Root, nil, cfg.Subtitles.CachePath)
	if err != nil {
		t.Fatal(err)
	}

	srv := server.NewServer(cfg, store, libMgr)
	ssClient := subtitles.NewSubSourceClient(cfg.Subtitles.SubSource)
	ssClient.BaseURL = ssSrv.URL + "/api/v1"
	srv.Subtitles = subtitles.NewManagerWithProviders(nil, ssClient)

	// Register non-admin user? First user is admin, second user is non-admin; verify non-admin can also search/download.
	_ = doJSONRequest(t, srv, http.MethodPost, "/api/auth/register", map[string]string{"username": "admin", "password": "password123"}, nil, true)
	cfg.Auth.AllowRegistration = true
	rec := doJSONRequest(t, srv, http.MethodPost, "/api/auth/register", map[string]string{"username": "viewer", "password": "password123"}, nil, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register viewer failed: %d %s", rec.Code, rec.Body.String())
	}
	viewerCookie := findCookie(rec.Result().Cookies(), "eiga_session")

	// /api/config must never leak secrets.
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/config", nil, []*http.Cookie{viewerCookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/config failed: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret-os-key") || strings.Contains(rec.Body.String(), "secret-ss-key") || strings.Contains(rec.Body.String(), "secret-os-pass") {
		t.Fatalf("GET /api/config leaked subtitle secrets: %s", rec.Body.String())
	}

	// Search subtitles.
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/subtitles/search?path=movies/Inception.mp4&language=en", nil, []*http.Cookie{viewerCookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/subtitles/search failed: %d %s", rec.Code, rec.Body.String())
	}
	var searchResp struct {
		Results []subtitles.SearchResult `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &searchResp); err != nil {
		t.Fatal(err)
	}
	if len(searchResp.Results) != 1 || searchResp.Results[0].ID != "88" {
		t.Fatalf("unexpected search results: %+v", searchResp.Results)
	}

	// Download subtitle and verify sidecar creation + WebVTT serving.
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/subtitles/download", map[string]string{
		"media_path": "movies/Inception.mp4",
		"provider":   "subsource",
		"id":         "88",
		"language":   "en",
	}, []*http.Cookie{viewerCookie}, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/subtitles/download failed: %d %s", rec.Code, rec.Body.String())
	}

	vttReq := httptest.NewRequest(http.MethodGet, "/media/movies/Inception.en.srt", nil)
	vttReq.AddCookie(viewerCookie)
	vttRec := httptest.NewRecorder()
	srv.ServeHTTP(vttRec, vttReq)
	body, _ := io.ReadAll(vttRec.Result().Body)
	if vttRec.Code != http.StatusOK || !strings.HasPrefix(string(body), "WEBVTT") || !strings.Contains(string(body), "Downloaded cue") {
		t.Fatalf("unexpected WebVTT response: status=%d body=%q", vttRec.Code, string(body))
	}
}
