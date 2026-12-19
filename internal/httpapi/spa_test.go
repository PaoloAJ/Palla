package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPA(t *testing.T) {
	webFS := fstest.MapFS{
		"index.html":  {Data: []byte("<!doctype html><title>Palla</title>")},
		"assets/x.js": {Data: []byte("console.log(1)")},
	}
	h := New(Deps{Web: webFS})
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}

	for _, path := range []string{"/", "/galleries/abc"} {
		r := get(path)
		if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "<title>Palla</title>") {
			t.Errorf("GET %s: %d %q, want index.html", path, r.Code, r.Body.String())
		}
		if ct := r.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s: Content-Type %q", path, ct)
		}
		if cc := r.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("GET %s: Cache-Control %q, want no-cache", path, cc)
		}
	}
	if r := get("/assets/x.js"); r.Code != http.StatusOK || r.Body.String() != "console.log(1)" {
		t.Errorf("GET /assets/x.js: %d %q", r.Code, r.Body.String())
	} else if cc := r.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("GET /assets/x.js: Cache-Control %q, want immutable", cc)
	}
	for _, path := range []string{"/api/nope", "/auth/nope", "/img/nope", "/dl/nope", "/g/abc", "/g/abc/extra"} {
		r := get(path)
		if r.Code != http.StatusNotFound || strings.TrimSpace(r.Body.String()) != `{"error":"not_found"}` {
			t.Errorf("GET %s: %d %q, want 404 not_found", path, r.Code, r.Body.String())
		}
	}
}

func TestSPANotBuilt(t *testing.T) {
	h := New(Deps{Web: fstest.MapFS{".gitkeep": {}}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusServiceUnavailable || strings.TrimSpace(rec.Body.String()) != `{"error":"web_not_built"}` {
		t.Errorf("got %d %q, want 503 web_not_built", rec.Code, rec.Body.String())
	}
}

func TestUnknownRoutesAndMethodsAreJSON(t *testing.T) {
	h := New(Deps{Web: fstest.MapFS{"index.html": {Data: []byte("<title>Palla</title>")}}})
	for _, tc := range []struct {
		method, path string
		status       int
		code         string
	}{
		{"POST", "/api/nope", http.StatusNotFound, "not_found"},
		{"POST", "/", http.StatusNotFound, "not_found"},
		{"DELETE", "/g/abc", http.StatusNotFound, "not_found"},
		{"POST", "/healthz", http.StatusMethodNotAllowed, "method_not_allowed"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.status || strings.TrimSpace(rec.Body.String()) != `{"error":"`+tc.code+`"}` {
			t.Errorf("%s %s: got %d %q, want %d %s", tc.method, tc.path, rec.Code, rec.Body.String(), tc.status, tc.code)
		}
	}
}
