package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/library"
	"github.com/Klear-project/Eiga/internal/server"
)

func TestE2E_FullUserWorkflow(t *testing.T) {
	tmp := t.TempDir()
	mediaRoot := filepath.Join(tmp, "Media")
	movieFolder := filepath.Join(mediaRoot, "Movies", "Movie (2020)")
	if err := os.MkdirAll(movieFolder, 0755); err != nil {
		t.Fatal(err)
	}
	moviePayload := bytes.Repeat([]byte("ABCDEFGH"), 64) // 512 bytes
	if err := os.WriteFile(filepath.Join(movieFolder, "Movie.mp4"), moviePayload, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movieFolder, "Movie.en.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nSubtitle line\n"), 0644); err != nil {
		t.Fatal(err)
	}

	seasonDir := filepath.Join(mediaRoot, "TV Shows", "Show", "Season 01")
	if err := os.MkdirAll(seasonDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seasonDir, "S01E01.mp4"), []byte("ep1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seasonDir, "S01E02.mp4"), []byte("ep2"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig()
	cfg.Database.Path = filepath.Join(tmp, "e2e.db")
	cfg.Media.Root = mediaRoot
	cfg.Media.CachePath = filepath.Join(tmp, "cache")
	cfg.Auth.TokenSecret = "e2e-secret"
	cfg.Plugins.Enabled = false

	store, err := auth.OpenWithSecret(cfg.Database.Path, cfg.Auth.TokenSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	libMgr, err := library.NewManager(cfg.Media.Root, cfg.Media.CategoryOverrides())
	if err != nil {
		t.Fatal(err)
	}

	srv := server.NewServer(cfg, store, libMgr)
	ts := httptest.NewServer(srv)
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	postJSON := func(path string, body any) *http.Response {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "Eiga")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("POST %s failed: %v", path, err)
		}
		return resp
	}

	// 1. Register initial admin user, logout, and login again.
	resp := postJSON("/api/auth/register", map[string]string{"username": "admin", "password": "password123"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup register expected 201, got %d", resp.StatusCode)
	}
	resp = postJSON("/api/auth/logout", map[string]any{})
	resp.Body.Close()
	resp = postJSON("/api/auth/login", map[string]string{"username": "admin", "password": "password123"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login expected 200, got %d", resp.StatusCode)
	}

	// 2. Fetch library and verify movie + TV episodes + discovered subtitle.
	libResp, err := client.Get(ts.URL + "/api/library")
	if err != nil {
		t.Fatal(err)
	}
	var lib library.Library
	if err := json.NewDecoder(libResp.Body).Decode(&lib); err != nil {
		t.Fatal(err)
	}
	libResp.Body.Close()
	if len(lib.Movies) != 1 || len(lib.TV) != 1 {
		t.Fatalf("unexpected library counts: movies=%d tv=%d", len(lib.Movies), len(lib.TV))
	}
	movieMedia := lib.Movies[0].Videos[0]
	if len(movieMedia.Subtitles) != 1 {
		t.Fatalf("expected 1 subtitle, got %d", len(movieMedia.Subtitles))
	}

	// 3. Request Range stream bytes=0-100 -> 206 Partial Content.
	rangeReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/media/"+movieMedia.Path, nil)
	rangeReq.Header.Set("Range", "bytes=0-100")
	rangeResp, err := client.Do(rangeReq)
	if err != nil {
		t.Fatal(err)
	}
	rangeBytes, _ := io.ReadAll(rangeResp.Body)
	rangeResp.Body.Close()
	if rangeResp.StatusCode != http.StatusPartialContent || len(rangeBytes) != 101 {
		t.Fatalf("expected 206 with 101 bytes, got status=%d len=%d", rangeResp.StatusCode, len(rangeBytes))
	}

	// 4. Verify ephemeral stream token works without session cookie.
	tokResp, err := client.Get(ts.URL + "/api/media/stream-token?path=" + url.QueryEscape(movieMedia.Path))
	if err != nil {
		t.Fatal(err)
	}
	var tokData struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(tokResp.Body).Decode(&tokData)
	tokResp.Body.Close()
	if tokData.Token == "" {
		t.Fatal("expected non-empty stream token")
	}

	anonClient := &http.Client{}
	anonMediaResp, err := anonClient.Get(ts.URL + "/media/" + movieMedia.Path + "?token=" + url.QueryEscape(tokData.Token))
	if err != nil {
		t.Fatal(err)
	}
	anonMediaResp.Body.Close()
	if anonMediaResp.StatusCode != http.StatusOK {
		t.Fatalf("tokenized media stream expected 200, got %d", anonMediaResp.StatusCode)
	}

	// 5. Verify SRT-to-WebVTT subtitle conversion.
	vttResp, err := client.Get(ts.URL + "/media/" + movieMedia.Subtitles[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	vttBytes, _ := io.ReadAll(vttResp.Body)
	vttResp.Body.Close()
	if !strings.HasPrefix(string(vttBytes), "WEBVTT") {
		t.Fatalf("expected WEBVTT subtitle, got %q", string(vttBytes))
	}

	// 6. Save watch progress 500/1000 -> verify progress & history.
	resp = postJSON("/api/progress", map[string]any{"media_path": movieMedia.Path, "position_seconds": 500, "duration_seconds": 1000})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("save progress expected 204, got %d", resp.StatusCode)
	}

	progResp, err := client.Get(ts.URL + "/api/progress")
	if err != nil {
		t.Fatal(err)
	}
	var progMap map[string]auth.Progress
	_ = json.NewDecoder(progResp.Body).Decode(&progMap)
	progResp.Body.Close()
	if p, ok := progMap[movieMedia.Path]; !ok || p.PositionSeconds != 500 || p.Completed {
		t.Fatalf("unexpected progress entry: %+v", progMap)
	}

	// 7. Mark 95% watched -> completed = true.
	resp = postJSON("/api/progress", map[string]any{"media_path": movieMedia.Path, "position_seconds": 950, "duration_seconds": 1000})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("save progress 95%% expected 204, got %d", resp.StatusCode)
	}

	histResp, err := client.Get(ts.URL + "/api/history")
	if err != nil {
		t.Fatal(err)
	}
	var hist []auth.Progress
	_ = json.NewDecoder(histResp.Body).Decode(&hist)
	histResp.Body.Close()
	if len(hist) != 1 || !hist[0].Completed {
		t.Fatalf("expected 1 completed history item, got %+v", hist)
	}

	// 8. Add new movie and trigger POST /api/libraries/scan -> picked up dynamically.
	if err := os.WriteFile(filepath.Join(mediaRoot, "Movies", "Arrival.mkv"), []byte("mkv"), 0644); err != nil {
		t.Fatal(err)
	}
	resp = postJSON("/api/libraries/scan", map[string]any{})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rescan expected 200, got %d", resp.StatusCode)
	}
	libResp, err = client.Get(ts.URL + "/api/library")
	if err != nil {
		t.Fatal(err)
	}
	lib = library.Library{}
	_ = json.NewDecoder(libResp.Body).Decode(&lib)
	libResp.Body.Close()
	if len(lib.Movies) != 2 {
		t.Fatalf("expected 2 movies after rescan, got %d", len(lib.Movies))
	}
}
