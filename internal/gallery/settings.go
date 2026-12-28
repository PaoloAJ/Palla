package gallery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"palla/internal/db"
	"palla/internal/secret"
)

const (
	minPasswordChars = 4
	maxPasswordChars = 128
)

// Optional tells a field left out of a JSON body from one sent as null.
// Left out: Set is false. Null: Set is true and Value is nil.
type Optional[T any] struct {
	Set   bool
	Value *T
}

func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		o.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// SettingsPatch is a partial update of a gallery's settings.
type SettingsPatch struct {
	Password     Optional[string]    `json:"password"`
	Downloads    Optional[bool]      `json:"downloads"`
	ExpiresAt    Optional[time.Time] `json:"expiresAt"`
	CoverPhotoID Optional[uuid.UUID] `json:"coverPhotoId"`
}

// UpdateSettings applies the patch to one of the owner's galleries. Fields the
// patch leaves out are not written, so a concurrent change to them survives. A
// new password waits for one of PasswordSlots; ErrBusy means none freed up.
func (s *Service) UpdateSettings(ctx context.Context, ownerID, galleryID uuid.UUID, p SettingsPatch) (db.Gallery, error) {
	g, err := s.Q.GetGallery(ctx, db.GetGalleryParams{ID: galleryID, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Gallery{}, ErrNotFound
	}
	if err != nil {
		return db.Gallery{}, err
	}
	arg := db.UpdateGallerySettingsParams{ID: g.ID, OwnerID: ownerID}
	if p.Password.Set {
		arg.SetPassword = true
		if pw := p.Password.Value; pw != nil {
			// Not trimmed: spaces are part of the password.
			if n := utf8.RuneCountInString(*pw); n < minPasswordChars || n > maxPasswordChars {
				return db.Gallery{}, fmt.Errorf("%w: password must be %d-%d characters", ErrInvalid, minPasswordChars, maxPasswordChars)
			}
			// Hashing costs as much memory as checking, so it takes a slot too.
			release, err := s.passwordSlot(ctx)
			if err != nil {
				return db.Gallery{}, err
			}
			hash, err := secret.HashPassword(*pw)
			release()
			if err != nil {
				return db.Gallery{}, err
			}
			arg.PasswordHash = &hash
		}
	}
	if p.Downloads.Set {
		if p.Downloads.Value == nil {
			return db.Gallery{}, fmt.Errorf("%w: downloads cannot be null", ErrInvalid)
		}
		arg.SetDownloads = true
		arg.Downloads = *p.Downloads.Value
	}
	arg.Now = s.now()
	if p.ExpiresAt.Set {
		arg.SetExpiresAt = true
		arg.ExpiresAt = p.ExpiresAt.Value
		// Pushing an expiry out, or clearing it, may revive a gallery that has
		// expired. The old link never serves again, so the query swaps in a new
		// slug if the gallery had expired before this change.
		if t := p.ExpiresAt.Value; t == nil || t.After(arg.Now) {
			slug, err := newSlug()
			if err != nil {
				return db.Gallery{}, err
			}
			arg.NewSlug = &slug
		}
	}
	if p.CoverPhotoID.Set {
		arg.SetCover = true
		if id := p.CoverPhotoID.Value; id != nil {
			_, err := s.Q.GetReadyPhotoInGallery(ctx, db.GetReadyPhotoInGalleryParams{ID: *id, GalleryID: g.ID})
			if errors.Is(err, pgx.ErrNoRows) {
				return db.Gallery{}, fmt.Errorf("%w: cover must be a ready photo of this gallery", ErrInvalid)
			}
			if err != nil {
				return db.Gallery{}, err
			}
			arg.CoverPhotoID = id
		}
	}
	updated, err := s.Q.UpdateGallerySettings(ctx, arg)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Gallery{}, ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		// The cover photo was deleted between the check and the write.
		return db.Gallery{}, fmt.Errorf("%w: cover must be a ready photo of this gallery", ErrInvalid)
	}
	return updated, err
}
