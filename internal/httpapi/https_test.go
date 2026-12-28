package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/fstest"
)

func httpsSite() http.Handler {
	return New(Deps{PublicURL: &url.URL{Scheme: "https", Host: "palla.example"}, Web: fstest.MapFS{
		"index.html":     {Data: []byte("app")},
		"assets/x-ab.js": {Data: []byte("js")},
	}})
}

func TestPlainHTTPRedirects(t *testing.T) {
	site := httpsSite()
	for _, tc := range []struct {
		name, method, target, remote, proto, want string
	}{
		{"page", "GET", "/g/abc?x=1&y=%2F", "127.0.0.1:5", "http", "https://palla.example/g/abc?x=1&y=%2F"},
		{"head", "HEAD", "/", "[::1]:5", "http", "https://palla.example/"},
		{"not another site", "GET", "//evil.example/x", "127.0.0.1:5", "http", "https://palla.example//evil.example/x"},
		{"already https", "GET", "/healthz", "127.0.0.1:5", "https", ""},
		{"no proxy", "GET", "/healthz", "127.0.0.1:5", "", ""},
		{"header from elsewhere", "GET", "/healthz", "192.0.2.1:5", "http", ""},
	} {
		r := httptest.NewRequest(tc.method, "/", nil)
		r.RequestURI = tc.target
		u, err := url.ParseRequestURI(tc.target)
		if err != nil {
			t.Fatal(err)
		}
		r.URL, r.RemoteAddr, r.Host = u, tc.remote, "evil.example"
		if tc.proto != "" {
			r.Header.Set("X-Forwarded-Proto", tc.proto)
		}
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, r)
		wantStatus := http.StatusOK
		if tc.want != "" {
			wantStatus = http.StatusPermanentRedirect
		}
		if rec.Code != wantStatus || rec.Header().Get("Location") != tc.want {
			t.Errorf("%s: %d %q, want %d %q", tc.name, rec.Code, rec.Header().Get("Location"), wantStatus, tc.want)
		}
	}
}

func TestStrictTransportSecurity(t *testing.T) {
	r := httptest.NewRequest("GET", "/healthz", nil)
	rec := httptest.NewRecorder()
	httpsSite().ServeHTTP(rec, r)
	if got := rec.Header().Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Errorf("https site: %q", got)
	}
	// A site served over http, as in development, must not lock itself out,
	// and has nowhere to redirect to.
	r.RemoteAddr = "127.0.0.1:5"
	r.Header.Set("X-Forwarded-Proto", "http")
	rec = httptest.NewRecorder()
	New(Deps{PublicURL: testPublicURL}).ServeHTTP(rec, r)
	if got := rec.Header().Get("Strict-Transport-Security"); got != "" || rec.Code != http.StatusOK {
		t.Errorf("http site: %q, %d", got, rec.Code)
	}
}

// A CDN may keep an answer that doesn't say, even a 404.
func TestNothingIsCachedByDefault(t *testing.T) {
	site := httpsSite()
	for path, want := range map[string]string{
		"/assets/gone.js": "no-store",
		"/api/galleries":  "no-store",
		"/healthz":        "no-store",
		"/img/x/y":        "no-store",
		"/assets/x-ab.js": "public, max-age=31536000, immutable",
		"/galleries":      "no-cache",
	} {
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if got := rec.Header().Get("Cache-Control"); got != want {
			t.Errorf("%s (%d): Cache-Control = %q, want %q", path, rec.Code, got, want)
		}
	}
}
