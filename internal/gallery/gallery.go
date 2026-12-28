// Package gallery implements the photographer's galleries: each one is a
// folder in their own Google Drive plus a row in the database.
package gallery

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/google"
	"palla/internal/media"
)

var (
	ErrNotFound         = errors.New("gallery: not found")
	ErrInvalid          = errors.New("gallery: invalid input")
	ErrUnsupportedType  = errors.New("gallery: unsupported file type")
	ErrTooLarge         = errors.New("gallery: file too large")
	ErrSizesMissing     = errors.New("gallery: web-sized copies missing")
	ErrUploadIncomplete = errors.New("gallery: upload incomplete")
)

// Drive is the part of the Google Drive client the service uses.
type Drive interface {
	google.RootFolders
	StartResumableUpload(ctx context.Context, accessToken string, req google.UploadRequest) (string, error)
	GetFile(ctx context.Context, accessToken, id string) (google.FileInfo, error)
	Download(ctx context.Context, accessToken, id string) (io.ReadCloser, int64, error)
	Trash(ctx context.Context, accessToken, id string) error
}

// Tokens yields a fresh Drive access token for a user.
type Tokens interface {
	Access(ctx context.Context, userID uuid.UUID) (string, error)
}

var (
	_ Drive  = (*google.Drive)(nil)
	_ Tokens = (*google.Tokens)(nil)
)

// Service holds the gallery operations.
type Service struct {
	Q        *db.Queries
	Tokens   Tokens
	Drive    Drive
	Media    *media.Store
	RootName string
	// PasswordSlots bounds how many gallery passwords are checked or set
	// at once (Argon2 takes real memory and CPU). nil means no bound.
	PasswordSlots chan struct{}
	// PasswordWait is how long a check waits for a slot; zero means 5 s.
	PasswordWait time.Duration
	// StorageLimit is how many bytes of web copies each photographer may keep;
	// zero means no limit.
	StorageLimit int64
	// UnlimitedEmails are the accounts, in lower case, StorageLimit doesn't
	// apply to.
	UnlimitedEmails []string
	storageMu       sync.Mutex
	// Now is the clock for settings changes; nil means time.Now.
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// NewLink gives one of the owner's galleries a fresh slug. The old link stops
// working at once. Favorites, visitors and photos hang off the gallery's ID,
// so they carry over.
func (s *Service) NewLink(ctx context.Context, ownerID, galleryID uuid.UUID) (db.Gallery, error) {
	slug, err := newSlug()
	if err != nil {
		return db.Gallery{}, err
	}
	g, err := s.Q.RotateGallerySlug(ctx, db.RotateGallerySlugParams{ID: galleryID, OwnerID: ownerID, Slug: slug})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Gallery{}, ErrNotFound
	}
	return g, err
}

const maxTitleRunes = 100

// Create makes a Drive folder for the gallery under the owner's root folder
// and records the gallery.
func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, title string) (db.Gallery, error) {
	title = strings.TrimSpace(title)
	if n := utf8.RuneCountInString(title); n < 1 || n > maxTitleRunes {
		return db.Gallery{}, fmt.Errorf("%w: title must be 1-%d characters", ErrInvalid, maxTitleRunes)
	}
	if hasControl(title) {
		return db.Gallery{}, fmt.Errorf("%w: title has control characters", ErrInvalid)
	}
	token, err := s.Tokens.Access(ctx, ownerID)
	if err != nil {
		return db.Gallery{}, err
	}
	root, err := google.EnsureRootFolder(ctx, s.Q, s.Drive, ownerID, token, s.RootName)
	if err != nil {
		return db.Gallery{}, mapDriveErr(err)
	}
	folderID, err := s.Drive.CreateFolder(ctx, token, title, root)
	if err != nil {
		return db.Gallery{}, mapDriveErr(fmt.Errorf("create gallery folder: %w", err))
	}
	slug, err := newSlug()
	if err != nil {
		return db.Gallery{}, err
	}
	return s.Q.CreateGallery(ctx, db.CreateGalleryParams{
		OwnerID: ownerID, Slug: slug, Title: title, DriveFolderID: folderID,
	})
}

// List returns the owner's galleries, newest first, with ready-photo counts.
func (s *Service) List(ctx context.Context, ownerID uuid.UUID) ([]db.ListGalleriesRow, error) {
	return s.Q.ListGalleries(ctx, ownerID)
}

// Picks counts the visitors with favorites in a gallery and says when the last
// one was picked. The caller has already checked who owns the gallery.
func (s *Service) Picks(ctx context.Context, galleryID uuid.UUID) (db.GalleryPicksRow, error) {
	return s.Q.GalleryPicks(ctx, galleryID)
}

// MarkPicksSeen records that the owner has seen the picks made up to seenAt.
func (s *Service) MarkPicksSeen(ctx context.Context, ownerID, galleryID uuid.UUID, seenAt time.Time) error {
	n, err := s.Q.MarkPicksSeen(ctx, db.MarkPicksSeenParams{ID: galleryID, OwnerID: ownerID, SeenAt: seenAt})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Get returns one of the owner's galleries with its ready and missing photos.
func (s *Service) Get(ctx context.Context, ownerID, galleryID uuid.UUID) (db.Gallery, []db.Photo, error) {
	g, err := s.Q.GetGallery(ctx, db.GetGalleryParams{ID: galleryID, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Gallery{}, nil, ErrNotFound
	}
	if err != nil {
		return db.Gallery{}, nil, err
	}
	photos, err := s.Q.ListOwnerPhotos(ctx, g.ID)
	if err != nil {
		return db.Gallery{}, nil, err
	}
	return g, photos, nil
}

// hasControl reports whether s contains control characters (newlines, tabs,
// NUL). They never belong in a typed title, and Postgres rejects NUL, so they
// are refused before anything is created in Drive.
func hasControl(s string) bool {
	return strings.ContainsFunc(s, unicode.IsControl)
}

// mapDriveErr turns a rejected token into ErrReconnect; other errors pass through.
func mapDriveErr(err error) error {
	if errors.Is(err, google.ErrUnauthorized) {
		return fmt.Errorf("%w: %v", google.ErrReconnect, err)
	}
	return err
}

const slugAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// newSlug returns 12 random alphanumerics, rejecting bytes >= 248 (the largest
// multiple of 62 below 256) so every character is equally likely.
func newSlug() (string, error) {
	out := make([]byte, 0, 12)
	buf := make([]byte, 24)
	for len(out) < 12 {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("slug: %w", err)
		}
		for _, b := range buf {
			if b < 248 && len(out) < 12 {
				out = append(out, slugAlphabet[int(b)%len(slugAlphabet)])
			}
		}
	}
	return string(out), nil
}
