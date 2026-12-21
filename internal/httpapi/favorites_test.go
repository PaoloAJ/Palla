package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// openGallery makes a gallery with two ready photos and returns its ID, slug
// and photo IDs.
func (e *env) openGallery(t *testing.T) (id, slug string, photos []string) {
	t.Helper()
	id, first := e.readyPhoto(t)
	second := e.dbPhoto(t, id, "ready")
	rec := e.do(e.owner, "GET", "/api/galleries/"+id, nil)
	e.expect(t, rec, http.StatusOK, "")
	var g struct {
		Gallery gotGallery `json:"gallery"`
	}
	decode(t, rec, &g)
	return id, g.Gallery.Slug, []string{first, second}
}

func (e *env) join(t *testing.T, c *http.Cookie, slug, email string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email})
	return e.do(c, "POST", "/g/"+slug+"/visitor", body, "Content-Type", "application/json")
}

func visitorCookie(t *testing.T, rec *httptest.ResponseRecorder, galleryID string) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == "palla_v_"+galleryID {
			return c
		}
	}
	t.Fatalf("no palla_v_%s cookie in %v", galleryID, rec.Header()["Set-Cookie"])
	return nil
}

// joined joins slug as email and returns the visitor cookie.
func (e *env) joined(t *testing.T, slug, galleryID, email string) *http.Cookie {
	t.Helper()
	rec := e.join(t, nil, slug, email)
	e.expect(t, rec, http.StatusOK, "")
	return visitorCookie(t, rec, galleryID)
}

func heartHTML(photoID string, n int, pressed bool) string {
	p := "false"
	if pressed {
		p = "true"
	}
	return `<button type="button" class="heart" data-photo="` + photoID + `" aria-pressed="` + p + `" aria-label="Favorite photo ` + strconv.Itoa(n) + `" hidden></button>`
}

func TestFavoritesFlow(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.openGallery(t)

	rec := e.join(t, nil, slug, "  Ana@Example.COM ")
	e.expect(t, rec, http.StatusOK, "")
	if rec.Body.String() != `{"email":"ana@example.com","favorites":[]}` {
		t.Errorf("join body = %s", rec.Body)
	}
	ck := visitorCookie(t, rec, gid)
	if !ck.HttpOnly || ck.Path != "/" || ck.SameSite != http.SameSiteLaxMode || ck.MaxAge != 365*24*60*60 {
		t.Errorf("visitor cookie = %+v", ck)
	}

	for _, p := range photos {
		e.expect(t, e.do(ck, "PUT", "/g/"+slug+"/favorites/"+p, nil), http.StatusNoContent, "")
	}
	// Setting again is fine.
	e.expect(t, e.do(ck, "PUT", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNoContent, "")

	expectPage(t, e.do(ck, "GET", "/g/"+slug, nil), http.StatusOK,
		heartHTML(photos[0], 1, true), heartHTML(photos[1], 2, true),
		`data-visitor="true"`, `>Favorites (2)</button>`)

	e.expect(t, e.do(ck, "DELETE", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNoContent, "")
	e.expect(t, e.do(ck, "DELETE", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNoContent, "")
	expectPage(t, e.do(ck, "GET", "/g/"+slug, nil), http.StatusOK,
		heartHTML(photos[0], 1, false), heartHTML(photos[1], 2, true),
		`data-visitor="true"`, `>Favorites (1)</button>`)

	// Joining again from another browser finds the same picks.
	rec = e.join(t, nil, slug, "ana@example.com")
	e.expect(t, rec, http.StatusOK, "")
	if rec.Body.String() != `{"email":"ana@example.com","favorites":["`+photos[1]+`"]}` {
		t.Errorf("rejoin body = %s", rec.Body)
	}

	// Without a visitor the hearts are there, unpressed, and there's no count.
	rec = e.do(nil, "GET", "/g/"+slug, nil)
	expectPage(t, rec, http.StatusOK, heartHTML(photos[1], 2, false))
	if strings.Contains(rec.Body.String(), "data-visitor") {
		t.Errorf("count shown without a visitor")
	}
}

func TestJoinErrors(t *testing.T) {
	e := newEnv(t)
	_, slug, _ := e.openGallery(t)

	for _, body := range []string{`{"email":"nope"}`, `{"email":"Ana <ana@x.com>"}`, `{}`, `not json`, `{"email":"` + strings.Repeat("a", 5000) + `@x.com"}`} {
		rec := e.do(nil, "POST", "/g/"+slug+"/visitor", []byte(body), "Content-Type", "application/json")
		e.expect(t, rec, http.StatusBadRequest, "invalid_request")
		if len(rec.Result().Cookies()) != 0 {
			t.Errorf("%s: set cookies %v", body, rec.Header()["Set-Cookie"])
		}
	}
	e.expect(t, e.join(t, nil, "unknownslug1", "ana@example.com"), http.StatusNotFound, "not_found")
	e.expect(t, e.join(t, nil, "../etc", "ana@example.com"), http.StatusNotFound, "not_found")
}

func TestFavoriteWithoutVisitor(t *testing.T) {
	e := newEnv(t)
	_, slug, photos := e.openGallery(t)
	for _, m := range []string{"PUT", "DELETE"} {
		e.expect(t, e.do(nil, m, "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusUnauthorized, "visitor_required")
		// The owner is no visitor until they join.
		e.expect(t, e.do(e.owner, m, "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusUnauthorized, "visitor_required")
	}
	forged := &http.Cookie{Name: "palla_v_x", Value: "x"}
	e.expect(t, e.do(forged, "PUT", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusUnauthorized, "visitor_required")
}

func TestVisitorCookieFromOtherGallery(t *testing.T) {
	e := newEnv(t)
	gidA, slugA, _ := e.openGallery(t)
	gidB, slugB, photosB := e.openGallery(t)
	ck := e.joined(t, slugA, gidA, "ana@example.com")

	e.expect(t, e.do(ck, "PUT", "/g/"+slugB+"/favorites/"+photosB[0], nil), http.StatusUnauthorized, "visitor_required")
	// Renamed to gallery B's cookie, the signature no longer matches.
	renamed := &http.Cookie{Name: "palla_v_" + gidB, Value: ck.Value}
	e.expect(t, e.do(renamed, "PUT", "/g/"+slugB+"/favorites/"+photosB[0], nil), http.StatusUnauthorized, "visitor_required")
	rec := e.do(renamed, "GET", "/g/"+slugB, nil)
	expectPage(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), "data-visitor") {
		t.Errorf("gallery B page shows a visitor from gallery A")
	}
}

func TestFavoritePhotoScope(t *testing.T) {
	e := newEnv(t)
	gid, slug, _ := e.openGallery(t)
	_, _, otherPhotos := e.openGallery(t)
	uploading := e.dbPhoto(t, gid, "uploading")
	ck := e.joined(t, slug, gid, "ana@example.com")
	for _, p := range []string{otherPhotos[0], uploading, "00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
		e.expect(t, e.do(ck, "PUT", "/g/"+slug+"/favorites/"+p, nil), http.StatusNotFound, "not_found")
	}
	e.expect(t, e.do(ck, "PUT", "/g/unknownslug1/favorites/"+otherPhotos[0], nil), http.StatusNotFound, "not_found")
}

func TestVisitorRowDeleted(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.openGallery(t)
	ck := e.joined(t, slug, gid, "ana@example.com")
	if _, err := e.tx.Exec(context.Background(), "DELETE FROM gallery_visitors WHERE gallery_id=$1", gid); err != nil {
		t.Fatal(err)
	}
	e.expect(t, e.do(ck, "PUT", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusUnauthorized, "visitor_required")
	rec := e.do(ck, "GET", "/g/"+slug, nil)
	expectPage(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), "data-visitor") {
		t.Errorf("page shows a deleted visitor")
	}
}

func TestFavoritesOnLockedGallery(t *testing.T) {
	e := newEnv(t)
	gid, slug, photo := e.passwordGallery(t)

	e.expect(t, e.join(t, nil, slug, "ana@example.com"), http.StatusForbidden, "locked")
	e.expect(t, e.join(t, nil, slug, "nope"), http.StatusForbidden, "locked")

	access := accessCookie(t, e.unlock(nil, slug, galleryPassword), gid)
	rec := e.join(t, access, slug, "ana@example.com")
	e.expect(t, rec, http.StatusOK, "")
	ck := visitorCookie(t, rec, gid)

	// A visitor cookie alone doesn't get past the password.
	e.expect(t, e.do(ck, "PUT", "/g/"+slug+"/favorites/"+photo, nil), http.StatusForbidden, "locked")
	e.expect(t, e.do(ck, "DELETE", "/g/"+slug+"/favorites/"+photo, nil), http.StatusForbidden, "locked")
	e.expect(t, e.do(nil, "PUT", "/g/"+slug+"/favorites/"+photo, nil), http.StatusForbidden, "locked")

	both := func(method string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/g/"+slug+"/favorites/"+photo, nil)
		req.AddCookie(access)
		req.AddCookie(ck)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}
	e.expect(t, both("PUT"), http.StatusNoContent, "")

	// The owner may join their own locked gallery.
	e.expect(t, e.join(t, e.owner, slug, "owner@example.com"), http.StatusOK, "")
}

func TestFavoritesOnExpiredGallery(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.openGallery(t)
	ck := e.joined(t, slug, gid, "ana@example.com")
	e.setGallery(t, gid, "expires_at = now() - interval '1 minute'")
	e.expect(t, e.join(t, nil, slug, "ana@example.com"), http.StatusNotFound, "not_found")
	e.expect(t, e.do(ck, "PUT", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(nil, "DELETE", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNotFound, "not_found")
}

func TestOwnerFavoritesJSON(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.openGallery(t)
	path := "/api/galleries/" + gid + "/favorites"

	rec := e.do(e.owner, "GET", path, nil)
	e.expect(t, rec, http.StatusOK, "")
	if rec.Body.String() != `{"visitors":[]}` {
		t.Errorf("empty body = %s", rec.Body)
	}

	zed := e.joined(t, slug, gid, "zed@example.com")
	amy := e.joined(t, slug, gid, "amy@example.com")
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i, email := range []string{"zed@example.com", "amy@example.com"} {
		if _, err := e.tx.Exec(ctx, "UPDATE gallery_visitors SET created_at=$1 WHERE email=$2", at.Add(time.Duration(i)*time.Hour), email); err != nil {
			t.Fatal(err)
		}
	}
	// zed picks the second photo before the first; the listing follows gallery order.
	for _, f := range []struct {
		c *http.Cookie
		p string
	}{{zed, photos[1]}, {zed, photos[0]}, {amy, photos[1]}} {
		e.expect(t, e.do(f.c, "PUT", "/g/"+slug+"/favorites/"+f.p, nil), http.StatusNoContent, "")
	}

	rec = e.do(e.owner, "GET", path, nil)
	e.expect(t, rec, http.StatusOK, "")
	want := `{"visitors":[` +
		`{"email":"zed@example.com","since":"2026-12-01T10:00:00Z","photos":[{"id":"` + photos[0] + `","filename":"a.jpg"},{"id":"` + photos[1] + `","filename":"p.jpg"}]},` +
		`{"email":"amy@example.com","since":"2026-12-01T11:00:00Z","photos":[{"id":"` + photos[1] + `","filename":"p.jpg"}]}]}`
	if rec.Body.String() != want {
		t.Errorf("body =\n%s\nwant\n%s", rec.Body, want)
	}

	e.expect(t, e.do(e.other, "GET", path, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(nil, "GET", path, nil), http.StatusUnauthorized, "unauthenticated")
	e.expect(t, e.do(e.owner, "GET", "/api/galleries/not-a-uuid/favorites", nil), http.StatusBadRequest, "invalid_request")
}
