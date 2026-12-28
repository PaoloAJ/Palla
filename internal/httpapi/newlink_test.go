package httpapi

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"palla/internal/gallery"
)

var h1Re = regexp.MustCompile(`<h1>[^<]*</h1>`)

func TestExpiredIsNotFound(t *testing.T) {
	e := newEnv(t)
	id, slug, photos := e.stockedGallery(t)
	e.setGallery(t, id, "downloads = true")
	ck := e.joined(t, slug, id, "ana@example.com")
	e.setGallery(t, id, "expires_at = now() - interval '1 minute'")
	unknown := "unknownslug1"

	// The page is the unknown slug's page, word for word.
	got := e.do(nil, "GET", "/g/"+slug, nil)
	want := e.do(nil, "GET", "/g/"+unknown, nil)
	expectPage(t, got, http.StatusNotFound, notFoundText)
	if h1Re.FindString(got.Body.String()) != h1Re.FindString(want.Body.String()) || got.Body.String() != want.Body.String() {
		t.Errorf("expired page differs from the unknown page\n%s\nvs\n%s", got.Body, want.Body)
	}

	// Even with the password, or a cookie from before.
	rec := e.unlock(nil, slug, galleryPassword)
	expectPage(t, rec, http.StatusNotFound, notFoundText)
	if len(rec.Result().Cookies()) != 0 {
		t.Errorf("unlock on an expired gallery set cookies %v", rec.Header()["Set-Cookie"])
	}
	expectPage(t, e.do(ck, "GET", "/g/"+slug, nil), http.StatusNotFound, notFoundText)

	e.expect(t, e.join(t, nil, slug, "bo@example.com"), http.StatusNotFound, "not_found")
	e.expect(t, e.do(ck, "PUT", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(ck, "DELETE", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNotFound, "not_found")

	// Downloads.
	expectPage(t, e.do(nil, "GET", "/dl/gallery/"+slug+".zip", nil), http.StatusNotFound, "Gallery not found")
	expectPage(t, e.do(ck, "GET", "/dl/photo/"+photos[0], nil), http.StatusNotFound, "This photo is no longer available.")

	// The owner is a visitor at /g, but keeps the dashboard and their downloads.
	expectPage(t, e.do(e.owner, "GET", "/g/"+slug, nil), http.StatusNotFound, notFoundText)
	e.expect(t, e.do(e.owner, "GET", "/dl/photo/"+photos[0], nil), http.StatusOK, "")
	e.expect(t, e.do(e.owner, "GET", "/dl/gallery/"+slug+".zip", nil), http.StatusOK, "")
	e.expect(t, e.do(e.owner, "GET", "/api/galleries/"+id, nil), http.StatusOK, "")
}

func (e *env) newLink(t *testing.T, id string) gotGallery {
	t.Helper()
	rec := e.do(e.owner, "POST", "/api/galleries/"+id+"/link", nil)
	e.expect(t, rec, http.StatusOK, "")
	var g gotGallery
	decode(t, rec, &g)
	return g
}

func TestNewLink(t *testing.T) {
	e := newEnv(t)
	id, slug, photos := e.openGallery(t)

	g := e.newLink(t, id)
	if g.ID != id || g.Slug == slug || !gallery.ValidSlug(g.Slug) || g.PhotoCount != 2 {
		t.Errorf("gallery = %+v, old slug %q", g, slug)
	}
	expectPage(t, e.do(nil, "GET", "/g/"+slug, nil), http.StatusNotFound, notFoundText)
	expectPage(t, e.do(nil, "GET", "/g/"+g.Slug, nil), http.StatusOK, "/img/"+photos[0]+"/s")
	e.expect(t, e.join(t, nil, slug, "ana@example.com"), http.StatusNotFound, "not_found")

	var got struct {
		Gallery gotGallery `json:"gallery"`
	}
	decode(t, e.do(e.owner, "GET", "/api/galleries/"+id, nil), &got)
	if got.Gallery.Slug != g.Slug {
		t.Errorf("stored slug = %q, want %q", got.Gallery.Slug, g.Slug)
	}

	// Writes need the site's origin like every other.
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/"+id+"/link", nil, "Origin", "https://evil.example"), http.StatusForbidden, "bad_origin")
	// Not signed in, another photographer, unknown or malformed gallery.
	e.expect(t, e.do(nil, "POST", "/api/galleries/"+id+"/link", nil), http.StatusUnauthorized, "unauthenticated")
	e.expect(t, e.do(e.other, "POST", "/api/galleries/"+id+"/link", nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/00000000-0000-0000-0000-000000000001/link", nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(e.owner, "POST", "/api/galleries/nope/link", nil), http.StatusBadRequest, "invalid_request")
	if strings.Contains(e.do(e.owner, "POST", "/api/galleries/"+id+"/link", nil).Body.String(), slug) {
		t.Error("response repeats the old slug")
	}
}

func TestFavoritesSurviveNewLink(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.openGallery(t)
	ck := e.joined(t, slug, gid, "ana@example.com")
	for _, p := range photos {
		e.expect(t, e.do(ck, "PUT", "/g/"+slug+"/favorites/"+p, nil), http.StatusNoContent, "")
	}

	g := e.newLink(t, gid)
	expectPage(t, e.do(ck, "GET", "/g/"+g.Slug, nil), http.StatusOK,
		heartHTML(photos[0], 1, true), heartHTML(photos[1], 2, true),
		`data-visitor="true"`, `<span>2</span><span class="fav-word"> favorites</span>`)
	// The same cookie still hearts on the new link.
	e.expect(t, e.do(ck, "DELETE", "/g/"+g.Slug+"/favorites/"+photos[0], nil), http.StatusNoContent, "")
}
