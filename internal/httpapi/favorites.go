package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"palla/internal/gallery"
)

// visitorFunc returns the visitor this request joined a gallery as: a valid
// signed cookie for that gallery whose row still exists. A cookie for another
// gallery, or for a deleted visitor, counts as none.
func (d Deps) visitorFunc(c *gin.Context) func(galleryID uuid.UUID) (uuid.UUID, bool) {
	r := c.Request
	return func(galleryID uuid.UUID) (uuid.UUID, bool) {
		if d.GalleryCookies == nil {
			return uuid.Nil, false
		}
		id, ok := d.GalleryCookies.VisitorID(r, galleryID)
		if !ok {
			return uuid.Nil, false
		}
		if _, err := d.Galleries.Visitor(r.Context(), galleryID, id); err != nil {
			if !errors.Is(err, gallery.ErrNotFound) {
				slog.Error("look up gallery visitor", "gallery", galleryID, "err", err)
			}
			return uuid.Nil, false
		}
		return id, true
	}
}

// visitorKey is the favorites rate-limit key: v|<visitorID> when the request
// carries a validly signed visitor cookie for the gallery behind :slug,
// otherwise the client's IP key (the handler then refuses the request
// anyway). The cookie's signature is enough here; the handler checks that
// the visitor still exists.
func (d Deps) visitorKey(c *gin.Context) string {
	r := c.Request
	if d.GalleryCookies != nil {
		if slug := c.Param("slug"); gallery.ValidSlug(slug) {
			if row, err := d.Q.GetGalleryBySlug(r.Context(), slug); err == nil {
				if id, ok := d.GalleryCookies.VisitorID(r, row.Gallery.ID); ok {
					return "v|" + id.String()
				}
			}
		}
	}
	return ipKey(clientIP(r))
}

// clientError answers a client JSON endpoint for a gallery the visitor can't
// use, or anything unexpected.
func clientError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gallery.ErrNotFound):
		abortJSON(c, http.StatusNotFound, "not_found")
	case errors.Is(err, gallery.ErrExpired):
		abortJSON(c, http.StatusGone, "expired")
	case errors.Is(err, gallery.ErrLocked):
		abortJSON(c, http.StatusForbidden, "locked")
	case errors.Is(err, gallery.ErrInvalid):
		abortJSON(c, http.StatusBadRequest, "invalid_request")
	default:
		slog.Error("client request failed", "method", c.Request.Method, "path", c.FullPath(), "err", err)
		abortJSON(c, http.StatusInternalServerError, "internal")
	}
}

// joinGallery serves POST /g/:slug/visitor: it records the visitor under
// their email, sets the visitor cookie and returns their favorites so far.
func (d Deps) joinGallery(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
	}
	if !bindJSON(c, &req, maxJSONBody) {
		return
	}
	ctx := c.Request.Context()
	g, v, err := d.Galleries.Join(ctx, c.Param("slug"), req.Email, time.Now(), d.viewerGate(c))
	if err != nil {
		clientError(c, err)
		return
	}
	ids, err := d.Galleries.VisitorFavorites(ctx, v.ID)
	if err != nil {
		clientError(c, err)
		return
	}
	d.GalleryCookies.SetVisitor(c.Writer, g.ID, v.ID)
	favorites := make([]string, len(ids))
	for i, id := range ids {
		favorites[i] = id.String()
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"email": v.Email, "favorites": favorites})
}

// setFavorite serves PUT (on) and DELETE (off) /g/:slug/favorites/:photoId.
// Checks run gallery access, then visitor, then photo.
func (d Deps) setFavorite(on bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		slug, now, gate := c.Param("slug"), time.Now(), d.viewerGate(c)
		g, err := d.Galleries.OpenGallery(ctx, slug, now, gate)
		if err != nil {
			clientError(c, err)
			return
		}
		visitorID, ok := d.visitorFunc(c)(g.ID)
		if !ok {
			abortJSON(c, http.StatusUnauthorized, "visitor_required")
			return
		}
		photoID, err := uuid.Parse(c.Param("photoId"))
		if err != nil {
			abortJSON(c, http.StatusNotFound, "not_found")
			return
		}
		if err := d.Galleries.SetFavorite(ctx, slug, visitorID, photoID, on, now, gate); err != nil {
			clientError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}
