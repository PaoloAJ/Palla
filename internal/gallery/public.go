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
	"palla/internal/secret"
)

var (
	ErrExpired = errors.New("gallery: expired")
	ErrLocked  = errors.New("gallery: password required")
)

// Gate reports whether the current request may enter g even though g has a
// password: the owner, or a visitor holding a valid access cookie. A nil Gate
// lets no one past a password.
type Gate func(g db.Gallery) bool

// locked reports whether g's password keeps this request out.
func locked(g db.Gallery, gate Gate) bool {
	return g.PasswordHash != nil && (gate == nil || !gate(g))
}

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
// over ErrLocked) and a password-protected one the gate refuses is ErrLocked.
func (s *Service) PublicGallery(ctx context.Context, slug string, now time.Time, gate Gate) (PublicView, error) {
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
	view := PublicView{Gallery: row.Gallery, OwnerName: row.OwnerName}
	if expired(row.Gallery.ExpiresAt, now) {
		return view, ErrExpired
	}
	if locked(row.Gallery, gate) {
		return view, ErrLocked
	}
	if view.Photos, err = s.Q.ListReadyPhotos(ctx, row.Gallery.ID); err != nil {
		return PublicView{}, err
	}
	for i, p := range view.Photos {
		if row.Gallery.CoverPhotoID != nil && p.ID == *row.Gallery.CoverPhotoID {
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
// Every refusal (unknown, not ready, expired, locked and refused by the gate,
// file missing) is the same ErrNotFound so the reason isn't leaked.
func (s *Service) OpenVisitorCopy(ctx context.Context, photoID uuid.UUID, size media.Size, now time.Time, gate Gate) (*os.File, error) {
	row, err := s.Q.GetVisitorPhoto(ctx, photoID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if row.Status != "ready" || expired(row.Gallery.ExpiresAt, now) || locked(row.Gallery, gate) {
		return nil, ErrNotFound
	}
	f, err := s.Media.Open(row.Gallery.ID, row.ID, size)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

// CheckGalleryPassword checks a visitor's password for the gallery behind
// slug and returns the gallery when it matches. An unknown slug is
// ErrNotFound, an expired gallery ErrExpired, and a wrong password, or a
// gallery without one, ErrInvalid.
func (s *Service) CheckGalleryPassword(ctx context.Context, slug, password string, now time.Time) (db.Gallery, error) {
	if !ValidSlug(slug) {
		return db.Gallery{}, ErrNotFound
	}
	row, err := s.Q.GetGalleryBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Gallery{}, ErrNotFound
	}
	if err != nil {
		return db.Gallery{}, err
	}
	g := row.Gallery
	if expired(g.ExpiresAt, now) {
		return db.Gallery{}, ErrExpired
	}
	if g.PasswordHash == nil || !secret.CheckPassword(*g.PasswordHash, password) {
		return db.Gallery{}, ErrInvalid
	}
	return g, nil
}
