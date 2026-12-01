package integration_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/media"
	"github.com/Klear-project/Eiga/internal/plugin"
	"github.com/Klear-project/Eiga/internal/server"
)

func TestSecurity_AuditSuite(t *testing.T) {
	tmp := t.TempDir()
	moviesDir := filepath.Join(tmp, "Movies")
	pluginsDir := filepath.Join(tmp, "plugins")
	if err := os.MkdirAll(moviesDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moviesDir, "Test.mp4"), []byte("0123456789"), 0644); err != nil {
		t.Fatal(err)
	}

	// Install a crashing plugin to verify isolation
	crashDir := filepath.Join(pluginsDir, "crash-plugin")
	if err := os.MkdirAll(crashDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(crashDir, "crash.sh"), []byte("#!/bin/sh\nexit 42\n"), 0755); err != nil {
		t.Fatal(err)
	}
	manifestBytes, _ := json.Marshal(plugin.Manifest{
		ID:      "crash-plugin",
		Name:    "Crash Plugin",
		Version: "1.0.0",
		Entry:   "crash.sh",
		Hooks:   []string{"media.scanned", "playback.finish"},
	})
	if err := os.WriteFile(filepath.Join(crashDir, "manifest.json"), manifestBytes, 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(tmp, "sec.db")},
		Libraries: map[string]config.LibraryConfig{
			"movies": {Enabled: true, Name: "Movies", Type: "movies", Path: moviesDir},
		},
		Media:   config.MediaConfig{TokenSecret: "sec-secret", DownloadEnabled: true},
		Plugins: config.PluginsConfig{Enabled: true, Directory: pluginsDir},
	}

	db, err := database.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	authSvc := auth.NewService(db, cfg.Media.TokenSecret)
	srv := server.NewServer(cfg, db, authSvc)

	// Setup admin user
	plainPass := "SuperSecretPass!99"
	req := httptest.NewRequest(http.MethodPost, "/api/auth/setup", bytes.NewBufferString(`{"username":"admin","password":"`+plainPass+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "Eiga")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}

	var sessCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "eiga_session" {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatal("missing eiga_session cookie")
	}

	// 1. Path traversal on /media/... rejected with 400 or 403
	req = httptest.NewRequest(http.MethodGet, "/media/..%2f..%2fetc/passwd", nil)
	req.AddCookie(sessCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
		t.Errorf("expected 400 or 403 for path traversal, got %d", rec.Code)
	}

	// 2. Unauthenticated media stream rejected with 401
	_ = srv.Scanner.ScanLibrary("movies")
	movieID := media.GenerateMediaID("movies", "Test.mp4")

	req = httptest.NewRequest(http.MethodGet, "/media/"+movieID, nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for unauthenticated media stream, got %d", rec.Code)
	}

	// 3. Password hash in SQLite uses bcrypt and does not contain plaintext
	var storedPassHash string
	if err := db.QueryRow(`SELECT password_hash FROM users WHERE username = 'admin'`).Scan(&storedPassHash); err != nil {
		t.Fatal(err)
	}
	if storedPassHash == plainPass || !strings.HasPrefix(storedPassHash, "$2") {
		t.Errorf("expected bcrypt hash in DB, got %q", storedPassHash)
	}

	// 4. Session token stored as SHA-256 hex hash (64 chars, != plaintext)
	var storedSessHash string
	if err := db.QueryRow(`SELECT token_hash FROM sessions LIMIT 1`).Scan(&storedSessHash); err != nil {
		t.Fatal(err)
	}
	if storedSessHash == sessCookie.Value || len(storedSessHash) != 64 {
		t.Errorf("expected 64-char SHA-256 hash in sessions table, got len=%d", len(storedSessHash))
	}

	// 5. Plugin crash isolation: triggering playback.finish with crashing plugin must not crash or fail request
	progressBody := `{"media_id":"` + movieID + `","position":950,"duration":1000}`
	req = httptest.NewRequest(http.MethodPost, "/api/progress", bytes.NewBufferString(progressBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "Eiga")
	req.AddCookie(sessCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK despite crashing plugin, got %d: %s", rec.Code, rec.Body.String())
	}
}
