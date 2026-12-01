package streaming_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/media"
	"github.com/Klear-project/Eiga/internal/scanner"
	"github.com/Klear-project/Eiga/internal/streaming"
)

func setupStreamingEnv(t *testing.T) (*streaming.Handler, *auth.Service, *database.DB, string, string, string) {
	t.Helper()
	tmp := t.TempDir()
	moviesDir := filepath.Join(tmp, "Movies")
	if err := os.MkdirAll(moviesDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create 4096-byte predictable payload
	payload := bytes.Repeat([]byte("0123456789abcdef"), 256)
	videoPath := filepath.Join(moviesDir, "Sample.mp4")
	if err := os.WriteFile(videoPath, payload, 0644); err != nil {
		t.Fatal(err)
	}

	srtContent := "\xef\xbb\xbf1\r\n00:01:20,000 --> 00:01:23,500\r\nHello world!\r\n\r\n2\r\n00:01:25,100 --> 00:01:27,000\r\nLine two\r\n"
	srtPath := filepath.Join(moviesDir, "Sample.en.srt")
	if err := os.WriteFile(srtPath, []byte(srtContent), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(tmp, "stream.db")},
		Libraries: map[string]config.LibraryConfig{
			"movies": {Enabled: true, Name: "Movies", Type: "movies", Path: moviesDir},
		},
		Media: config.MediaConfig{
			CachePath:       filepath.Join(tmp, "cache"),
			MaxCacheGB:      1,
			DownloadEnabled: true,
			TokenSecret:     "stream-secret",
		},
	}

	db, err := database.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	authSvc := auth.NewService(db, cfg.Media.TokenSecret)
	user, sess, err := authSvc.SetupAdmin("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	sc := scanner.NewScanner(db, cfg.Libraries)
	if err := sc.ScanLibrary("movies"); err != nil {
		t.Fatal(err)
	}

	mediaID := media.GenerateMediaID("movies", "Sample.mp4")
	subs := scanner.DiscoverSubtitles(videoPath)
	if len(subs) != 1 {
		t.Fatalf("expected 1 subtitle, got %d", len(subs))
	}

	h := streaming.NewHandler(cfg, db, authSvc)
	return h, authSvc, db, mediaID, subs[0].ID, sess.Token + "|" + user.ID
}

func TestServeMedia_RangeRequest(t *testing.T) {
	h, _, _, mediaID, _, sessUser := setupStreamingEnv(t)
	sessToken := strings.Split(sessUser, "|")[0]

	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{id}", h.ServeMedia)

	req := httptest.NewRequest(http.MethodGet, "/media/"+mediaID, nil)
	req.AddCookie(&http.Cookie{Name: "eiga_session", Value: sessToken})
	req.Header.Set("Range", "bytes=0-1023")

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Range"); got != "bytes 0-1023/4096" {
		t.Errorf("unexpected Content-Range: %q", got)
	}
	if rec.Body.Len() != 1024 {
		t.Errorf("expected 1024 bytes, got %d", rec.Body.Len())
	}
}

func TestServeMedia_Authentication(t *testing.T) {
	h, authSvc, _, mediaID, _, sessUser := setupStreamingEnv(t)
	parts := strings.Split(sessUser, "|")
	sessToken, userID := parts[0], parts[1]

	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{id}", h.ServeMedia)

	// No auth -> 401
	req := httptest.NewRequest(http.MethodGet, "/media/"+mediaID, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 without auth, got %d", rec.Code)
	}

	// Invalid token -> 401
	req = httptest.NewRequest(http.MethodGet, "/media/"+mediaID+"?token=badtoken", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 with bad token, got %d", rec.Code)
	}

	// Valid ephemeral token -> 200
	tok, err := authSvc.GenerateStreamToken(userID, mediaID, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/media/"+mediaID+"?token="+tok, nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 with valid stream token, got %d", rec.Code)
	}

	// Valid session cookie -> 200
	req = httptest.NewRequest(http.MethodGet, "/media/"+mediaID, nil)
	req.AddCookie(&http.Cookie{Name: "eiga_session", Value: sessToken})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 with valid session cookie, got %d", rec.Code)
	}
}

func TestServeMedia_PathTraversalPrevention(t *testing.T) {
	h, _, db, _, _, sessUser := setupStreamingEnv(t)
	sessToken := strings.Split(sessUser, "|")[0]

	// Insert malicious media_items row attempting path traversal outside library root
	now := time.Now().UTC()
	_, err := db.Exec(`
		INSERT INTO media_items (id, library_id, parent_id, type, title, relative_path, created_at, updated_at)
		VALUES (?, ?, '', 'movie', 'Evil', ?, ?, ?)
	`, "evil123", "movies", "../../etc/passwd", now, now)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{id}", h.ServeMedia)

	req := httptest.NewRequest(http.MethodGet, "/media/evil123", nil)
	req.AddCookie(&http.Cookie{Name: "eiga_session", Value: sessToken})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden for path traversal relative_path, got %d", rec.Code)
	}
}

func TestServeSubtitle_SRTConversion(t *testing.T) {
	h, authSvc, _, mediaID, subID, sessUser := setupStreamingEnv(t)
	userID := strings.Split(sessUser, "|")[1]

	tok, err := authSvc.GenerateStreamToken(userID, mediaID, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{id}/subtitles/{sub_id}", h.ServeSubtitle)

	req := httptest.NewRequest(http.MethodGet, "/media/"+mediaID+"/subtitles/"+subID+"?token="+tok, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/vtt; charset=utf-8" {
		t.Errorf("unexpected Content-Type: %q", ct)
	}
	body := rec.Body.String()
	if !strings.HasPrefix(body, "WEBVTT\n\n") {
		t.Errorf("expected WEBVTT header, got %q", body)
	}
	if !strings.Contains(body, "00:01:20.000 --> 00:01:23.500") {
		t.Errorf("expected dot timestamps in WebVTT output, got %q", body)
	}
	if !strings.Contains(body, "Hello world!") {
		t.Errorf("expected subtitle text in WebVTT output, got %q", body)
	}
}

func TestServeDownload(t *testing.T) {
	h, _, _, mediaID, _, sessUser := setupStreamingEnv(t)
	sessToken := strings.Split(sessUser, "|")[0]

	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{id}", h.ServeMedia)

	req := httptest.NewRequest(http.MethodGet, "/media/"+mediaID+"?download=true", nil)
	req.AddCookie(&http.Cookie{Name: "eiga_session", Value: sessToken})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	disp := rec.Header().Get("Content-Disposition")
	if !strings.Contains(disp, "attachment") || !strings.Contains(disp, `filename="Sample.mp4"`) {
		t.Errorf("unexpected Content-Disposition: %q", disp)
	}
	if rec.Body.Len() != 4096 {
		t.Errorf("expected full 4096 bytes, got %d", rec.Body.Len())
	}
}
