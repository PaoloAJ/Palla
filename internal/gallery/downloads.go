package gallery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/download"
	"palla/internal/google"
	"palla/internal/media"
)

// ErrDownloadsOff means the photographer turned downloads off for the gallery.
var ErrDownloadsOff = errors.New("gallery: downloads turned off")

// Original is a photo's original file, streaming from Drive. Gallery is the
// photo's gallery; it is also filled on ErrLocked,
// ErrDownloadsOff and google.ErrReconnect so a refusal page can name it.
type Original struct {
	Filename string
	Mime     string
	// Size is -1 when Drive doesn't say.
	Size    int64
	Body    io.ReadCloser
	Gallery db.Gallery
}

// mayDownload applies the download rules: the gallery's owner always may;
// anyone else needs the gallery unexpired (an expired one is not found), past
// its password and with downloads on, refused in that order.
func mayDownload(g db.Gallery, viewer uuid.UUID, now time.Time, gate Gate) error {
	switch {
	case viewer != uuid.Nil && viewer == g.OwnerID:
		return nil
	case expired(g.ExpiresAt, now):
		return ErrNotFound
	case locked(g, gate):
		return ErrLocked
	case !g.Downloads:
		return ErrDownloadsOff
	}
	return nil
}

// OpenOriginal opens a ready photo's original in Drive for viewer, the
// signed-in user or uuid.Nil. An unknown, uploading or missing photo is
// ErrNotFound; so is one Drive no longer has, which is marked missing.
// Every refusal comes before any token or Drive request.
func (s *Service) OpenOriginal(ctx context.Context, photoID, viewer uuid.UUID, now time.Time, gate Gate) (Original, error) {
	row, err := s.Q.GetDownloadPhoto(ctx, photoID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Original{}, ErrNotFound
	}
	if err != nil {
		return Original{}, err
	}
	if row.Status != "ready" || row.DriveFileID == nil {
		return Original{}, ErrNotFound
	}
	// GetDownloadPhoto takes only the photo ID, so the gallery is loaded by
	// the row's own gallery and owner to check access.
	g, err := s.Q.GetGallery(ctx, db.GetGalleryParams{ID: row.GalleryID, OwnerID: row.OwnerID})
	if err != nil {
		return Original{}, err
	}
	o := Original{Gallery: g}
	if err := mayDownload(g, viewer, now, gate); err != nil {
		if errors.Is(err, ErrNotFound) {
			// Not found says nothing about the gallery.
			return Original{}, err
		}
		return o, err
	}
	body, size, err := s.openDriveFile(ctx, g.OwnerID, *row.DriveFileID)
	if errors.Is(err, google.ErrNotFound) {
		if err := s.Q.MarkPhotoMissing(ctx, row.ID); err != nil {
			return o, fmt.Errorf("mark photo missing: %w", err)
		}
		return o, ErrNotFound
	}
	if err != nil {
		return o, err
	}
	if size < 0 {
		size = -1
	}
	o.Filename, o.Mime, o.Size, o.Body = row.Filename, row.Mime, size, body
	return o, nil
}

// ZipGallery checks that viewer may download the gallery behind slug, with
// the same rules and errors as OpenOriginal (plus ErrNotFound for an unknown
// slug), and returns the gallery, its ready photos in order and the function
// that opens each one. That function marks a photo Drive no longer has as
// missing and skips it. The gallery is also returned on refusals after the
// lookup.
func (s *Service) ZipGallery(ctx context.Context, slug string, viewer uuid.UUID, now time.Time, gate Gate) (db.Gallery, []download.File, func(context.Context, download.File) (io.ReadCloser, error), error) {
	if !ValidSlug(slug) {
		return db.Gallery{}, nil, nil, ErrNotFound
	}
	row, err := s.Q.GetGalleryBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Gallery{}, nil, nil, ErrNotFound
	}
	if err != nil {
		return db.Gallery{}, nil, nil, err
	}
	g := row.Gallery
	if err := mayDownload(g, viewer, now, gate); err != nil {
		if errors.Is(err, ErrNotFound) {
			return db.Gallery{}, nil, nil, err
		}
		return g, nil, nil, err
	}
	photos, err := s.Q.ListReadyPhotos(ctx, g.ID)
	if err != nil {
		return g, nil, nil, err
	}
	files := make([]download.File, 0, len(photos))
	for _, p := range photos {
		if p.DriveFileID == nil {
			continue
		}
		// A zip entry carries only a wall-clock time. taken_at holds the camera's
		// clock stored as UTC, so read its UTC fields; created_at is a real
		// instant, shown in the server's zone.
		modified := p.CreatedAt.In(time.Local)
		if p.TakenAt != nil {
			modified = p.TakenAt.UTC()
		}
		files = append(files, download.File{Name: p.Filename, Modified: modified, Key: p})
	}
	open := func(ctx context.Context, f download.File) (io.ReadCloser, error) {
		p := f.Key.(db.Photo)
		// A token per file: a long zip can outlast one.
		body, _, err := s.openDriveFile(ctx, g.OwnerID, *p.DriveFileID)
		if errors.Is(err, google.ErrNotFound) {
			if err := s.Q.MarkPhotoMissing(ctx, p.ID); err != nil {
				return nil, fmt.Errorf("mark photo missing: %w", err)
			}
			return nil, fmt.Errorf("%w: %s missing from Drive", download.ErrSkip, p.ID)
		}
		return body, err
	}
	return g, files, open, nil
}

// openDriveFile downloads a file from the owner's Drive. A revoked
// credential or rejected token is google.ErrReconnect.
func (s *Service) openDriveFile(ctx context.Context, ownerID uuid.UUID, fileID string) (io.ReadCloser, int64, error) {
	token, err := s.Tokens.Access(ctx, ownerID)
	if err != nil {
		return nil, 0, err
	}
	body, size, err := s.Drive.Download(ctx, token, fileID)
	if err != nil {
		return nil, 0, mapDriveErr(err)
	}
	return body, size, nil
}

// OpenForRebuild streams a photo's original for media.Rebuilder. An original
// Drive no longer has, or has in the trash, wraps media.ErrMissing; a revoked
// Google access wraps media.ErrReconnect as well as google.ErrReconnect. The
// photo is not marked here: the rebuilder does that.
func (s *Service) OpenForRebuild(ctx context.Context, p db.ListPhotosForRebuildRow) (io.ReadCloser, error) {
	body, _, err := s.openDriveFile(ctx, p.OwnerID, p.DriveFileID)
	switch {
	case errors.Is(err, google.ErrNotFound):
		return nil, fmt.Errorf("%w: %w", media.ErrMissing, err)
	case errors.Is(err, google.ErrReconnect):
		return nil, fmt.Errorf("%w: %w", media.ErrReconnect, err)
	case err != nil:
		return nil, err
	}
	return body, nil
}
