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
		`data-visitor="true"`, `<span>2</span><span class="fav-word"> favorites</span>`)

	e.expect(t, e.do(ck, "DELETE", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNoContent, "")
	e.expect(t, e.do(ck, "DELETE", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNoContent, "")
	expectPage(t, e.do(ck, "GET", "/g/"+slug, nil), http.StatusOK,
		heartHTML(photos[0], 1, false), heartHTML(photos[1], 2, true),
		`data-visitor="true"`, `<span>1</span><span class="fav-word"> favorite</span>`)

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
	if rec.Body.String() != `{"lastPickAt":null,"visitors":[]}` {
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

	if _, err := e.tx.Exec(ctx, "UPDATE favorites SET created_at=$1", at); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tx.Exec(ctx, "UPDATE favorites SET created_at=$1 WHERE photo_id=$2", at.Add(90*time.Minute), photos[0]); err != nil {
		t.Fatal(err)
	}

	rec = e.do(e.owner, "GET", path, nil)
	e.expect(t, rec, http.StatusOK, "")
	want := `{"lastPickAt":"2026-12-01T11:30:00Z","visitors":[` +
		`{"email":"zed@example.com","since":"2026-12-01T10:00:00Z","photos":[{"id":"` + photos[0] + `","filename":"a.jpg"},{"id":"` + photos[1] + `","filename":"p.jpg"}]},` +
		`{"email":"amy@example.com","since":"2026-12-01T11:00:00Z","photos":[{"id":"` + photos[1] + `","filename":"p.jpg"}]}]}`
	if rec.Body.String() != want {
		t.Errorf("body =\n%s\nwant\n%s", rec.Body, want)
	}

	e.expect(t, e.do(e.other, "GET", path, nil), http.StatusNotFound, "not_found")
	e.expect(t, e.do(nil, "GET", path, nil), http.StatusUnauthorized, "unauthenticated")
	e.expect(t, e.do(e.owner, "GET", "/api/galleries/not-a-uuid/favorites", nil), http.StatusBadRequest, "invalid_request")
}

// The photographer's list, the gallery itself and a saved setting all say how
// many visitors have picks, counting ready photos only.
func TestGalleryPickCount(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.openGallery(t)
	type picks struct {
		PickerCount int     `json:"pickerCount"`
		LastPickAt  *string `json:"lastPickAt"`
	}
	check := func(want int) {
		t.Helper()
		var list struct {
			Galleries []picks `json:"galleries"`
		}
		var one struct {
			Gallery picks `json:"gallery"`
		}
		var patched picks
		decode(t, e.do(e.owner, "GET", "/api/galleries", nil), &list)
		decode(t, e.do(e.owner, "GET", "/api/galleries/"+gid, nil), &one)
		decode(t, e.do(e.owner, "PATCH", "/api/galleries/"+gid, []byte(`{"downloads":true}`), "Content-Type", "application/json"), &patched)
		var favs picks
		decode(t, e.do(e.owner, "GET", "/api/galleries/"+gid+"/favorites", nil), &favs)
		if want > 0 && (favs.LastPickAt == nil || list.Galleries[0].LastPickAt == nil || *favs.LastPickAt != *list.Galleries[0].LastPickAt) {
			t.Errorf("favorites lastPickAt = %v, list has %v", favs.LastPickAt, list.Galleries[0].LastPickAt)
		}
		for where, got := range map[string]picks{"list": list.Galleries[0], "gallery": one.Gallery, "patch": patched} {
			if got.PickerCount != want || (got.LastPickAt != nil) != (want > 0) {
				t.Errorf("%s: pickerCount = %d, lastPickAt set = %v, want %d", where, got.PickerCount, got.LastPickAt != nil, want)
			}
		}
	}

	ana := e.joined(t, slug, gid, "ana@example.com")
	check(0)
	for _, p := range photos {
		e.expect(t, e.do(ana, "PUT", "/g/"+slug+"/favorites/"+p, nil), http.StatusNoContent, "")
	}
	check(1)
	marcus := e.joined(t, slug, gid, "marcus@example.com")
	e.expect(t, e.do(marcus, "PUT", "/g/"+slug+"/favorites/"+photos[0], nil), http.StatusNoContent, "")
	check(2)
	if _, err := e.tx.Exec(context.Background(), "UPDATE photos SET status='missing' WHERE id=$1", photos[0]); err != nil {
		t.Fatal(err)
	}
	check(1)
}

// "New picks" follows the photographer, not the browser: opening Favorites
// clears it until someone picks again.
func TestNewPicks(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.openGallery(t)
	ctx := context.Background()
	newPicks := func() bool {
		t.Helper()
		type picks struct {
			NewPicks bool `json:"newPicks"`
		}
		var list struct {
			Galleries []picks `json:"galleries"`
		}
		var one struct {
			Gallery picks `json:"gallery"`
		}
		decode(t, e.do(e.owner, "GET", "/api/galleries", nil), &list)
		decode(t, e.do(e.owner, "GET", "/api/galleries/"+gid, nil), &one)
		if list.Galleries[0] != one.Gallery {
			t.Errorf("list says %+v, gallery says %+v", list.Galleries[0], one.Gallery)
		}
		return one.Gallery.NewPicks
	}
	seen := func(c *http.Cookie, at string, status int, code string) {
		t.Helper()
		rec := e.do(c, "POST", "/api/galleries/"+gid+"/favorites/seen", []byte(`{"lastPickAt":`+at+`}`), "Content-Type", "application/json")
		e.expect(t, rec, status, code)
	}
	// pick makes a pick at a moment finer than a millisecond, which has to
	// survive the trip through the browser.
	pick := func(c *http.Cookie, photo string, at time.Time) string {
		t.Helper()
		e.expect(t, e.do(c, "PUT", "/g/"+slug+"/favorites/"+photo, nil), http.StatusNoContent, "")
		if _, err := e.tx.Exec(ctx, "UPDATE favorites SET created_at=$1 WHERE photo_id=$2", at, photo); err != nil {
			t.Fatal(err)
		}
		var favs struct {
			LastPickAt string `json:"lastPickAt"`
		}
		decode(t, e.do(e.owner, "GET", "/api/galleries/"+gid+"/favorites", nil), &favs)
		return `"` + favs.LastPickAt + `"`
	}

	ana := e.joined(t, slug, gid, "ana@example.com")
	if newPicks() {
		t.Error("new picks before anyone picked")
	}
	first := pick(ana, photos[0], time.Date(2026, 12, 1, 10, 0, 0, 123456000, time.UTC))
	if !newPicks() {
		t.Error("a first pick isn't new")
	}
	seen(e.other, first, http.StatusNotFound, "not_found")
	seen(nil, first, http.StatusUnauthorized, "unauthenticated")
	seen(e.owner, `null`, http.StatusBadRequest, "invalid_request")
	if !newPicks() {
		t.Error("a refused request marked the picks as seen")
	}
	seen(e.owner, first, http.StatusNoContent, "")
	if newPicks() {
		t.Error("seen picks are still new")
	}
	second := pick(ana, photos[1], time.Date(2026, 12, 1, 10, 0, 0, 123457000, time.UTC))
	if !newPicks() {
		t.Error("a later pick isn't new")
	}
	seen(e.owner, second, http.StatusNoContent, "")
	seen(e.owner, first, http.StatusNoContent, "")
	if newPicks() {
		t.Error("an older moment made seen picks new again")
	}
	// A moment in the future counts as now, so it can't hide later picks.
	seen(e.owner, `"2999-01-01T00:00:00Z"`, http.StatusNoContent, "")
	pick(ana, photos[0], time.Now().Add(time.Hour))
	if !newPicks() {
		t.Error("a moment in the future hid a later pick")
	}
}
