package subtitles_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/subtitles"
)

func buildTestZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestOpenSubtitlesClient_SearchAndDownload(t *testing.T) {
	var loginCalls atomic.Int32
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/subtitles", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Api-Key") != "os-key" || r.Header.Get("User-Agent") != "Eiga v1.0" {
			http.Error(w, "missing headers", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{
				"id": "10",
				"attributes": map[string]any{
					"language":         "en",
					"download_count":   420,
					"hearing_impaired": false,
					"release":          "Inception.2010.1080p",
					"feature_details":  map[string]any{"title": "Inception"},
					"files":            []map[string]any{{"file_id": 777, "file_name": "Inception.en.srt"}},
				},
			}},
		})
	})
	mux.HandleFunc("/api/v1/login", func(w http.ResponseWriter, r *http.Request) {
		loginCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":    "jwt-secret-token",
			"base_url": "api.opensubtitles.com",
		})
	})
	mux.HandleFunc("/api/v1/download", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer jwt-secret-token" {
			http.Error(w, "missing jwt", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"link":      srvURL + "/dl/777.srt",
			"file_name": "Inception.en.srt",
		})
	})
	mux.HandleFunc("/dl/777.srt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\nDream within a dream\n"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	client := subtitles.NewOpenSubtitlesClient(config.OpenSubtitlesConfig{
		APIKey:    "os-key",
		UserAgent: "Eiga v1.0",
		Username:  "user",
		Password:  "pass",
	})
	client.BaseURL = srv.URL + "/api/v1"

	results, err := client.Search(context.Background(), subtitles.SearchQuery{Query: "Inception", Language: "en"})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(results) != 1 || results[0].ID != "777" || results[0].Language != "en" {
		t.Fatalf("unexpected search results: %+v", results)
	}

	dl, err := client.Download(context.Background(), "777", "en")
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	if dl.Format != "srt" || !strings.Contains(string(dl.Data), "Dream within a dream") {
		t.Fatalf("unexpected download: %+v", dl)
	}
	if loginCalls.Load() != 1 {
		t.Fatalf("expected 1 login call, got %d", loginCalls.Load())
	}

	// Second download reuses cached JWT without logging in again.
	if _, err := client.Download(context.Background(), "777", "en"); err != nil {
		t.Fatalf("second Download failed: %v", err)
	}
	if loginCalls.Load() != 1 {
		t.Fatalf("expected cached JWT reuse (1 login), got %d", loginCalls.Load())
	}
}

func TestOpenSubtitlesClient_RequiresCredsForDownload(t *testing.T) {
	client := subtitles.NewOpenSubtitlesClient(config.OpenSubtitlesConfig{APIKey: "only-key"})
	if _, err := client.Download(context.Background(), "123", "en"); err == nil {
		t.Fatal("expected error when username/password are missing for download")
	}
}

func TestSubSourceClient_SearchAndZipDownload(t *testing.T) {
	zipPayload := buildTestZip(t, map[string]string{
		"../../evil.srt":        "nope",
		"Inception.English.srt": "1\n00:00:02,000 --> 00:00:03,000\nSubSource cue\n",
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/movies/search", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "ss-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"movieId": 55, "title": "Inception"}},
		})
	})
	mux.HandleFunc("/api/v1/subtitles", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("movieId") != "55" {
			http.Error(w, "bad movieId", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{
				"subtitleId":    999,
				"language":      "english",
				"releaseName":   "Inception.BluRay",
				"downloadCount": 88,
			}},
		})
	})
	mux.HandleFunc("/api/v1/subtitles/999/download", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "ss-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(zipPayload)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := subtitles.NewSubSourceClient(config.SubSourceConfig{APIKey: "ss-key"})
	client.BaseURL = srv.URL + "/api/v1"

	mgr := subtitles.NewManagerWithProviders(nil, client)
	results, warnings := mgr.Search(context.Background(), subtitles.SearchQuery{Query: "Inception", Language: "en"})
	if len(warnings) != 0 || len(results) != 1 || results[0].ID != "999" {
		t.Fatalf("unexpected SubSource search: results=%+v warnings=%v", results, warnings)
	}

	dl, err := mgr.Download(context.Background(), "subsource", "999", "en")
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	if dl.Format != "srt" || !strings.Contains(string(dl.Data), "SubSource cue") {
		t.Fatalf("unexpected SubSource download: %+v", dl)
	}
}

func TestOpenSubtitlesHash(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sample.mp4")
	if err := os.WriteFile(p, bytes.Repeat([]byte{0x42}, 131072), 0644); err != nil {
		t.Fatal(err)
	}
	h, err := subtitles.OpenSubtitlesHash(p)
	if err != nil || len(h) != 16 {
		t.Fatalf("OpenSubtitlesHash = (%q, %v), want 16-char hex", h, err)
	}
}
