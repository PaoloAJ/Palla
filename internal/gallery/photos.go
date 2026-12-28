package gallery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"palla/internal/db"
	"palla/internal/google"
	"palla/internal/media"
)

const (
	maxPhotoBytes    = media.MaxOriginalBytes
	maxFilenameBytes = 255
	maxDimension     = 100000
)

// PhotoInput describes an original the browser is about to upload.
type PhotoInput struct {
	Filename string
	Mime     string
	Bytes    int64
	Width    int32
	Height   int32
	TakenAt  *time.Time
	// CopyBytes is the size of all the web copies the browser will send. Zero
	// means it didn't say.
	CopyBytes int64
}

func (in PhotoInput) validate() error {
	if n := len(in.Filename); n < 1 || n > maxFilenameBytes {
		return fmt.Errorf("%w: filename must be 1-%d bytes", ErrInvalid, maxFilenameBytes)
	}
	// Only NUL is refused: no real file is named with it, and Postgres rejects
	// it. Other control characters are legal in macOS and Linux filenames, and
	// the original keeps its name in Drive.
	if strings.ContainsRune(in.Filename, 0) {
		return fmt.Errorf("%w: filename contains NUL", ErrInvalid)
	}
	if in.Width < 1 || in.Width > maxDimension || in.Height < 1 || in.Height > maxDimension {
		return fmt.Errorf("%w: dimensions must be 1-%d", ErrInvalid, maxDimension)
	}
	if in.Mime != "image/jpeg" && in.Mime != "image/png" {
		return ErrUnsupportedType
	}
	if in.Bytes < 1 {
		return fmt.Errorf("%w: file is empty", ErrInvalid)
	}
	if in.Bytes > maxPhotoBytes {
		return ErrTooLarge
	}
	if in.CopyBytes < 0 || in.CopyBytes > maxPhotoCopies {
		return fmt.Errorf("%w: copies must be 0-%d bytes", ErrInvalid, maxPhotoCopies)
	}
	return nil
}

// RegisterPhoto opens a Drive resumable upload session in the gallery's folder
// and records the photo as uploading. The row is only inserted once the session
// is open, so a Drive failure leaves nothing behind.
func (s *Service) RegisterPhoto(ctx context.Context, ownerID, galleryID uuid.UUID, in PhotoInput, origin string) (db.Photo, string, error) {
	if err := in.validate(); err != nil {
		return db.Photo{}, "", err
	}
	g, err := s.Q.GetGallery(ctx, db.GetGalleryParams{ID: galleryID, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Photo{}, "", ErrNotFound
	}
	if err != nil {
		return db.Photo{}, "", err
	}
	// Refuse before the original goes to Drive, not after, when its copies
	// have nowhere to go.
	if err := s.Media.CheckSpace(); err != nil {
		return db.Photo{}, "", err
	}
	if err := s.checkLimit(ctx, ownerID, uuid.Nil, in.CopyBytes); err != nil {
		return db.Photo{}, "", err
	}
	token, err := s.Tokens.Access(ctx, ownerID)
	if err != nil {
		return db.Photo{}, "", err
	}
	url, err := s.Drive.StartResumableUpload(ctx, token, google.UploadRequest{
		Name: in.Filename, MimeType: in.Mime, ParentID: g.DriveFolderID, Origin: origin, Size: in.Bytes,
	})
	if err != nil {
		return db.Photo{}, "", mapDriveErr(fmt.Errorf("start upload: %w", err))
	}
	// Checked again now that Drive has answered: other photos may have been
	// registered meanwhile.
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	if err := s.checkLimit(ctx, ownerID, uuid.Nil, in.CopyBytes); err != nil {
		return db.Photo{}, "", err
	}
	p, err := s.Q.CreatePhoto(ctx, db.CreatePhotoParams{
		GalleryID: g.ID, Filename: in.Filename, Mime: in.Mime, Bytes: in.Bytes,
		Width: in.Width, Height: in.Height, TakenAt: in.TakenAt, CopyBytes: in.CopyBytes,
	})
	if err != nil {
		return db.Photo{}, "", err
	}
	return p, url, nil
}

func (s *Service) ownedPhoto(ctx context.Context, ownerID, photoID uuid.UUID) (db.GetOwnedPhotoRow, error) {
	row, err := s.Q.GetOwnedPhoto(ctx, db.GetOwnedPhotoParams{ID: photoID, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.GetOwnedPhotoRow{}, ErrNotFound
	}
	return row, err
}

// PutSize stores one web-sized JPEG copy of the owner's photo. Copies bigger
// than what the photo was registered with count against the storage limit.
func (s *Service) PutSize(ctx context.Context, ownerID, photoID uuid.UUID, size media.Size, r io.Reader) error {
	row, err := s.ownedPhoto(ctx, ownerID, photoID)
	if err != nil {
		return err
	}
	staged, err := s.Media.Stage(row.GalleryID, row.ID, size, r)
	if err != nil {
		return err
	}
	defer staged.Discard()

	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	others, err := s.Media.PhotoBytes(row.GalleryID, row.ID, size)
	if err != nil {
		return err
	}
	if total := others + staged.Bytes; !row.CopyBytes.Valid || total > row.CopyBytes.Int64 {
		if err := s.checkLimit(ctx, ownerID, row.ID, total); err != nil {
			return err
		}
		if err := s.Q.SetCopyBytes(ctx, db.SetCopyBytesParams{ID: row.ID, CopyBytes: total}); err != nil {
			return err
		}
	}
	return staged.Commit()
}

// Complete confirms the original landed in the gallery's Drive folder and
// marks the photo ready.
func (s *Service) Complete(ctx context.Context, ownerID, photoID uuid.UUID, driveFileID string) (db.Photo, error) {
	row, err := s.ownedPhoto(ctx, ownerID, photoID)
	if err != nil {
		return db.Photo{}, err
	}
	if row.Status == "ready" {
		if row.DriveFileID != nil && *row.DriveFileID == driveFileID {
			return photoFromRow(row), nil
		}
		return db.Photo{}, fmt.Errorf("%w: photo already has a different file", ErrUploadIncomplete)
	}
	ok, err := s.Media.HasAll(row.GalleryID, row.ID)
	if err != nil {
		return db.Photo{}, err
	}
	if !ok {
		return db.Photo{}, ErrSizesMissing
	}
	token, err := s.Tokens.Access(ctx, ownerID)
	if err != nil {
		return db.Photo{}, err
	}
	info, err := s.Drive.GetFile(ctx, token, driveFileID)
	if errors.Is(err, google.ErrNotFound) {
		return db.Photo{}, fmt.Errorf("%w: file not in Drive", ErrUploadIncomplete)
	}
	if err != nil {
		return db.Photo{}, mapDriveErr(fmt.Errorf("get file: %w", err))
	}
	if info.Trashed || !contains(info.Parents, row.GalleryFolderID) || info.Size != row.Bytes {
		return db.Photo{}, fmt.Errorf("%w: file does not match the registered photo", ErrUploadIncomplete)
	}
	p, err := s.Q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: row.ID, DriveFileID: &driveFileID})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "photos_drive_file_id_key" {
		return db.Photo{}, fmt.Errorf("%w: file belongs to another photo", ErrUploadIncomplete)
	}
	return p, err
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func photoFromRow(r db.GetOwnedPhotoRow) db.Photo {
	return db.Photo{
		ID: r.ID, GalleryID: r.GalleryID, DriveFileID: r.DriveFileID, Filename: r.Filename,
		Mime: r.Mime, Bytes: r.Bytes, Width: r.Width, Height: r.Height, TakenAt: r.TakenAt,
		Position: r.Position, Status: r.Status, CreatedAt: r.CreatedAt,
	}
}

// OpenCopy opens one web-sized copy of a ready photo the owner owns. A foreign
// or missing photo, one still uploading, or a missing file is ErrNotFound.
func (s *Service) OpenCopy(ctx context.Context, ownerID, photoID uuid.UUID, size media.Size) (*os.File, error) {
	row, err := s.ownedPhoto(ctx, ownerID, photoID)
	if err != nil {
		return nil, err
	}
	if row.Status != "ready" {
		return nil, ErrNotFound
	}
	f, err := s.Media.Open(row.GalleryID, row.ID, size)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}
