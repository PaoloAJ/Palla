package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime/debug"

	"github.com/google/uuid"

	"palla/internal/db"
)

var (
	// ErrMissing is returned by Rebuilder.Open when the original is no longer
	// in Drive, or is in the trash. The photo is marked missing.
	ErrMissing = errors.New("media: original missing from Drive")
	// ErrReconnect is returned by Rebuilder.Open when the photographer's
	// Google access is revoked. All of that owner's photos are skipped.
	ErrReconnect = errors.New("media: owner must reconnect Google")
)

// Report counts what a rebuild did with each photo.
type Report struct {
	Rebuilt, Missing, Skipped, Failed int
}

// Rebuilder regenerates every web copy of ready photos from their originals,
// and refreshes each row's width, height and capture time from them.
type Rebuilder struct {
	Q     *db.Queries
	Store *Store
	// Open streams a photo's original. It returns an error wrapping
	// ErrMissing or ErrReconnect for those cases.
	Open func(ctx context.Context, p db.ListPhotosForRebuildRow) (io.ReadCloser, error)
	// Log receives progress lines; nil discards them.
	Log io.Writer
}

// Run rebuilds the ready photos of one gallery, or of every gallery when
// galleryID is nil. One photo's failure doesn't stop the run; the returned
// error is for the listing failing or ctx ending.
func (r *Rebuilder) Run(ctx context.Context, galleryID *uuid.UUID) (Report, error) {
	var rep Report
	log := r.Log
	if log == nil {
		log = io.Discard
	}
	photos, err := r.Q.ListPhotosForRebuild(ctx, galleryID)
	if err != nil {
		return rep, fmt.Errorf("list photos: %w", err)
	}
	revoked := map[uuid.UUID]bool{}
	for i, p := range photos {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if revoked[p.OwnerID] {
			rep.Skipped++
			continue
		}
		err := r.rebuild(ctx, p)
		// Hand the photo's buffers back before the next one is read. Left to
		// the collector's own pace, two or three photos' worth pile up, which
		// is hundreds of MB on a server that also runs Postgres.
		debug.FreeOSMemory()
		switch {
		case err == nil:
			rep.Rebuilt++
		case ctx.Err() != nil:
			return rep, ctx.Err()
		case errors.Is(err, ErrMissing):
			if err := r.Q.MarkPhotoMissing(ctx, p.ID); err != nil {
				rep.Failed++
				fmt.Fprintf(log, "photo %s: mark missing: %v\n", p.ID, err)
				break
			}
			rep.Missing++
			fmt.Fprintf(log, "photo %s: original missing from Drive, marked missing\n", p.ID)
		case errors.Is(err, ErrReconnect):
			revoked[p.OwnerID] = true
			rep.Skipped++
			fmt.Fprintf(log, "owner %s: Google access revoked, skipping their photos\n", p.OwnerID)
		default:
			rep.Failed++
			fmt.Fprintf(log, "photo %s: failed: %v\n", p.ID, err)
		}
		fmt.Fprintf(log, "rebuilt %d/%d\n", i+1, len(photos))
	}
	return rep, nil
}

// rebuild makes every size of one photo and updates its row. Only one
// photo's original and image are held at a time.
func (r *Rebuilder) rebuild(ctx context.Context, p db.ListPhotosForRebuildRow) error {
	body, err := r.Open(ctx, p)
	if err != nil {
		return err
	}
	orig, err := Decode(body, p.Mime)
	body.Close()
	if err != nil {
		return err
	}
	w, h := uprightSize(orig.Image, orig.Orientation) // within int32: Decode caps the pixel count
	copies := Copies(orig.Image, orig.Orientation)
	var buf bytes.Buffer
	var total int64
	for _, size := range Sizes {
		buf.Reset()
		if err := EncodeJPEG(&buf, copies[size], size, orig.Profile); err != nil {
			return fmt.Errorf("encode %s: %w", size, err)
		}
		total += int64(buf.Len())
		if err := r.Store.Write(p.GalleryID, p.ID, size, &buf); err != nil {
			return fmt.Errorf("write %s: %w", size, err)
		}
	}
	return r.Q.UpdatePhotoShape(ctx, db.UpdatePhotoShapeParams{
		ID: p.ID, Width: int32(w), Height: int32(h), TakenAt: orig.TakenAt, CopyBytes: total,
	})
}
