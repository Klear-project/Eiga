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
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/server"
)

func setupTestServer(t *testing.T) (*server.Server, *database.DB) {
	t.Helper()
	cfg := config.DefaultConfig()
	dbPath := filepath.Join(t.TempDir(), "server_test.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	authSvc := auth.NewService(db, "test-secret")
	srv := server.NewServer(cfg, db, authSvc)
	return srv, db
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
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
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
	srv, db := setupTestServer(t)

	// 1. GET /api/auth/status -> has_users: false
	rec := doJSONRequest(t, srv, http.MethodGet, "/api/auth/status", nil, nil, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/status expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var statusResp struct {
		HasUsers bool `json:"has_users"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if statusResp.HasUsers {
		t.Fatal("expected has_users=false initially")
	}

	// 2. GET /api/auth/me unauthenticated -> 401
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/auth/me", nil, nil, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/auth/me unauthenticated expected 401, got %d", rec.Code)
	}

	// 3. POST /api/auth/setup -> creates admin & sets HttpOnly eiga_session cookie
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/setup", map[string]string{
		"username": "admin",
		"password": "password123",
	}, nil, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/auth/setup expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	sessCookie := findCookie(rec.Result().Cookies(), "eiga_session")
	if sessCookie == nil || sessCookie.Value == "" {
		t.Fatal("expected eiga_session cookie to be set")
	}
	if !sessCookie.HttpOnly {
		t.Error("expected eiga_session cookie to be HttpOnly")
	}
	if sessCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("expected SameSite=Lax, got %v", sessCookie.SameSite)
	}

	// 4. GET /api/auth/status -> has_users: true
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/auth/status", nil, nil, false)
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !statusResp.HasUsers {
		t.Fatal("expected has_users=true after setup")
	}

	// 5. GET /api/auth/me authenticated -> returns user
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/auth/me", nil, []*http.Cookie{sessCookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/me expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var meResp struct {
		User auth.User `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &meResp); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if meResp.User.Username != "admin" || !meResp.User.IsAdmin {
		t.Errorf("unexpected /api/auth/me user: %+v", meResp.User)
	}

	// 6. POST /api/auth/logout -> clears cookie and removes session from DB
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/logout", nil, []*http.Cookie{sessCookie}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/logout expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	cleared := findCookie(rec.Result().Cookies(), "eiga_session")
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("expected cleared eiga_session cookie with MaxAge < 0, got %+v", cleared)
	}

	var sessionCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&sessionCount); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessionCount != 0 {
		t.Errorf("expected 0 sessions in DB after logout, got %d", sessionCount)
	}

	// Using old cookie after logout returns 401
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/auth/me", nil, []*http.Cookie{sessCookie}, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", rec.Code)
	}
}

func TestAuthEndpoints_RegisterLoginAndCSRF(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Setup admin first
	rec := doJSONRequest(t, srv, http.MethodPost, "/api/auth/setup", map[string]string{
		"username": "admin",
		"password": "password123",
	}, nil, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d", rec.Code)
	}

	// CSRF protection: POST without X-Requested-With or Sec-Fetch-Site must be rejected with 403
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "admin",
		"password": "password123",
	}, nil, false)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden without CSRF header, got %d", rec.Code)
	}

	// Sec-Fetch-Site: same-origin should pass CSRF check
	req := httptest.NewRequest(http.MethodPost, "/api/auth/register", bytes.NewBufferString(`{"username":"viewer","password":"viewerpass"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/auth/register expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Cross-site Sec-Fetch-Site must be rejected even with X-Requested-With
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"viewer","password":"viewerpass"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for cross-site Sec-Fetch-Site, got %d", rec.Code)
	}

	// Valid login
	rec = doJSONRequest(t, srv, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "viewer",
		"password": "viewerpass",
	}, nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/login expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if findCookie(rec.Result().Cookies(), "eiga_session") == nil {
		t.Error("expected eiga_session cookie on login")
	}
}
