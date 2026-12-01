package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStaticServing_SPAAndAssets(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 1. GET / returns index.html with <title>Eiga</title>
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("GET / expected text/html Content-Type, got %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "<title>Eiga</title>") {
		t.Errorf("GET / missing <title>Eiga</title>")
	}

	// 2. GET /css/style.css returns CSS
	req = httptest.NewRequest(http.MethodGet, "/css/style.css", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /css/style.css expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/css") {
		t.Errorf("GET /css/style.css expected text/css, got %q", ct)
	}

	// 3. Unmatched non-API path falls back to index.html
	req = httptest.NewRequest(http.MethodGet, "/some/spa/route", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>Eiga</title>") {
		t.Errorf("SPA fallback failed: status=%d", rec.Code)
	}

	// 4. Unmatched /api/ path must return 404, not SPA index.html
	req = httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected 404 for unknown API route, got %d", rec.Code)
	}
}
