package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Regression test: "/" used to hit http.FileServer via "/index.html",
// which redirected to "./" — back to "/" — producing an infinite
// redirect loop (ERR_TOO_MANY_REDIRECTS) in the browser.
func TestHandlerNoRedirectLoop(t *testing.T) {
	h := Handler()

	for _, path := range []string{"/", "/index.html"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: got status %d, want 200", path, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Errorf("GET %s: unexpected redirect Location %q", path, loc)
		}
	}
}

func TestHandlerServesAssets(t *testing.T) {
	h := Handler()

	for _, path := range []string{"/app.js", "/style.css"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: got status %d, want 200", path, rec.Code)
		}
	}
}
