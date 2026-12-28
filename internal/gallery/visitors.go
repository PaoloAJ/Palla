package gallery

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
)

const (
	minEmailBytes = 3
	maxEmailBytes = 254
)

// normalizeEmail trims and lowercases a visitor's email and accepts only a
// bare address: no display name, comments or angle brackets.
func normalizeEmail(s string) (string, error) {
	e := strings.ToLower(strings.TrimSpace(s))
	if len(e) < minEmailBytes || len(e) > maxEmailBytes {
		return "", fmt.Errorf("%w: email must be %d-%d bytes", ErrInvalid, minEmailBytes, maxEmailBytes)
	}
	a, err := mail.ParseAddress(e)
	if err != nil || a.Name != "" || a.Address != e {
		return "", fmt.Errorf("%w: not an email address", ErrInvalid)
	}
	return e, nil
}

// gallery returns the gallery behind slug if the request may enter it, with
// the same errors as PublicGallery. On ErrLocked the row is still returned so
// a page can show the title; an expired gallery is ErrNotFound with no row.
func (s *Service) gallery(ctx context.Context, slug string, now time.Time, gate Gate) (db.GetGalleryBySlugRow, error) {
	if !ValidSlug(slug) {
		return db.GetGalleryBySlugRow{}, ErrNotFound
	}
	row, err := s.Q.GetGalleryBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.GetGalleryBySlugRow{}, ErrNotFound
	}
	if err != nil {
		return db.GetGalleryBySlugRow{}, err
	}
	if expired(row.Gallery.ExpiresAt, now) {
		return db.GetGalleryBySlugRow{}, ErrNotFound
	}
	if locked(row.Gallery, gate) {
		return row, ErrLocked
	}
	return row, nil
}

// OpenGallery returns the gallery behind slug when the request may enter it:
// ErrNotFound and ErrLocked as for PublicGallery, without loading
// the photos.
func (s *Service) OpenGallery(ctx context.Context, slug string, now time.Time, gate Gate) (db.Gallery, error) {
	row, err := s.gallery(ctx, slug, now, gate)
	if err != nil {
		return db.Gallery{}, err
	}
	return row.Gallery, nil
}

// Join records a visitor to the gallery behind slug under their email, or
// finds the one already recorded. Gallery access is checked before the email
// so a closed gallery says nothing more than that it's closed.
func (s *Service) Join(ctx context.Context, slug, email string, now time.Time, gate Gate) (db.Gallery, db.GalleryVisitor, error) {
	g, err := s.OpenGallery(ctx, slug, now, gate)
	if err != nil {
		return db.Gallery{}, db.GalleryVisitor{}, err
	}
	addr, err := normalizeEmail(email)
	if err != nil {
		return db.Gallery{}, db.GalleryVisitor{}, err
	}
	v, err := s.Q.UpsertVisitor(ctx, db.UpsertVisitorParams{GalleryID: g.ID, Email: addr})
	if err != nil {
		return db.Gallery{}, db.GalleryVisitor{}, err
	}
	return g, v, nil
}

// Visitor returns a gallery's visitor, ErrNotFound if the row is gone or
// belongs to another gallery.
func (s *Service) Visitor(ctx context.Context, galleryID, visitorID uuid.UUID) (db.GalleryVisitor, error) {
	v, err := s.Q.GetVisitor(ctx, db.GetVisitorParams{ID: visitorID, GalleryID: galleryID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.GalleryVisitor{}, ErrNotFound
	}
	return v, err
}

// SetFavorite marks or unmarks a photo as one of the visitor's favorites.
// The visitor must belong to the gallery behind slug and the photo must be
// ready in it; otherwise ErrNotFound. Both directions are idempotent.
func (s *Service) SetFavorite(ctx context.Context, slug string, visitorID, photoID uuid.UUID, on bool, now time.Time, gate Gate) error {
	g, err := s.OpenGallery(ctx, slug, now, gate)
	if err != nil {
		return err
	}
	if _, err := s.Visitor(ctx, g.ID, visitorID); err != nil {
		return err
	}
	_, err = s.Q.GetReadyPhotoInGallery(ctx, db.GetReadyPhotoInGalleryParams{ID: photoID, GalleryID: g.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if on {
		return s.Q.AddFavorite(ctx, db.AddFavoriteParams{VisitorID: visitorID, PhotoID: photoID})
	}
	return s.Q.RemoveFavorite(ctx, db.RemoveFavoriteParams{VisitorID: visitorID, PhotoID: photoID})
}

// VisitorFavorites returns the visitor's favorite ready photos in gallery order.
func (s *Service) VisitorFavorites(ctx context.Context, visitorID uuid.UUID) ([]uuid.UUID, error) {
	return s.Q.ListVisitorFavoriteIDs(ctx, visitorID)
}

// VisitorPicks is one visitor's favorites, for the photographer. Photos
// carries ID, Filename and Position only.
type VisitorPicks struct {
	Email    string
	Since    time.Time
	LastPick time.Time
	Photos   []db.Photo
}

// GalleryFavorites lists the favorites in one of the owner's galleries:
// visitors who picked at least one ready photo, by first visit, each with
// their picks in gallery order.
func (s *Service) GalleryFavorites(ctx context.Context, ownerID, galleryID uuid.UUID) ([]VisitorPicks, error) {
	g, err := s.Q.GetGallery(ctx, db.GetGalleryParams{ID: galleryID, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.Q.ListGalleryFavorites(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	var out []VisitorPicks
	var last uuid.UUID
	for _, r := range rows {
		// Rows come grouped by visitor.
		if len(out) == 0 || r.VisitorID != last {
			out = append(out, VisitorPicks{Email: r.Email, Since: r.VisitorCreatedAt})
			last = r.VisitorID
		}
		cur := &out[len(out)-1]
		if r.PickedAt.After(cur.LastPick) {
			cur.LastPick = r.PickedAt
		}
		cur.Photos = append(cur.Photos, db.Photo{ID: r.PhotoID, Filename: r.Filename, Position: r.Position})
	}
	return out, nil
}
