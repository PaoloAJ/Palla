package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestClientGalleryRoutes(t *testing.T) {
	e := newEnv(t)
	gid, photo := e.readyPhoto(t)
	rec := e.do(e.owner, "GET", "/api/galleries/"+gid, nil)
	e.expect(t, rec, http.StatusOK, "")
	var g struct {
		Gallery gotGallery `json:"gallery"`
	}
	decode(t, rec, &g)
	if g.Gallery.Slug == "" {
		t.Fatalf("gallery detail = %s", rec.Body)
	}

	rec = e.do(nil, "GET", "/g/"+g.Gallery.Slug, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("GET /g/slug: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, want := range []string{"<h1>Wedding</h1>", "/img/" + photo + "/s", "1 photo by "} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GET /g/slug body missing %q\n%s", want, rec.Body)
		}
	}

	rec = e.do(nil, "HEAD", "/g/"+g.Gallery.Slug, nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD /g/slug: %d with %d body bytes", rec.Code, rec.Body.Len())
	}

	// The page only answers GET and HEAD; other methods are told so, for a
	// known slug and an unknown one alike, so the answer reveals nothing.
	for _, slug := range []string{g.Gallery.Slug, "unknownslug1"} {
		rec = e.do(nil, "PUT", "/g/"+slug, nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("PUT /g/%s: %d, want 405", slug, rec.Code)
		}
	}

	rec = e.do(nil, "GET", "/g/unknownslug1", nil)
	if rec.Code != http.StatusNotFound || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(rec.Body.String(), "Gallery not found") {
		t.Errorf("GET /g/unknownslug1: %d %q %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
}

// A mistyped or shortened gallery link gets the page, not JSON. The gallery's
// JSON endpoints keep answering their script in JSON.
func TestUnknownGalleryPathsAreHTML404(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/g", "/g/", "/g/unknownslug1/extra", "/g/unknownslug1/favorites"} {
		expectPage(t, e.do(nil, "GET", path, nil), http.StatusNotFound, notFoundText)
		if rec := e.do(nil, "HEAD", path, nil); rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
			t.Errorf("HEAD %s: %d with %d body bytes, want 404 and none", path, rec.Code, rec.Body.Len())
		}
	}
	e.expect(t, e.do(nil, "PUT", "/g/unknownslug1/extra", nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(nil, "GET", "/g/unknownslug1/visitor", nil), http.StatusMethodNotAllowed, "method_not_allowed")
}

func TestPrivacyIsPublic(t *testing.T) {
	e := newEnv(t)
	for _, method := range []string{"GET", "HEAD"} {
		w := e.do(nil, method, "/privacy", nil)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s /privacy = %d %s, want an HTML page", method, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

// The landing page is at / for everyone; a signed-in photographer gets a way
// to their galleries in place of the sign-in links. Both lead to /galleries,
// which explains signing in before it sends anyone to Google.
func TestLandingPage(t *testing.T) {
	e := newEnv(t)
	rec := e.do(nil, "GET", "/", nil)
	expectPage(t, rec, http.StatusOK, "Send the photos.")
	body := rec.Body.String()
	for _, want := range []string{`<a href="/galleries">Get started</a>`, `<a class="start" href="/galleries">Get started</a>`} {
		if !strings.Contains(body, want) {
			t.Errorf("signed out: the page is missing %s", want)
		}
	}
	if strings.Contains(body, "/auth/google") || strings.Contains(body, "our galleries</a>") {
		t.Error("signed out: want no link straight to Google and none that speaks of your galleries")
	}
	if got := rec.Header().Get("X-Robots-Tag"); got != "" {
		t.Errorf("X-Robots-Tag = %q; search engines may list the landing page", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Errorf("Cache-Control = %q; the page depends on who asks", got)
	}

	body = e.do(e.owner, "GET", "/", nil).Body.String()
	if !strings.Contains(body, `<a href="/galleries">Your galleries</a>`) || strings.Contains(body, ">Get started") {
		t.Error("signed in: want links to the galleries and none to sign in")
	}

	rec = e.do(nil, "HEAD", "/", nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD /: %d with %d body bytes", rec.Code, rec.Body.Len())
	}
}
