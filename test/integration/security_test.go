package integration_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/library"
	"github.com/Klear-project/Eiga/internal/plugin"
	"github.com/Klear-project/Eiga/internal/server"
)

func TestSecurity_AuditSuite(t *testing.T) {
	tmp := t.TempDir()
	mediaRoot := filepath.Join(tmp, "Media")
	moviesDir := filepath.Join(mediaRoot, "Movies")
	pluginsDir := filepath.Join(tmp, "plugins")
	if err := os.MkdirAll(moviesDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moviesDir, "Test.mp4"), []byte("0123456789"), 0644); err != nil {
		t.Fatal(err)
	}

	// Install a crashing plugin to verify isolation.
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
		Hooks:   []string{"on_scan_complete", "on_media_progress"},
	})
	if err := os.WriteFile(filepath.Join(crashDir, "manifest.json"), manifestBytes, 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig()
	cfg.Database.Path = filepath.Join(tmp, "sec.db")
	cfg.Media.Root = mediaRoot
	cfg.Media.CachePath = filepath.Join(tmp, "remux-cache")
	cfg.Auth.TokenSecret = "sec-secret"
	cfg.Plugins.Enabled = true
	cfg.Plugins.Directory = pluginsDir

	store, err := auth.OpenWithSecret(cfg.Database.Path, cfg.Auth.TokenSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	libMgr, err := library.NewManager(cfg.Media.Root, nil)
	if err != nil {
		t.Fatal(err)
	}

	srv := server.NewServer(cfg, store, libMgr)

	// Setup admin user.
	plainPass := "SuperSecretPass!99"
	req := httptest.NewRequest(http.MethodPost, "/api/auth/register", bytes.NewBufferString(`{"username":"admin","password":"`+plainPass+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "Eiga")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup register failed: %d %s", rec.Code, rec.Body.String())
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

	// 1. Path traversal on /media/... rejected with 400 or 403.
	req = httptest.NewRequest(http.MethodGet, "/media/..%2f..%2fetc/passwd", nil)
	req.AddCookie(sessCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
		t.Errorf("expected 400 or 403 for path traversal, got %d", rec.Code)
	}

	// 2. Unauthenticated media stream rejected with 401.
	req = httptest.NewRequest(http.MethodGet, "/media/movies/Test.mp4", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for unauthenticated media stream, got %d", rec.Code)
	}

	// 3-4. Verify bcrypt password hash & SHA-256 session token hash in SQLite.
	db, err := sql.Open("sqlite", cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var storedPassHash string
	if err := db.QueryRow(`SELECT password_hash FROM users WHERE username = 'admin'`).Scan(&storedPassHash); err != nil {
		t.Fatal(err)
	}
	if storedPassHash == plainPass || !strings.HasPrefix(storedPassHash, "$2") {
		t.Errorf("expected bcrypt hash in DB, got %q", storedPassHash)
	}

	var storedSessHash string
	if err := db.QueryRow(`SELECT token_hash FROM sessions LIMIT 1`).Scan(&storedSessHash); err != nil {
		t.Fatal(err)
	}
	if storedSessHash == sessCookie.Value || len(storedSessHash) != 64 {
		t.Errorf("expected 64-char SHA-256 hash in sessions table, got len=%d", len(storedSessHash))
	}

	// 5. Plugin crash isolation: triggering on_media_progress with crashing plugin must not fail request.
	progressBody := `{"media_path":"movies/Test.mp4","position_seconds":950,"duration_seconds":1000}`
	req = httptest.NewRequest(http.MethodPost, "/api/progress", bytes.NewBufferString(progressBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "Eiga")
	req.AddCookie(sessCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Errorf("expected 204 No Content despite crashing plugin, got %d: %s", rec.Code, rec.Body.String())
	}
}
