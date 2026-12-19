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

// After a deploy, an open tab may ask for a hashed asset that no longer exists.
// Answering with index.html (as text/html, 200) makes the browser refuse the
// module and leaves a blank page; a 404 lets it fail cleanly.
func TestSPAMissingAssetIs404(t *testing.T) {
	h := New(Deps{Web: fstest.MapFS{
		"index.html":          {Data: []byte("<title>Palla</title>")},
		"assets/index-new.js": {Data: []byte("new")},
	}})
	for _, method := range []string{"GET", "HEAD"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/assets/index-old.js", nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s missing asset: status = %d, want 404", method, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "<title>") {
			t.Errorf("%s missing asset: served index.html", method)
		}
	}
}

// Vite content-hashes everything under assets/, so those files can be cached
// forever; index.html must always be revalidated so new deploys are picked up.
func TestSPACacheHeaders(t *testing.T) {
	h := New(Deps{Web: fstest.MapFS{
		"index.html":           {Data: []byte("<title>Palla</title>")},
		"assets/index-abc.js":  {Data: []byte("js")},
		"assets/index-abc.css": {Data: []byte("css")},
	}})
	for path, want := range map[string]string{
		"/assets/index-abc.js":  "public, max-age=31536000, immutable",
		"/assets/index-abc.css": "public, max-age=31536000, immutable",
		"/":                     "no-cache",
		"/galleries/abc":        "no-cache",
		"/index.html":           "no-cache",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: status %d", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != want {
			t.Errorf("GET %s: Cache-Control = %q, want %q", path, got, want)
		}
	}
}

// Paths that try to climb out of the web root never reach anything but the app.
func TestSPATraversal(t *testing.T) {
	h := New(Deps{Web: fstest.MapFS{
		"index.html": {Data: []byte("<title>Palla</title>")},
	}})
	for _, path := range []string{"/../go.mod", "/assets/../../go.mod", "/%2e%2e/go.mod", "/..%2fgo.mod"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/", nil)
		req.URL.Path = path
		req.URL.RawPath = ""
		h.ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), "module palla") {
			t.Errorf("GET %s leaked a file outside the web root", path)
		}
	}
}

// The server's own prefixes without a trailing slash are still the server's:
// GET /api must not answer with the web app.
func TestServerPrefixRootsAre404(t *testing.T) {
	h := New(Deps{Web: fstest.MapFS{"index.html": {Data: []byte("<title>Palla</title>")}}})
	for _, path := range []string{"/api", "/auth", "/img", "/dl", "/g"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusNotFound || strings.TrimSpace(rec.Body.String()) != `{"error":"not_found"}` {
			t.Errorf("GET %s: %d %q, want 404 not_found", path, rec.Code, rec.Body.String())
		}
	}
	// Paths that merely start with the same letters are app routes.
	for _, path := range []string{"/apiary", "/authors", "/images", "/dlx", "/gallery"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>") {
			t.Errorf("GET %s: %d, want index.html", path, rec.Code)
		}
	}
}

// Browsers and crawlers ask for files the app doesn't have (favicon.ico,
// robots.txt, apple-touch-icon.png). Those are 404s, not the app page served as
// an icon or a robots file. App routes never end in a file extension.
func TestSPAMissingFileIs404(t *testing.T) {
	h := New(Deps{Web: fstest.MapFS{
		"index.html": {Data: []byte("<title>Palla</title>")},
		"robots.txt": {Data: []byte("User-agent: *")},
	}})
	for _, path := range []string{"/favicon.ico", "/apple-touch-icon.png", "/sitemap.xml", "/galleries/x/photo.jpg"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "<title>") {
			t.Errorf("GET %s: %d, want 404 without index.html", path, rec.Code)
		}
	}
	if rec := httptest.NewRecorder(); true {
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/robots.txt", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "User-agent: *" {
			t.Errorf("GET /robots.txt: %d %q, want the file", rec.Code, rec.Body.String())
		}
	}
	for _, path := range []string{"/", "/galleries/0b7e6a3e-9f2c-4f7e-8a51-2d3c4b5a6f70", "/index.html"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>") {
			t.Errorf("GET %s: %d, want index.html", path, rec.Code)
		}
	}
}
