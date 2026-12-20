package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

const (
	ownOrigin     = "http://localhost:5173"
	foreignOrigin = "https://evil.example"
)

// writeRequests are one write per route family, each valid apart from Origin.
func writeRequests(t *testing.T, e *env) map[string]func(origin string) *httptest.ResponseRecorder {
	t.Helper()
	gid, slug, photos := e.openGallery(t)
	rec := e.do(e.owner, "POST", "/api/galleries/"+gid+"/photos", []byte(registerBody))
	e.expect(t, rec, http.StatusCreated, "")
	var r struct {
		PhotoID string `json:"photoId"`
	}
	decode(t, rec, &r)
	photo := r.PhotoID
	visitor := e.joined(t, slug, gid, "guest@example.com")
	_, lockedSlug, _ := e.passwordGallery(t)

	return map[string]func(string) *httptest.ResponseRecorder{
		"create gallery": func(o string) *httptest.ResponseRecorder {
			return e.do(e.owner, "POST", "/api/galleries", []byte(`{"title":"x"}`), "Origin", o)
		},
		"put size": func(o string) *httptest.ResponseRecorder {
			return e.do(e.owner, "PUT", "/api/photos/"+photo+"/sizes/s", jpegBody, "Content-Type", "image/jpeg", "Origin", o)
		},
		"patch gallery": func(o string) *httptest.ResponseRecorder {
			return e.do(e.owner, "PATCH", "/api/galleries/"+gid, []byte(`{"downloads":false}`), "Origin", o)
		},
		"delete photo": func(o string) *httptest.ResponseRecorder {
			return e.do(e.owner, "DELETE", "/api/photos/"+photo, nil, "Origin", o)
		},
		"logout": func(o string) *httptest.ResponseRecorder {
			return e.do(e.owner, "POST", "/auth/logout", nil, "Origin", o)
		},
		"unlock": func(o string) *httptest.ResponseRecorder {
			return e.unlock(nil, lockedSlug, galleryPassword, "Origin", o)
		},
		"visitor": func(o string) *httptest.ResponseRecorder {
			return e.do(nil, "POST", "/g/"+slug+"/visitor", []byte(`{"email":"other@example.com"}`), "Origin", o)
		},
		"favorite": func(o string) *httptest.ResponseRecorder {
			return e.do(visitor, "PUT", "/g/"+slug+"/favorites/"+photos[0], nil, "Origin", o)
		},
	}
}

func TestOriginAllowsOwnSite(t *testing.T) {
	for _, origin := range []string{ownOrigin, "HTTP://LOCALHOST:5173"} {
		t.Run(origin, func(t *testing.T) {
			e := newEnv(t)
			for name, req := range writeRequests(t, e) {
				rec := req(origin)
				if rec.Code == http.StatusForbidden || rec.Code >= 500 || rec.Code == http.StatusBadRequest {
					t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
				}
			}
		})
	}
}

func TestOriginRefusesOtherSites(t *testing.T) {
	e := newEnv(t)
	for name, req := range writeRequests(t, e) {
		rec := req(foreignOrigin)
		if name == "unlock" {
			expectPage(t, rec, http.StatusForbidden, "This request came from another site.")
			if len(rec.Result().Cookies()) != 0 {
				t.Errorf("refused unlock set cookies %v", rec.Header()["Set-Cookie"])
			}
			continue
		}
		e.expect(t, rec, http.StatusForbidden, "bad_origin")
	}
}

func TestOriginRefusalSpendsNoUnlockAttempt(t *testing.T) {
	e := newEnv(t)
	_, slug, _ := e.passwordGallery(t)
	for i := 0; i < 10; i++ {
		expectPage(t, e.unlock(nil, slug, "wrong-password", "Origin", foreignOrigin), http.StatusForbidden, "This request came from another site.")
	}
	expectPage(t, e.unlock(nil, slug, "wrong-password"), http.StatusUnauthorized, wrongText)
}

func TestOriginDefaultPorts(t *testing.T) {
	cases := []struct {
		public, origin string
		want           int
	}{
		{"https://gallery.example:443", "https://gallery.example", http.StatusNoContent},
		{"https://gallery.example", "https://gallery.example:443", http.StatusNoContent},
		{"http://gallery.example:80", "http://gallery.example", http.StatusNoContent},
		{"https://gallery.example", "https://gallery.example:8443", http.StatusForbidden},
		{"https://gallery.example", "http://gallery.example", http.StatusForbidden},
		{"https://gallery.example", "null", http.StatusForbidden},
	}
	for _, c := range cases {
		u, err := url.Parse(c.public)
		if err != nil {
			t.Fatal(err)
		}
		h := New(Deps{PublicURL: u, Sessions: nil})
		req := httptest.NewRequest("POST", "/auth/logout", nil)
		req.Header.Set("Origin", c.origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req) // past the check, logout fails with Sessions unset
		got := rec.Code
		if c.want == http.StatusForbidden && got != http.StatusForbidden {
			t.Errorf("PUBLIC_URL %s, Origin %s: %d, want 403", c.public, c.origin, got)
		}
		if c.want != http.StatusForbidden && got == http.StatusForbidden {
			t.Errorf("PUBLIC_URL %s, Origin %s: refused, want allowed", c.public, c.origin)
		}
	}
}

func TestOriginMissing(t *testing.T) {
	e := newEnv(t)
	hdr := func(h ...string) []string { return append([]string{"Origin", ""}, h...) }
	e.expect(t, e.do(e.owner, "POST", "/api/galleries", []byte(`{"title":"x"}`), hdr()...), http.StatusCreated, "")
	for _, site := range []string{"same-origin", "none"} {
		e.expect(t, e.do(e.owner, "POST", "/api/galleries", []byte(`{"title":"x"}`), hdr("Sec-Fetch-Site", site)...), http.StatusCreated, "")
	}
	for _, site := range []string{"cross-site", "same-site"} {
		e.expect(t, e.do(e.owner, "POST", "/api/galleries", []byte(`{"title":"x"}`), hdr("Sec-Fetch-Site", site)...), http.StatusForbidden, "bad_origin")
	}
}

func TestGetIsNotOriginChecked(t *testing.T) {
	e := newEnv(t)
	e.expect(t, e.do(e.owner, "GET", "/api/me", nil, "Origin", foreignOrigin), http.StatusOK, "")
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	_, slug, photos := e.openGallery(t)
	for _, path := range []string{"/healthz", "/api/me", "/g/" + slug, "/img/" + photos[0] + "/s", "/", "/api/galleries"} {
		rec := e.do(e.owner, "GET", path, nil)
		for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "same-origin"} {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s %s = %q, want %q (status %d)", path, k, got, v, rec.Code)
			}
		}
	}
}
