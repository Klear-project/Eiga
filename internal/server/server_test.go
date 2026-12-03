package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/library"
	"github.com/Klear-project/Eiga/internal/server"
)

func setupTestServer(t *testing.T) (*server.Server, *auth.Store) {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Database.Path = filepath.Join(tmp, "server_test.db")
	cfg.Media.Root = filepath.Join(tmp, "Media")
	cfg.Media.CachePath = filepath.Join(tmp, "remux-cache")
	cfg.Plugins.Enabled = false

	store, err := auth.OpenWithSecret(cfg.Database.Path, "test-secret")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	libMgr, err := library.NewManager(cfg.Media.Root, nil)
	if err != nil {
		t.Fatalf("open library: %v", err)
	}

	return server.NewServer(cfg, store, libMgr), store
}

func doJSONRequest(t *testing.T, handler http.Handler, method, path string, body any, cookies []*http.Cookie, withCSRF bool) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if withCSRF {
		req.Header.Set("X-Requested-With", "Eiga")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestAuthEndpoints_StatusSetupMeLogout(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 1. GET /api/auth/status -> setup_required: true, allow_registration: false
	rec := doJSONRequest(t, srv, http.MethodGet, "/api/auth/status", nil, nil, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/status expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var statusResp struct {
		SetupRequired     bool `json:"setup_required"`
		AllowRegistration bool `json:"allow_registration"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !statusResp.SetupRequired || statusResp.AllowRegistration {
		t.Fatalf("unexpected initial status: %+v", statusResp)
	}

	// 2. GET /api/auth/me unauthenticated -> 401
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/auth/me", nil, nil, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/auth/me unauthenticated expected 401, got %d", rec.Code)
	}

	// 3. POST /api/auth/register for first user -> creates admin & sets HttpOnly eiga_session cookie
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/register", map[string]string{
		"username": "admin",
		"password": "password123",
	}, nil, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/auth/register expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	sessCookie := findCookie(rec.Result().Cookies(), "eiga_session")
	if sessCookie == nil || sessCookie.Value == "" || !sessCookie.HttpOnly || sessCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected session cookie: %+v", sessCookie)
	}

	// 4. GET /api/auth/status -> setup_required: false
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/auth/status", nil, nil, false)
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if statusResp.SetupRequired {
		t.Fatal("expected setup_required=false after first user")
	}

	// 5. GET /api/auth/me authenticated -> returns admin user
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/auth/me", nil, []*http.Cookie{sessCookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/me expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var meUser auth.User
	if err := json.Unmarshal(rec.Body.Bytes(), &meUser); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if meUser.Username != "admin" || !meUser.IsAdmin {
		t.Errorf("unexpected /api/auth/me user: %+v", meUser)
	}

	// 6. POST /api/auth/logout -> clears cookie & invalidates session
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/logout", nil, []*http.Cookie{sessCookie}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/logout expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	cleared := findCookie(rec.Result().Cookies(), "eiga_session")
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("expected cleared eiga_session cookie with MaxAge < 0, got %+v", cleared)
	}

	rec = doJSONRequest(t, srv, http.MethodGet, "/api/auth/me", nil, []*http.Cookie{sessCookie}, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", rec.Code)
	}
}

func TestAuthEndpoints_RegistrationLockAndCSRF(t *testing.T) {
	srv, _ := setupTestServer(t)

	// First user succeeds even with AllowRegistration=false.
	rec := doJSONRequest(t, srv, http.MethodPost, "/api/auth/register", map[string]string{
		"username": "admin",
		"password": "password123",
	}, nil, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("first register failed: %d", rec.Code)
	}
	adminCookie := findCookie(rec.Result().Cookies(), "eiga_session")

	// Public registration by unauthenticated client must return 403 when AllowRegistration=false.
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/register", map[string]string{
		"username": "intruder",
		"password": "password123",
	}, nil, true)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when registration is closed, got %d: %s", rec.Code, rec.Body.String())
	}

	// CSRF protection: POST without X-Requested-With or Sec-Fetch-Site must be rejected with 403.
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "admin",
		"password": "password123",
	}, nil, false)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden without CSRF header, got %d", rec.Code)
	}

	// Admin can create an additional user even when AllowRegistration=false.
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/register", map[string]string{
		"username": "viewer",
		"password": "viewerpass",
	}, []*http.Cookie{adminCookie}, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin register expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Cross-site Sec-Fetch-Site must be rejected even with X-Requested-With.
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"viewer","password":"viewerpass"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("X-Requested-With", "Eiga")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for cross-site Sec-Fetch-Site, got %d", rec.Code)
	}

	// Valid login for viewer.
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "viewer",
		"password": "viewerpass",
	}, nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/login expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}
