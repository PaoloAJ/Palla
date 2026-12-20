package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
)

const (
	accessTTL  = 30 * 24 * time.Hour
	visitorTTL = 365 * 24 * time.Hour
)

// GalleryCookies issues and checks the signed cookies a client's browser holds
// for a gallery: proof the password was entered, and a visitor identity.
type GalleryCookies struct {
	Key    []byte
	Secure bool
	Now    func() time.Time
}

func (c *GalleryCookies) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *GalleryCookies) sign(msg string) string {
	m := hmac.New(sha256.New, c.Key)
	m.Write([]byte(msg))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (c *GalleryCookies) validMAC(got, msg string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(c.sign(msg))) == 1
}

func accessName(id uuid.UUID) string  { return "palla_ga_" + id.String() }
func visitorName(id uuid.UUID) string { return "palla_v_" + id.String() }

// The password hash is in the mac so changing or removing the password
// invalidates every earlier cookie.
func accessMsg(id uuid.UUID, exp int64, hash string) string {
	sum := sha256.Sum256([]byte(hash))
	return "ga|" + id.String() + "|" + strconv.FormatInt(exp, 10) + "|" + hex.EncodeToString(sum[:])[:16]
}

func (c *GalleryCookies) cookie(name, value string, ttl time.Duration) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		Secure:   c.Secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// GrantAccess sets the access cookie for a password-protected gallery.
func (c *GalleryCookies) GrantAccess(w http.ResponseWriter, g db.Gallery) {
	if g.PasswordHash == nil {
		return
	}
	exp := c.now().Add(accessTTL).Unix()
	val := strconv.FormatInt(exp, 10) + "." + c.sign(accessMsg(g.ID, exp, *g.PasswordHash))
	http.SetCookie(w, c.cookie(accessName(g.ID), val, accessTTL))
}

// HasAccess reports whether r may view g. Open galleries need no cookie.
func (c *GalleryCookies) HasAccess(r *http.Request, g db.Gallery) bool {
	if g.PasswordHash == nil {
		return true
	}
	ck, err := r.Cookie(accessName(g.ID))
	if err != nil {
		return false
	}
	expStr, mac, ok := strings.Cut(ck.Value, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || c.now().Unix() >= exp {
		return false
	}
	return c.validMAC(mac, accessMsg(g.ID, exp, *g.PasswordHash))
}

// SetVisitor sets the signed visitor cookie for a gallery.
func (c *GalleryCookies) SetVisitor(w http.ResponseWriter, galleryID, visitorID uuid.UUID) {
	val := visitorID.String() + "." + c.sign("v|"+galleryID.String()+"|"+visitorID.String())
	http.SetCookie(w, c.cookie(visitorName(galleryID), val, visitorTTL))
}

// VisitorID returns the visitor in r's cookie for the gallery. It checks the
// signature only; the caller confirms the visitor row still exists.
func (c *GalleryCookies) VisitorID(r *http.Request, galleryID uuid.UUID) (uuid.UUID, bool) {
	ck, err := r.Cookie(visitorName(galleryID))
	if err != nil {
		return uuid.Nil, false
	}
	idStr, mac, ok := strings.Cut(ck.Value, ".")
	if !ok {
		return uuid.Nil, false
	}
	vid, err := uuid.Parse(idStr)
	if err != nil {
		return uuid.Nil, false
	}
	if !c.validMAC(mac, "v|"+galleryID.String()+"|"+vid.String()) {
		return uuid.Nil, false
	}
	return vid, true
}
