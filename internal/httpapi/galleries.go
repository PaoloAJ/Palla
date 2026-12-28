package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/google"
	"palla/internal/media"
)

// maxSizeBody caps one web-sized copy upload.
const maxSizeBody = gallery.MaxCopyBytes

type galleryJSON struct {
	ID         string    `json:"id"`
	Slug       string    `json:"slug"`
	Title      string    `json:"title"`
	CreatedAt  time.Time `json:"createdAt"`
	PhotoCount int64     `json:"photoCount"`
	// CoverPhotoID is always present; null when the gallery has no ready photo.
	CoverPhotoID *string    `json:"coverPhotoId"`
	HasPassword  bool       `json:"hasPassword"`
	Downloads    bool       `json:"downloads"`
	ExpiresAt    *time.Time `json:"expiresAt"`
	// PickerCount is how many visitors have favorites in the gallery, and
	// LastPickAt when the latest was picked; null when there are none.
	PickerCount int64      `json:"pickerCount"`
	LastPickAt  *time.Time `json:"lastPickAt"`
	// NewPicks is whether any were made since the owner last saw them.
	NewPicks bool `json:"newPicks"`
}

type photoJSON struct {
	ID       string     `json:"id"`
	Filename string     `json:"filename"`
	Width    int32      `json:"width"`
	Height   int32      `json:"height"`
	TakenAt  *time.Time `json:"takenAt"`
	Position int32      `json:"position"`
	Status   string     `json:"status"`
}

func toGallery(g db.Gallery, photoCount int64, cover *uuid.UUID, picks db.GalleryPicksRow) galleryJSON {
	out := galleryJSON{ID: g.ID.String(), Slug: g.Slug, Title: g.Title, CreatedAt: g.CreatedAt, PhotoCount: photoCount,
		HasPassword: g.PasswordHash != nil, Downloads: g.Downloads, PickerCount: picks.Pickers}
	if picks.Pickers > 0 {
		t := picks.LastPickAt.UTC()
		out.LastPickAt = &t
		out.NewPicks = g.PicksSeenAt == nil || t.After(*g.PicksSeenAt)
	}
	if g.ExpiresAt != nil {
		t := g.ExpiresAt.UTC()
		out.ExpiresAt = &t
	}
	if cover != nil {
		id := cover.String()
		out.CoverPhotoID = &id
	}
	return out
}

func toPhoto(p db.Photo) photoJSON {
	return photoJSON{ID: p.ID.String(), Filename: p.Filename, Width: p.Width, Height: p.Height, TakenAt: p.TakenAt, Position: p.Position, Status: p.Status}
}

// galleryError maps a service error to a response. Anything unmapped is logged
// and answered with fallbackStatus/fallbackCode: 502 google_unavailable for
// handlers that call Drive, 500 internal for the rest.
func galleryError(c *gin.Context, err error, fallbackStatus int, fallbackCode string) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.Is(err, gallery.ErrInvalid):
		abortJSON(c, http.StatusBadRequest, "invalid_request")
	case errors.Is(err, media.ErrBadSize), errors.Is(err, gallery.ErrNotFound):
		abortJSON(c, http.StatusNotFound, "not_found")
	case errors.Is(err, gallery.ErrUnsupportedType), errors.Is(err, media.ErrNotJPEG):
		abortJSON(c, http.StatusUnsupportedMediaType, "unsupported_type")
	case errors.Is(err, gallery.ErrTooLarge), errors.As(err, &tooBig):
		abortJSON(c, http.StatusRequestEntityTooLarge, "too_large")
	case errors.Is(err, google.ErrReconnect):
		abortJSON(c, http.StatusConflict, "reconnect_required")
	case errors.Is(err, gallery.ErrSizesMissing):
		abortJSON(c, http.StatusConflict, "sizes_missing")
	case errors.Is(err, gallery.ErrUploadIncomplete):
		abortJSON(c, http.StatusConflict, "upload_incomplete")
	case errors.Is(err, google.ErrStorageFull):
		abortJSON(c, http.StatusInsufficientStorage, "storage_full")
	case errors.Is(err, gallery.ErrStorageLimit):
		abortJSON(c, http.StatusForbidden, "storage_limit")
	case errors.Is(err, media.ErrNoSpace):
		// Only whoever runs the server can fix this one.
		slog.Error("upload refused: disk almost full", "err", err)
		abortJSON(c, http.StatusInsufficientStorage, "server_full")
	case errors.Is(err, gallery.ErrBusy):
		refuseJSON(c, passwordBusyRetry)
	default:
		slog.Error("gallery request failed", "method", c.Request.Method, "path", c.FullPath(), "err", err)
		abortJSON(c, fallbackStatus, fallbackCode)
	}
}

func driveError(c *gin.Context, err error) {
	galleryError(c, err, http.StatusBadGateway, "google_unavailable")
}

func localError(c *gin.Context, err error) {
	galleryError(c, err, http.StatusInternalServerError, "internal")
}

// idParam parses a UUID path parameter, answering 400 when it is malformed.
func idParam(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		abortJSON(c, http.StatusBadRequest, "invalid_request")
		return uuid.UUID{}, false
	}
	return id, true
}

func (d Deps) listGalleries(c *gin.Context) {
	rows, err := d.Galleries.List(c.Request.Context(), currentUser(c))
	if err != nil {
		localError(c, err)
		return
	}
	out := make([]galleryJSON, 0, len(rows))
	for _, r := range rows {
		g := db.Gallery{ID: r.ID, Slug: r.Slug, Title: r.Title, CreatedAt: r.CreatedAt,
			PasswordHash: r.PasswordHash, Downloads: r.Downloads, ExpiresAt: r.ExpiresAt, PicksSeenAt: r.PicksSeenAt}
		out = append(out, toGallery(g, r.PhotoCount, r.CoverID, db.GalleryPicksRow{Pickers: r.Pickers, LastPickAt: r.LastPickAt}))
	}
	c.JSON(http.StatusOK, gin.H{"galleries": out})
}

func (d Deps) createGallery(c *gin.Context) {
	var req struct {
		Title string `json:"title"`
	}
	if !bindJSON(c, &req, maxJSONBody) {
		return
	}
	g, err := d.Galleries.Create(c.Request.Context(), currentUser(c), req.Title)
	if err != nil {
		driveError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toGallery(g, 0, nil, db.GalleryPicksRow{}))
}

func (d Deps) getGallery(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	g, photos, err := d.Galleries.Get(c.Request.Context(), currentUser(c), id)
	if err != nil {
		localError(c, err)
		return
	}
	picks, err := d.Galleries.Picks(c.Request.Context(), g.ID)
	if err != nil {
		localError(c, err)
		return
	}
	out := make([]photoJSON, 0, len(photos))
	var ready int64
	for _, p := range photos {
		out = append(out, toPhoto(p))
		if p.Status == "ready" {
			ready++
		}
	}
	c.JSON(http.StatusOK, gin.H{"gallery": toGallery(g, ready, g.CoverPhotoID, picks), "photos": out})
}

// patchGallery updates the settings the body names; a key left out is kept and
// null clears it where that makes sense.
func (d Deps) patchGallery(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var patch gallery.SettingsPatch
	if !bindJSON(c, &patch, maxJSONBody) {
		return
	}
	g, err := d.Galleries.UpdateSettings(c.Request.Context(), currentUser(c), id, patch)
	if err != nil {
		localError(c, err)
		return
	}
	d.respondGallery(c, g)
}

// respondGallery answers 200 with g as the dashboard shows it.
func (d Deps) respondGallery(c *gin.Context, g db.Gallery) {
	_, photos, err := d.Galleries.Get(c.Request.Context(), g.OwnerID, g.ID)
	if err != nil {
		localError(c, err)
		return
	}
	picks, err := d.Galleries.Picks(c.Request.Context(), g.ID)
	if err != nil {
		localError(c, err)
		return
	}
	var ready int64
	for _, p := range photos {
		if p.Status == "ready" {
			ready++
		}
	}
	c.JSON(http.StatusOK, toGallery(g, ready, g.CoverPhotoID, picks))
}

// newGalleryLink serves POST /api/galleries/:id/link: it gives the gallery a
// new slug and returns the gallery. The old link answers not found at once.
func (d Deps) newGalleryLink(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	g, err := d.Galleries.NewLink(c.Request.Context(), currentUser(c), id)
	if err != nil {
		localError(c, err)
		return
	}
	d.respondGallery(c, g)
}

type favoritePhotoJSON struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
}

type visitorPicksJSON struct {
	Email  string              `json:"email"`
	Since  time.Time           `json:"since"`
	Photos []favoritePhotoJSON `json:"photos"`
}

// galleryFavorites lists each visitor's favorites in one of the owner's
// galleries: visitors by first visit, photos in gallery order.
func (d Deps) galleryFavorites(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	picks, err := d.Galleries.GalleryFavorites(c.Request.Context(), currentUser(c), id)
	if err != nil {
		localError(c, err)
		return
	}
	out := make([]visitorPicksJSON, 0, len(picks))
	// The same moment as the gallery's own lastPickAt, so the dashboard can
	// tell picks made since this answer from the ones in it.
	var last *time.Time
	for _, v := range picks {
		photos := make([]favoritePhotoJSON, 0, len(v.Photos))
		for _, p := range v.Photos {
			photos = append(photos, favoritePhotoJSON{ID: p.ID.String(), Filename: p.Filename})
		}
		if t := v.LastPick.UTC(); last == nil || t.After(*last) {
			last = &t
		}
		out = append(out, visitorPicksJSON{Email: v.Email, Since: v.Since.UTC(), Photos: photos})
	}
	c.JSON(http.StatusOK, gin.H{"visitors": out, "lastPickAt": last})
}

// markPicksSeen serves POST /api/galleries/:id/favorites/seen: the owner has
// seen the picks up to lastPickAt, the moment galleryFavorites answered with.
func (d Deps) markPicksSeen(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		LastPickAt time.Time `json:"lastPickAt"`
	}
	if !bindJSON(c, &req, maxJSONBody) {
		return
	}
	if req.LastPickAt.IsZero() {
		abortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := d.Galleries.MarkPicksSeen(c.Request.Context(), currentUser(c), id, req.LastPickAt); err != nil {
		localError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (d Deps) registerPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Filename string  `json:"filename"`
		Mime     string  `json:"mime"`
		Bytes    int64   `json:"bytes"`
		Width    int32   `json:"width"`
		Height   int32   `json:"height"`
		TakenAt  *string `json:"takenAt"`
		// CopyBytes lets a photo that won't fit be refused before its original
		// goes to Drive.
		CopyBytes int64 `json:"copyBytes"`
	}
	if !bindJSON(c, &req, maxJSONBody) {
		return
	}
	in := gallery.PhotoInput{Filename: req.Filename, Mime: req.Mime, Bytes: req.Bytes, Width: req.Width, Height: req.Height, CopyBytes: req.CopyBytes}
	if req.TakenAt != nil {
		t, err := time.Parse(time.RFC3339, *req.TakenAt)
		if err != nil {
			abortJSON(c, http.StatusBadRequest, "invalid_request")
			return
		}
		in.TakenAt = &t
	}
	p, url, err := d.Galleries.RegisterPhoto(c.Request.Context(), currentUser(c), id, in, c.GetHeader("Origin"))
	if err != nil {
		driveError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"photoId": p.ID.String(), "uploadUrl": url})
}

func (d Deps) putSize(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	size, err := media.ParseSize(c.Param("size"))
	if err != nil {
		localError(c, err)
		return
	}
	body := http.MaxBytesReader(c.Writer, c.Request.Body, maxSizeBody)
	if err := d.Galleries.PutSize(c.Request.Context(), currentUser(c), id, size, body); err != nil {
		localError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (d Deps) completePhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		DriveFileID string `json:"driveFileId"`
	}
	if !bindJSON(c, &req, maxJSONBody) {
		return
	}
	if req.DriveFileID == "" {
		abortJSON(c, http.StatusBadRequest, "invalid_request")
		return
	}
	p, err := d.Galleries.Complete(c.Request.Context(), currentUser(c), id, req.DriveFileID)
	if err != nil {
		driveError(c, err)
		return
	}
	c.JSON(http.StatusOK, toPhoto(p))
}

// serveImg sends one web-sized copy of a ready photo. The ETag comes from the
// photo, size and file modification time, so a re-upload invalidates caches.
// The owner sees their own ready photos in any gallery state; anyone else gets
// the visitor rules (a password gallery needs its access cookie), and every
// refusal is the same 404.
func (d Deps) serveImg(c *gin.Context) {
	id, err := uuid.Parse(c.Param("photoId"))
	if err != nil {
		abortJSON(c, http.StatusNotFound, "not_found")
		return
	}
	size, err := media.ParseSize(c.Param("size"))
	if err != nil {
		localError(c, err)
		return
	}
	ctx := c.Request.Context()
	var f *os.File
	uid, signedIn := userFrom(c)
	if signedIn {
		f, err = d.Galleries.OpenCopy(ctx, uid, id, size)
	}
	if !signedIn || errors.Is(err, gallery.ErrNotFound) {
		f, err = d.Galleries.OpenVisitorCopy(ctx, id, size, time.Now(), d.viewerGate(c))
	}
	if err != nil {
		localError(c, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		localError(c, err)
		return
	}
	h := c.Writer.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("ETag", fmt.Sprintf(`"%s-%s-%x"`, id, size, info.ModTime().UnixNano()))
	http.ServeContent(c.Writer, c.Request, "", info.ModTime(), f)
}

// deletePhoto trashes the photo's original in Drive and removes it from Palla.
func (d Deps) deletePhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := d.Galleries.DeletePhoto(c.Request.Context(), currentUser(c), id); err != nil {
		driveError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// deleteGallery trashes the gallery's Drive folder and removes it from Palla.
func (d Deps) deleteGallery(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := d.Galleries.DeleteGallery(c.Request.Context(), currentUser(c), id); err != nil {
		driveError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// recheckPhoto looks again for a missing photo's original in Drive.
func (d Deps) recheckPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	p, err := d.Galleries.RecheckPhoto(c.Request.Context(), currentUser(c), id)
	if err != nil {
		driveError(c, err)
		return
	}
	c.JSON(http.StatusOK, toPhoto(p))
}
