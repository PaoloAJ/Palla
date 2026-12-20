package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"palla/internal/clientpage"
	"palla/internal/db"
	"palla/internal/gallery"
)

// maxUnlockBody caps the unlock form; a password is at most 128 characters.
const maxUnlockBody = 4 << 10

const (
	wrongPassword   = "That password isn't right."
	tooManyAttempts = "Too many attempts. Try again in a minute."
)

// viewerGate lets the gallery's owner and visitors holding a valid access
// cookie past a gallery password. Behind optionalUser, ownerID is uuid.Nil
// when signed out, which matches no gallery.
func (d Deps) viewerGate(c *gin.Context) gallery.Gate {
	ownerID, _ := userFrom(c)
	r := c.Request
	return func(g db.Gallery) bool {
		return ownerID == g.OwnerID || (d.GalleryCookies != nil && d.GalleryCookies.HasAccess(r, g))
	}
}

// galleryPage serves GET and HEAD /g/:slug.
func (d Deps) galleryPage(c *gin.Context) {
	userID, _ := userFrom(c)
	d.Client.Gallery(c.Writer, c.Request, c.Param("slug"), clientpage.Viewer{Gate: d.viewerGate(c), VisitorID: d.visitorFunc(c), UserID: userID})
}

// unlockGet sends a browser that lands on the unlock URL (a bookmark, or the
// address bar after a failed attempt) back to the gallery page.
func (d Deps) unlockGet(c *gin.Context) {
	slug := c.Param("slug")
	if !gallery.ValidSlug(slug) {
		d.Client.NotFound(c.Writer, c.Request)
		return
	}
	c.Redirect(http.StatusSeeOther, "/g/"+slug)
}

// unlock serves POST /g/:slug/unlock. The limiter is checked before the
// password so a limited client is refused even with the right one, and only
// a wrong password counts against it.
func (d Deps) unlock(limiter *unlockLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		w, r := c.Writer, c.Request
		ctx := r.Context()
		now := time.Now()
		view, err := d.Galleries.PublicGallery(ctx, c.Param("slug"), now, d.viewerGate(c))
		g := view.Gallery
		switch {
		case err == nil:
			// Open, or this visitor is already allowed in.
			c.Redirect(http.StatusSeeOther, "/g/"+g.Slug)
			return
		case errors.Is(err, gallery.ErrLocked):
		case errors.Is(err, gallery.ErrNotFound):
			d.Client.NotFound(w, r)
			return
		case errors.Is(err, gallery.ErrExpired):
			d.Client.Expired(w, r, g.Title)
			return
		default:
			slog.Error("unlock gallery", "err", err)
			d.Client.Failed(w)
			return
		}

		end, ok := limiter.Begin(ipKey(clientIP(r)), g.ID.String())
		if !ok {
			d.Client.Locked(w, r, g.Slug, g.Title, http.StatusTooManyRequests, tooManyAttempts)
			return
		}
		wrong := false
		defer func() { end(wrong) }()
		// An oversized body leaves the password empty, which is just wrong.
		r.Body = http.MaxBytesReader(w, r.Body, maxUnlockBody)
		unlocked, err := d.Galleries.CheckGalleryPassword(ctx, g.Slug, r.PostFormValue("password"), now)
		switch {
		case err == nil:
			d.GalleryCookies.GrantAccess(w, unlocked)
			c.Redirect(http.StatusSeeOther, "/g/"+unlocked.Slug)
		case errors.Is(err, gallery.ErrInvalid):
			wrong = true
			d.Client.Locked(w, r, g.Slug, g.Title, http.StatusUnauthorized, wrongPassword)
		case errors.Is(err, gallery.ErrNotFound):
			d.Client.NotFound(w, r)
		case errors.Is(err, gallery.ErrExpired):
			d.Client.Expired(w, r, g.Title)
		case errors.Is(err, gallery.ErrBusy):
			// Too many checks at once, server-wide. The deferred end gives
			// the attempt back: the password was never checked.
			setRetryAfter(c, passwordBusyRetry)
			d.Client.Locked(w, r, g.Slug, g.Title, http.StatusTooManyRequests, tooManyAttempts)
		case ctx.Err() != nil:
			// The client went away while waiting; there is no one to answer.
		default:
			slog.Error("check gallery password", "gallery", g.ID, "err", err)
			d.Client.Failed(w)
		}
	}
}
