package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
)

func galleryWithHash(h string) db.Gallery {
	return db.Gallery{ID: uuid.New(), PasswordHash: &h}
}

func gc() *GalleryCookies {
	return &GalleryCookies{Key: []byte("test-signing-key-test-signing-key")}
}

func grant(t *testing.T, c *GalleryCookies, g db.Gallery) *http.Cookie {
	t.Helper()
	w := httptest.NewRecorder()
	c.GrantAccess(w, g)
	cs := w.Result().Cookies()
	if len(cs) != 1 {
		t.Fatalf("want 1 cookie, got %d", len(cs))
	}
	return cs[0]
}

func reqWith(cs ...*http.Cookie) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	for _, c := range cs {
		r.AddCookie(c)
	}
	return r
}

func TestAccessCookieRoundTrip(t *testing.T) {
	g := galleryWithHash("hash-a")
	c := gc()
	ck := grant(t, c, g)
	if ck.Name != "palla_ga_"+g.ID.String() || ck.Path != "/" || ck.MaxAge != 30*24*3600 ||
		!ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode {
		t.Fatalf("bad cookie attrs: %+v", ck)
	}
	if !c.HasAccess(reqWith(ck), g) {
		t.Fatal("access denied for a fresh cookie")
	}
	if c.HasAccess(reqWith(), g) {
		t.Fatal("access granted without a cookie")
	}
}

func TestAccessCookieRejectsChangedPassword(t *testing.T) {
	g := galleryWithHash("hash-a")
	c := gc()
	ck := grant(t, c, g)
	h := "hash-b"
	g.PasswordHash = &h
	if c.HasAccess(reqWith(ck), g) {
		t.Fatal("cookie survived a password change")
	}
}

func TestAccessCookieRejectsOtherGallery(t *testing.T) {
	a, b := galleryWithHash("h"), galleryWithHash("h")
	c := gc()
	ck := grant(t, c, a)
	moved := &http.Cookie{Name: "palla_ga_" + b.ID.String(), Value: ck.Value}
	if c.HasAccess(reqWith(moved), b) {
		t.Fatal("cookie accepted for another gallery")
	}
}

func TestAccessCookieRejectsExpiredAndTampered(t *testing.T) {
	g := galleryWithHash("hash-a")
	c := gc()
	ck := grant(t, c, g)

	late := gc()
	late.Now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	if late.HasAccess(reqWith(ck), g) {
		t.Fatal("expired cookie accepted")
	}

	exp, mac, _ := strings.Cut(ck.Value, ".")
	flipped := []byte(mac)
	if flipped[0] == 'A' {
		flipped[0] = 'B'
	} else {
		flipped[0] = 'A'
	}
	for name, v := range map[string]string{
		"mac":      exp + "." + string(flipped),
		"expiry":   "9999999999." + mac,
		"nonnum":   "abc." + mac,
		"noDot":    exp,
		"badB64":   exp + ".!!!",
		"empty":    "",
		"manyDots": exp + "." + mac + ".x",
	} {
		bad := &http.Cookie{Name: ck.Name, Value: v}
		if c.HasAccess(reqWith(bad), g) {
			t.Errorf("%s: tampered cookie accepted", name)
		}
	}
}

func TestOpenGalleryNeedsNoCookie(t *testing.T) {
	g := db.Gallery{ID: uuid.New()}
	if !gc().HasAccess(reqWith(), g) {
		t.Fatal("open gallery denied")
	}
}

func TestVisitorCookieRoundTripAndScope(t *testing.T) {
	c := gc()
	gid, other, vid := uuid.New(), uuid.New(), uuid.New()
	w := httptest.NewRecorder()
	c.SetVisitor(w, gid, vid)
	ck := w.Result().Cookies()[0]
	if ck.Name != "palla_v_"+gid.String() || ck.Path != "/" || ck.MaxAge != 365*24*3600 ||
		!ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode {
		t.Fatalf("bad cookie attrs: %+v", ck)
	}
	if got, ok := c.VisitorID(reqWith(ck), gid); !ok || got != vid {
		t.Fatalf("got %v %v", got, ok)
	}
	moved := &http.Cookie{Name: "palla_v_" + other.String(), Value: ck.Value}
	if _, ok := c.VisitorID(reqWith(moved), other); ok {
		t.Fatal("visitor cookie accepted for another gallery")
	}
	for _, v := range []string{ck.Value + "x", uuid.New().String() + "." + strings.SplitN(ck.Value, ".", 2)[1], "junk", "not-a-uuid.AAAA", ""} {
		bad := &http.Cookie{Name: ck.Name, Value: v}
		if _, ok := c.VisitorID(reqWith(bad), gid); ok {
			t.Errorf("tampered %q accepted", v)
		}
	}
	if _, ok := c.VisitorID(reqWith(), gid); ok {
		t.Fatal("no cookie should be no visitor")
	}
}
