package gallery

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/media"
)

// ErrStorageLimit means the photographer's web copies would take more disk
// space than each photographer may have.
var ErrStorageLimit = errors.New("gallery: storage limit reached")

// MaxCopyBytes is the largest web copy accepted.
const MaxCopyBytes = 15 << 20

// maxPhotoCopies is the most every copy of one photo can take.
var maxPhotoCopies = int64(len(media.Sizes)) * MaxCopyBytes

// Storage is how much disk space a photographer's web copies take, in bytes.
type Storage struct {
	Used int64
	// Limit is zero when there is none.
	Limit int64
}

// Storage returns the owner's use of the disk.
func (s *Service) Storage(ctx context.Context, ownerID uuid.UUID) (Storage, error) {
	limit, err := s.limitFor(ctx, ownerID)
	if err != nil {
		return Storage{}, err
	}
	used, err := s.Q.StorageUsed(ctx, db.StorageUsedParams{OwnerID: ownerID})
	return Storage{Used: used, Limit: limit}, err
}

// StorageByGallery returns what each of the owner's galleries takes, largest
// first, without the ones that take nothing.
func (s *Service) StorageByGallery(ctx context.Context, ownerID uuid.UUID) ([]db.StorageByGalleryRow, error) {
	return s.Q.StorageByGallery(ctx, ownerID)
}

// limitFor is the owner's storage limit; zero means none.
func (s *Service) limitFor(ctx context.Context, ownerID uuid.UUID) (int64, error) {
	if s.StorageLimit <= 0 {
		return 0, nil
	}
	if len(s.UnlimitedEmails) > 0 {
		u, err := s.Q.GetUser(ctx, ownerID)
		if err != nil {
			return 0, err
		}
		if slices.Contains(s.UnlimitedEmails, strings.ToLower(u.Email)) {
			return 0, nil
		}
	}
	return s.StorageLimit, nil
}

// checkLimit returns ErrStorageLimit when copies of adding bytes don't fit
// beside the owner's other photos. except is the photo they belong to.
//
// Callers hold s.storageMu from the check until the space is recorded, or
// uploads running side by side would each see room for themselves.
func (s *Service) checkLimit(ctx context.Context, ownerID, except uuid.UUID, adding int64) error {
	limit, err := s.limitFor(ctx, ownerID)
	if err != nil || limit == 0 {
		return err
	}
	used, err := s.Q.StorageUsed(ctx, db.StorageUsedParams{OwnerID: ownerID, Except: except})
	if err != nil {
		return err
	}
	// At least one byte: a browser that doesn't say how much it will send is
	// still turned away once the space is used up.
	if used+max(adding, 1) > limit {
		return ErrStorageLimit
	}
	return nil
}
