// Package media keeps web-sized JPEG copies of photos on local disk.
package media

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Size names one of the stored renditions of a photo.
type Size string

const (
	Small  Size = "s"
	Tile   Size = "t"
	Medium Size = "m"
	Large  Size = "l"
)

// Sizes lists every rendition stored for a photo.
var Sizes = []Size{Small, Tile, Medium, Large}

var (
	ErrBadSize = errors.New("media: unknown size")
	ErrNotJPEG = errors.New("media: not a JPEG")
	// ErrNoSpace means the disk is down to Store.MinFree.
	ErrNoSpace = errors.New("media: not enough free disk space")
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
	// MinFree is how many bytes must stay free on Dir's disk. Below that new
	// copies are refused, because the database usually shares the disk and
	// stops working when it fills. Zero means no check.
	MinFree uint64
}

// CheckSpace returns ErrNoSpace when the disk has less than MinFree left.
func (s *Store) CheckSpace() error {
	if s.MinFree == 0 {
		return nil
	}
	// A fresh server has no media directory until the first upload.
	if err := os.MkdirAll(s.Dir, 0o750); err != nil {
		return fmt.Errorf("media: create dir: %w", err)
	}
	free, err := freeBytes(s.Dir)
	if err != nil {
		return fmt.Errorf("media: free space: %w", err)
	}
	if free < s.MinFree {
		return fmt.Errorf("%w: %d MB left, keeping %d MB", ErrNoSpace, free>>20, s.MinFree>>20)
	}
	return nil
}

// Path returns where the given rendition lives on disk.
func (s *Store) Path(galleryID, photoID uuid.UUID, size Size) string {
	return filepath.Join(s.Dir, galleryID.String(), photoID.String(), string(size)+".jpg")
}

// Write stores r as the given rendition. The data must start with the JPEG
// magic bytes. It is written to a temp file and renamed into place, so readers
// never see a partial file and no temp file survives an error.
func (s *Store) Write(galleryID, photoID uuid.UUID, size Size, r io.Reader) error {
	c, err := s.Stage(galleryID, photoID, size, r)
	if err != nil {
		return err
	}
	defer c.Discard()
	return c.Commit()
}

// Staged is a rendition written to disk but not yet in place.
type Staged struct {
	// Bytes is its size.
	Bytes     int64
	tmp, dest string
}

// Commit puts the rendition in place, over any earlier one.
func (c *Staged) Commit() error {
	if err := os.Rename(c.tmp, c.dest); err != nil {
		return fmt.Errorf("media: rename: %w", err)
	}
	return nil
}

// Discard removes a rendition that wasn't committed; otherwise it does nothing.
func (c *Staged) Discard() { os.Remove(c.tmp) }

// Stage is the first half of Write: it checks r and stores it in a temp file.
// The caller must Discard the result, and Commit it first to keep it.
func (s *Store) Stage(galleryID, photoID uuid.UUID, size Size, r io.Reader) (staged *Staged, err error) {
	br := bufio.NewReader(r)
	head, err := br.Peek(len(jpegMagic))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("media: read header: %w", err)
	}
	if !bytes.Equal(head, jpegMagic) {
		return nil, ErrNotJPEG
	}
	if err := s.CheckSpace(); err != nil {
		return nil, err
	}

	dest := s.Path(galleryID, photoID, size)
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("media: create dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return nil, fmt.Errorf("media: create temp: %w", err)
	}
	defer func() {
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()

	n, err := io.Copy(tmp, br)
	if err != nil {
		tmp.Close()
		return nil, fmt.Errorf("media: write: %w", err)
	}
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		return nil, fmt.Errorf("media: chmod: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return nil, fmt.Errorf("media: close: %w", err)
	}
	return &Staged{Bytes: n, tmp: tmp.Name(), dest: dest}, nil
}

// PhotoBytes is the disk space of a photo's renditions, leaving out those
// named in except.
func (s *Store) PhotoBytes(galleryID, photoID uuid.UUID, except ...Size) (int64, error) {
	var total int64
	for _, sz := range Sizes {
		if slices.Contains(except, sz) {
			continue
		}
		info, err := os.Stat(s.Path(galleryID, photoID, sz))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		total += info.Size()
	}
	return total, nil
}

// Open opens the given rendition; a missing file yields os.ErrNotExist. Photos
// uploaded before the tile copy existed have none until a rebuild, so the
// medium one stands in for it.
func (s *Store) Open(galleryID, photoID uuid.UUID, size Size) (*os.File, error) {
	f, err := os.Open(s.Path(galleryID, photoID, size))
	if size == Tile && errors.Is(err, os.ErrNotExist) {
		return os.Open(s.Path(galleryID, photoID, Medium))
	}
	return f, err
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

// SweepOrphans removes copies that no database row owns. It looks only at
// UUID-named directories: {Dir}/{gallery} and {Dir}/{gallery}/{photo}. A
// directory is removed when exists says no row has its ID and its own
// modification time is before olderThan, so a copy written moments before its
// row is visible is left alone. Files, symlinks and names that are not UUIDs
// are never touched, and nothing is followed through a symlink. exists is
// called with kind "gallery" or "photo". A directory that can't be read or
// removed is reported in the returned error after the walk; the sweep still
// covers the rest. An error from exists stops the sweep at once.
func (s *Store) SweepOrphans(ctx context.Context, olderThan time.Time, exists func(kind string, id uuid.UUID) (bool, error)) (removed int, err error) {
	var errs []error
	galleries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		// A fresh server has no media directory until the first upload.
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("media: read %s: %w", s.Dir, err)
	}
	for _, ge := range galleries {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		gid, ok := uuidDir(ge)
		if !ok {
			continue
		}
		gdir := filepath.Join(s.Dir, ge.Name())
		live, err := exists("gallery", gid)
		if err != nil {
			return removed, errors.Join(append(errs, err)...)
		}
		if !live {
			if old, err := dirOlderThan(gdir, olderThan); err != nil {
				errs = append(errs, err)
			} else if old {
				if err := removeDir(gdir); err != nil {
					errs = append(errs, err)
				} else {
					removed++
				}
			}
			continue
		}
		photos, err := os.ReadDir(gdir)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, pe := range photos {
			pid, ok := uuidDir(pe)
			if !ok {
				continue
			}
			live, err := exists("photo", pid)
			if err != nil {
				return removed, errors.Join(append(errs, err)...)
			}
			if live {
				continue
			}
			pdir := filepath.Join(gdir, pe.Name())
			if old, err := dirOlderThan(pdir, olderThan); err != nil {
				errs = append(errs, err)
			} else if old {
				if err := removeDir(pdir); err != nil {
					errs = append(errs, err)
				} else {
					removed++
				}
			}
		}
	}
	return removed, errors.Join(errs...)
}

// uuidDir reports whether the entry is a real directory (not a symlink to
// one) named with a canonical lower-case UUID.
func uuidDir(e os.DirEntry) (uuid.UUID, bool) {
	if !e.Type().IsDir() {
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(e.Name())
	if err != nil || id == uuid.Nil || id.String() != e.Name() {
		return uuid.UUID{}, false
	}
	return id, true
}

func dirOlderThan(dir string, t time.Time) (bool, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.IsDir() && info.ModTime().Before(t), nil
}
