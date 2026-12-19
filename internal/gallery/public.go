package gallery

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/media"
)

var (
	ErrExpired = errors.New("gallery: expired")
	ErrLocked  = errors.New("gallery: password required")
)

// PublicView is what a visitor sees of a gallery. For ErrExpired and
// ErrLocked only Gallery and OwnerName are filled.
type PublicView struct {
	Gallery   db.Gallery
	OwnerName string
	Photos    []db.Photo
	CoverID   *uuid.UUID
}

// ValidSlug reports whether s has the shape newSlug produces.
func ValidSlug(s string) bool {
	if len(s) != 12 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune(slugAlphabet, r) {
			return false
		}
	}
	return true
}

func expired(expiresAt *time.Time, now time.Time) bool {
	return expiresAt != nil && !now.Before(*expiresAt)
}

// PublicGallery returns the gallery behind a share slug. An unknown or
// malformed slug is ErrNotFound; an expired gallery is ErrExpired (which wins
// over ErrLocked) and a password-protected one is ErrLocked.
func (s *Service) PublicGallery(ctx context.Context, slug string, now time.Time) (PublicView, error) {
	if !ValidSlug(slug) {
		return PublicView{}, ErrNotFound
	}
	row, err := s.Q.GetGalleryBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicView{}, ErrNotFound
	}
	if err != nil {
		return PublicView{}, err
	}
	view := PublicView{
		Gallery: db.Gallery{
			ID: row.ID, OwnerID: row.OwnerID, Slug: row.Slug, Title: row.Title,
			DriveFolderID: row.DriveFolderID, PasswordHash: row.PasswordHash,
			Downloads: row.Downloads, ExpiresAt: row.ExpiresAt,
			CoverPhotoID: row.CoverPhotoID, CreatedAt: row.CreatedAt,
		},
		OwnerName: row.OwnerName,
	}
	if expired(row.ExpiresAt, now) {
		return view, ErrExpired
	}
	if row.PasswordHash != nil {
		return view, ErrLocked
	}
	if view.Photos, err = s.Q.ListReadyPhotos(ctx, row.ID); err != nil {
		return PublicView{}, err
	}
	for i, p := range view.Photos {
		if row.CoverPhotoID != nil && p.ID == *row.CoverPhotoID {
			view.CoverID = &view.Photos[i].ID
			break
		}
	}
	if view.CoverID == nil && len(view.Photos) > 0 {
		view.CoverID = &view.Photos[0].ID
	}
	return view, nil
}

// OpenVisitorCopy opens one web-sized copy of a ready photo for a visitor.
// Every refusal (unknown, not ready, expired, locked, file missing) is the same
// ErrNotFound so the reason isn't leaked.
func (s *Service) OpenVisitorCopy(ctx context.Context, photoID uuid.UUID, size media.Size, now time.Time) (*os.File, error) {
	row, err := s.Q.GetVisitorPhoto(ctx, photoID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if row.Status != "ready" || expired(row.ExpiresAt, now) || row.PasswordHash != nil {
		return nil, ErrNotFound
	}
	f, err := s.Media.Open(row.GalleryID, row.ID, size)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}
