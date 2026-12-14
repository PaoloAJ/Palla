package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"palla/internal/google"
)

func TestSignInRoutesMounted(t *testing.T) {
	h := New(Deps{SignIn: &google.SignIn{OAuth: google.NewOAuthConfig("id", "secret", "http://localhost:5173")}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/auth/google", nil))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "https://accounts.google.com/") {
		t.Errorf("GET /auth/google: %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/auth/google/callback?state=x", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("GET /auth/google/callback without state cookie: %d, want 400", rec.Code)
	}
}
