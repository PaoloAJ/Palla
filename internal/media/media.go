// Package media keeps web-sized JPEG copies of photos on local disk.
package media

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// Size names one of the stored renditions of a photo.
type Size string

const (
	Small  Size = "s"
	Medium Size = "m"
	Large  Size = "l"
)

// Sizes lists every rendition stored for a photo.
var Sizes = []Size{Small, Medium, Large}

var (
	ErrBadSize = errors.New("media: unknown size")
	ErrNotJPEG = errors.New("media: not a JPEG")
	jpegMagic  = []byte{0xFF, 0xD8, 0xFF}
)

// ParseSize validates a size name received from outside.
func ParseSize(s string) (Size, error) {
	for _, sz := range Sizes {
		if string(sz) == s {
			return sz, nil
		}
	}
	return "", ErrBadSize
}

// Store is a directory of {Dir}/{gallery}/{photo}/{size}.jpg files.
type Store struct {
	Dir string
}

// Path returns where the given rendition lives on disk.
func (s *Store) Path(galleryID, photoID uuid.UUID, size Size) string {
	return filepath.Join(s.Dir, galleryID.String(), photoID.String(), string(size)+".jpg")
}

// Write stores r as the given rendition. The data must start with the JPEG
// magic bytes. It is written to a temp file and renamed into place, so readers
// never see a partial file and no temp file survives an error.
func (s *Store) Write(galleryID, photoID uuid.UUID, size Size, r io.Reader) error {
	br := bufio.NewReader(r)
	head, err := br.Peek(len(jpegMagic))
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("media: read header: %w", err)
	}
	if !bytes.Equal(head, jpegMagic) {
		return ErrNotJPEG
	}

	dest := s.Path(galleryID, photoID, size)
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("media: create dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("media: create temp: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if _, err := io.Copy(tmp, br); err != nil {
		tmp.Close()
		return fmt.Errorf("media: write: %w", err)
	}
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		return fmt.Errorf("media: chmod: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("media: close: %w", err)
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return fmt.Errorf("media: rename: %w", err)
	}
	return nil
}

// Open opens the given rendition; a missing file yields os.ErrNotExist.
func (s *Store) Open(galleryID, photoID uuid.UUID, size Size) (*os.File, error) {
	return os.Open(s.Path(galleryID, photoID, size))
}

// HasAll reports whether every rendition of the photo exists.
func (s *Store) HasAll(galleryID, photoID uuid.UUID) (bool, error) {
	for _, sz := range Sizes {
		_, err := os.Stat(s.Path(galleryID, photoID, sz))
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return true, nil
}

// ErrNilID refuses a removal that names no gallery or photo; with uuid.Nil
// the path would still be a real directory, so it is never built.
var ErrNilID = errors.New("media: nil id")

// RemovePhoto deletes every rendition of one photo: {Dir}/{gallery}/{photo}.
// A photo with no directory is not an error.
func (s *Store) RemovePhoto(galleryID, photoID uuid.UUID) error {
	if galleryID == uuid.Nil || photoID == uuid.Nil {
		return ErrNilID
	}
	return removeDir(filepath.Join(s.Dir, galleryID.String(), photoID.String()))
}

// RemoveGallery deletes every photo of one gallery: {Dir}/{gallery}. A
// gallery with no directory is not an error.
func (s *Store) RemoveGallery(galleryID uuid.UUID) error {
	if galleryID == uuid.Nil {
		return ErrNilID
	}
	return removeDir(filepath.Join(s.Dir, galleryID.String()))
}

func removeDir(dir string) error {
	// os.RemoveAll already treats a missing path as success.
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("media: remove %s: %w", dir, err)
	}
	return nil
}
