package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"palla/internal/gallery"
)

const galleryPassword = "hunter22"

// passwordGallery makes a gallery with one ready photo and a password.
func (e *env) passwordGallery(t *testing.T) (id, slug, photo string) {
	t.Helper()
	id, photo = e.readyPhoto(t)
	rec := e.do(e.owner, "PATCH", "/api/galleries/"+id, []byte(`{"password":"`+galleryPassword+`"}`))
	e.expect(t, rec, http.StatusOK, "")
	var g gotGallery
	decode(t, rec, &g)
	return id, g.Slug, photo
}

func (e *env) unlock(c *http.Cookie, slug, password string, hdr ...string) *httptest.ResponseRecorder {
	body := url.Values{"password": {password}}.Encode()
	hdr = append([]string{"Content-Type", "application/x-www-form-urlencoded"}, hdr...)
	return e.do(c, "POST", "/g/"+slug+"/unlock", []byte(body), hdr...)
}

func accessCookie(t *testing.T, rec *httptest.ResponseRecorder, galleryID string) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == "palla_ga_"+galleryID {
			return c
		}
	}
	t.Fatalf("no palla_ga_%s cookie in %v", galleryID, rec.Header()["Set-Cookie"])
	return nil
}

func expectPage(t *testing.T, rec *httptest.ResponseRecorder, status int, subs ...string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want an HTML page", ct)
	}
	for _, s := range subs {
		if !strings.Contains(rec.Body.String(), s) {
			t.Errorf("body missing %q\n%s", s, rec.Body)
		}
	}
}

const (
	lockedText   = "This gallery is protected."
	wrongText    = "That password isn&#39;t right."
	limitedText  = "Too many attempts. Try again in a minute."
	notFoundText = "Gallery not found"
)

func TestUnlockFlow(t *testing.T) {
	e := newEnv(t)
	id, slug, photo := e.passwordGallery(t)
	img := "/img/" + photo + "/s"

	expectPage(t, e.do(nil, "GET", "/g/"+slug, nil), http.StatusOK, lockedText)
	e.expect(t, e.do(nil, "GET", img, nil), http.StatusNotFound, "not_found")

	rec := e.unlock(nil, slug, "wrong-password")
	expectPage(t, rec, http.StatusUnauthorized, lockedText, `<p class="error" role="alert">`+wrongText+`</p>`, `action="/g/`+slug+`/unlock"`)
	if len(rec.Result().Cookies()) != 0 {
		t.Errorf("wrong password set cookies %v", rec.Header()["Set-Cookie"])
	}

	rec = e.unlock(nil, slug, galleryPassword)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/g/"+slug {
		t.Fatalf("right password: %d Location %q", rec.Code, rec.Header().Get("Location"))
	}
	ck := accessCookie(t, rec, id)
	if !ck.HttpOnly || ck.Path != "/" || ck.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie flags = %+v", ck)
	}

	expectPage(t, e.do(ck, "GET", "/g/"+slug, nil), http.StatusOK, "<h1>Wedding</h1>", "/img/"+photo+"/s", "1 photo by ")
	e.expect(t, e.do(ck, "GET", img, nil), http.StatusOK, "")
	e.expect(t, e.do(nil, "GET", img, nil), http.StatusNotFound, "not_found")

	// A cookie for this gallery means nothing on another password gallery.
	_, slug2, photo2 := e.passwordGallery(t)
	expectPage(t, e.do(ck, "GET", "/g/"+slug2, nil), http.StatusOK, lockedText)
	e.expect(t, e.do(ck, "GET", "/img/"+photo2+"/s", nil), http.StatusNotFound, "not_found")
}

func TestPasswordChangeRevokesCookie(t *testing.T) {
	e := newEnv(t)
	id, slug, photo := e.passwordGallery(t)
	e.setGallery(t, id, "downloads = true")
	e.stock("file-"+photo, []byte("original-bytes"))
	ck := accessCookie(t, e.unlock(nil, slug, galleryPassword), id)
	expectPage(t, e.do(ck, "GET", "/g/"+slug, nil), http.StatusOK, "/img/"+photo+"/s")
	e.expect(t, e.do(ck, "GET", "/dl/photo/"+photo, nil), http.StatusOK, "")

	newPw := "something-else"
	gid := uuid.MustParse(id)
	_, err := e.svc.UpdateSettings(context.Background(), e.ownerID, gid, gallery.SettingsPatch{Password: gallery.Optional[string]{Set: true, Value: &newPw}})
	if err != nil {
		t.Fatal(err)
	}
	expectPage(t, e.do(ck, "GET", "/g/"+slug, nil), http.StatusOK, lockedText)
	e.expect(t, e.do(ck, "GET", "/img/"+photo+"/s", nil), http.StatusNotFound, "not_found")
	// With downloads on, the refusal is the lock, not downloads-off.
	rec := e.do(ck, "GET", "/dl/photo/"+photo, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/g/"+slug {
		t.Errorf("download with the old cookie: %d Location %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestUnlockRateLimit(t *testing.T) {
	e := newEnv(t)
	_, slug, _ := e.passwordGallery(t)
	_, slug2, _ := e.passwordGallery(t)

	for i := 0; i < 5; i++ {
		expectPage(t, e.unlock(nil, slug, "wrong-password"), http.StatusUnauthorized, wrongText)
	}
	limited := e.unlock(nil, slug, "wrong-password")
	expectPage(t, limited, http.StatusTooManyRequests, lockedText, limitedText)
	if got := limited.Header().Get("Retry-After"); got != "12" {
		t.Errorf("Retry-After = %q, want 12", got)
	}
	e.clock.advance(9 * time.Second)
	limited = e.unlock(nil, slug, "wrong-password")
	expectPage(t, limited, http.StatusTooManyRequests, lockedText, limitedText)
	if got := limited.Header().Get("Retry-After"); got != "3" {
		t.Errorf("Retry-After 9 s later = %q, want 3", got)
	}
	rec := e.unlock(nil, slug, galleryPassword)
	expectPage(t, rec, http.StatusTooManyRequests, limitedText)
	if len(rec.Result().Cookies()) != 0 {
		t.Errorf("limited request set cookies %v", rec.Header()["Set-Cookie"])
	}

	// The limit is per IP and gallery.
	expectPage(t, e.unlock(nil, slug2, "wrong-password"), http.StatusUnauthorized, wrongText)
	expectPage(t, e.unlock(nil, slug, "wrong-password", "RemoteAddr", "203.0.113.9:4000"), http.StatusUnauthorized, wrongText)
}

// Only wrong passwords count against the limit: a visitor who unlocks again
// and again (cleared cookies, several devices behind one IP) isn't locked out.
func TestUnlockLimitCountsOnlyWrongPasswords(t *testing.T) {
	e := newEnv(t)
	_, slug, _ := e.passwordGallery(t)

	for i := 0; i < 10; i++ {
		rec := e.unlock(nil, slug, galleryPassword)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/g/"+slug {
			t.Fatalf("right password %d: %d Location %q", i+1, rec.Code, rec.Header().Get("Location"))
		}
	}
	for i := 0; i < 5; i++ {
		expectPage(t, e.unlock(nil, slug, "wrong-password"), http.StatusUnauthorized, wrongText)
	}
	expectPage(t, e.unlock(nil, slug, "wrong-password"), http.StatusTooManyRequests, limitedText)
}

func TestOwnerSkipsPasswordPage(t *testing.T) {
	e := newEnv(t)
	_, slug, photo := e.passwordGallery(t)
	expectPage(t, e.do(e.owner, "GET", "/g/"+slug, nil), http.StatusOK, "<h1>Wedding</h1>", "/img/"+photo+"/s")
	e.expect(t, e.do(e.owner, "GET", "/img/"+photo+"/s", nil), http.StatusOK, "")

	// Another photographer is a visitor like anyone else.
	expectPage(t, e.do(e.other, "GET", "/g/"+slug, nil), http.StatusOK, lockedText)
	e.expect(t, e.do(e.other, "GET", "/img/"+photo+"/s", nil), http.StatusNotFound, "not_found")
}

func TestUnlockExpiredAndUnknown(t *testing.T) {
	e := newEnv(t)
	id, slug, _ := e.passwordGallery(t)

	expectPage(t, e.unlock(nil, "unknownslug1", galleryPassword), http.StatusNotFound, notFoundText)
	expectPage(t, e.unlock(nil, "bad-slug", galleryPassword), http.StatusNotFound, notFoundText)

	e.setGallery(t, id, "expires_at = now() - interval '1 day'")
	rec := e.unlock(nil, slug, galleryPassword)
	expectPage(t, rec, http.StatusNotFound, notFoundText)
	if strings.Contains(rec.Body.String(), "Wedding") {
		t.Errorf("expired gallery's title leaks into the page\n%s", rec.Body)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Errorf("expired gallery set cookies %v", rec.Header()["Set-Cookie"])
	}
}

// An open gallery, or one the visitor already has access to, has nothing to
// unlock: the form sends them straight to the gallery.
func TestUnlockWhenAlreadyIn(t *testing.T) {
	e := newEnv(t)
	id, _ := e.readyPhoto(t)
	var g struct {
		Gallery gotGallery `json:"gallery"`
	}
	decode(t, e.do(e.owner, "GET", "/api/galleries/"+id, nil), &g)
	rec := e.unlock(nil, g.Gallery.Slug, "whatever")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/g/"+g.Gallery.Slug {
		t.Errorf("open gallery: %d Location %q", rec.Code, rec.Header().Get("Location"))
	}

	_, slug, _ := e.passwordGallery(t)
	rec = e.unlock(e.owner, slug, "whatever")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/g/"+slug {
		t.Errorf("owner: %d Location %q", rec.Code, rec.Header().Get("Location"))
	}
}

// Landing on the unlock URL in the address bar is a page, not a JSON 405.
func TestUnlockGetRedirects(t *testing.T) {
	e := newEnv(t)
	_, slug, _ := e.passwordGallery(t)
	rec := e.do(nil, "GET", "/g/"+slug+"/unlock", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/g/"+slug {
		t.Errorf("GET unlock: %d Location %q", rec.Code, rec.Header().Get("Location"))
	}
	expectPage(t, e.do(nil, "GET", "/g/bad-slug/unlock", nil), http.StatusNotFound, notFoundText)
}

// The right password followed by padding past the cap is refused: the capped
// body isn't parsed, so the password is never seen. Without the cap this
// would unlock.
func TestUnlockBodyLimit(t *testing.T) {
	e := newEnv(t)
	_, slug, _ := e.passwordGallery(t)
	body := url.Values{"password": {galleryPassword}}.Encode() + "&pad=" + strings.Repeat("a", maxUnlockBody)
	rec := e.do(nil, "POST", "/g/"+slug+"/unlock", []byte(body), "Content-Type", "application/x-www-form-urlencoded")
	expectPage(t, rec, http.StatusUnauthorized, wrongText)
	if len(rec.Result().Cookies()) != 0 {
		t.Errorf("oversized body set cookies %v", rec.Header()["Set-Cookie"])
	}

	// Just under the cap still unlocks.
	body = url.Values{"password": {galleryPassword}}.Encode() + "&pad="
	body += strings.Repeat("a", maxUnlockBody-len(body))
	rec = e.do(nil, "POST", "/g/"+slug+"/unlock", []byte(body), "Content-Type", "application/x-www-form-urlencoded")
	if rec.Code != http.StatusSeeOther {
		t.Errorf("body at the cap: status = %d, want 303", rec.Code)
	}
}
