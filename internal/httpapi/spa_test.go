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

	for _, path := range []string{"/", "/g/abc", "/dev/upload"} {
		r := get(path)
		if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "<title>Palla</title>") {
			t.Errorf("GET %s: %d %q, want index.html", path, r.Code, r.Body.String())
		}
		if ct := r.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s: Content-Type %q", path, ct)
		}
	}
	if r := get("/assets/x.js"); r.Code != http.StatusOK || r.Body.String() != "console.log(1)" {
		t.Errorf("GET /assets/x.js: %d %q", r.Code, r.Body.String())
	}
	for _, path := range []string{"/api/nope", "/auth/nope", "/img/nope", "/dl/nope"} {
		r := get(path)
		if r.Code != http.StatusNotFound || r.Body.String() != "{\"error\":\"not_found\"}\n" {
			t.Errorf("GET %s: %d %q, want 404 not_found", path, r.Code, r.Body.String())
		}
	}
}

func TestSPANotBuilt(t *testing.T) {
	h := New(Deps{Web: fstest.MapFS{".gitkeep": {}}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != "{\"error\":\"web_not_built\"}\n" {
		t.Errorf("got %d %q, want 503 web_not_built", rec.Code, rec.Body.String())
	}
}
