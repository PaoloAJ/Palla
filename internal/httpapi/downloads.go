package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/download"
	"palla/internal/gallery"
	"palla/internal/google"
)

const (
	photoGone       = "This photo is no longer available."
	downloadsOff    = "Downloads are turned off for this gallery."
	downloadsPaused = "Downloads are paused. Please try again later."
)

// attachment is a Content-Disposition that saves the response as name.
func attachment(name string) string {
	return mime.FormatMediaType("attachment", map[string]string{"filename": name})
}

// downloadPhoto serves GET /dl/photo/:photoId, the photo's original from Drive.
func (d Deps) downloadPhoto(c *gin.Context) {
	w, r := c.Writer, c.Request
	id, err := uuid.Parse(c.Param("photoId"))
	if err != nil {
		d.photoGone(w, r)
		return
	}
	viewer, _ := userFrom(c)
	o, err := d.Galleries.OpenOriginal(r.Context(), id, viewer, time.Now(), d.viewerGate(c))
	if err != nil {
		d.refuseDownload(c, o.Gallery, err, d.photoGone)
		return
	}
	defer o.Body.Close()
	h := w.Header()
	h.Set("Content-Type", o.Mime)
	if o.Size >= 0 {
		h.Set("Content-Length", strconv.FormatInt(o.Size, 10))
	}
	h.Set("Content-Disposition", attachment(download.SafeName(o.Filename, "photo")))
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, o.Body); err != nil {
		if r.Context().Err() == nil {
			slog.Error("stream original", "photo", id, "err", err)
		}
		// Without a Content-Length a short body would look complete.
		panic(http.ErrAbortHandler)
	}
}

// downloadGallery serves GET /dl/gallery/:file, where file is <slug>.zip: the
// gallery's ready originals, streamed from Drive one at a time.
func (d Deps) downloadGallery(c *gin.Context) {
	w, r := c.Writer, c.Request
	slug, ok := strings.CutSuffix(c.Param("file"), ".zip")
	if !ok || !gallery.ValidSlug(slug) {
		d.Client.NotFound(w, r)
		return
	}
	viewer, _ := userFrom(c)
	g, files, open, err := d.Galleries.ZipGallery(r.Context(), slug, viewer, time.Now(), d.viewerGate(c))
	if err != nil {
		d.refuseDownload(c, g, err, d.Client.NotFound)
		return
	}
	out := &zipResponse{w: w, name: download.ZipFilename(g.Title)}
	if _, err := download.Zip(r.Context(), out, files, open); err != nil {
		if !out.started {
			// Nothing sent yet (the first file failed), so a page still fits.
			d.refuseDownload(c, g, err, d.Client.NotFound)
			return
		}
		if r.Context().Err() == nil {
			slog.Error("stream gallery zip", "gallery", g.ID, "err", err)
		}
		// Drop the connection so the client sees a failed download rather
		// than a zip that ends early but looks finished.
		panic(http.ErrAbortHandler)
	}
}

// zipResponse sets the zip headers on the first write, so an error before
// any byte leaves the response free for a refusal page.
type zipResponse struct {
	w       gin.ResponseWriter
	name    string
	started bool
}

func (z *zipResponse) Write(b []byte) (int, error) {
	if !z.started {
		z.started = true
		h := z.w.Header()
		h.Set("Content-Type", "application/zip")
		h.Set("Content-Disposition", attachment(z.name))
		h.Set("Cache-Control", "private, no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		z.w.WriteHeader(http.StatusOK)
	}
	return z.w.Write(b)
}

// dlHead answers HEAD on a download path with a page; only GET downloads.
func (d Deps) dlHead(c *gin.Context) {
	c.Header("Allow", http.MethodGet)
	d.Client.Message(c.Writer, c.Request, http.StatusMethodNotAllowed, "", "Method not allowed", "Open this link in your browser to download.")
	c.Abort()
}

func (d Deps) photoGone(w http.ResponseWriter, r *http.Request) {
	d.Client.Message(w, r, http.StatusNotFound, "", "Photo not found", photoGone)
}

// refuseDownload answers a download the service refused with the page for
// err. g is the gallery when the service found one.
func (d Deps) refuseDownload(c *gin.Context, g db.Gallery, err error, notFound func(http.ResponseWriter, *http.Request)) {
	w, r := c.Writer, c.Request
	switch {
	case errors.Is(err, gallery.ErrNotFound):
		notFound(w, r)
	case errors.Is(err, gallery.ErrLocked):
		c.Redirect(http.StatusSeeOther, "/g/"+g.Slug)
	case errors.Is(err, gallery.ErrExpired):
		d.Client.Expired(w, r, g.Title)
	case errors.Is(err, gallery.ErrDownloadsOff):
		d.Client.Message(w, r, http.StatusForbidden, g.Slug, g.Title, downloadsOff)
	case errors.Is(err, google.ErrReconnect):
		d.Client.Message(w, r, http.StatusServiceUnavailable, g.Slug, g.Title, downloadsPaused)
	case r.Context().Err() != nil:
		// The client went away; there is no one to answer.
	default:
		slog.Error("download", "path", r.URL.Path, "err", err)
		d.Client.Failed(w)
	}
}
