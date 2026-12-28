package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var jpegBytes = []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3, 4}

func TestParseSize(t *testing.T) {
	for _, s := range []string{"s", "m", "l"} {
		got, err := ParseSize(s)
		if err != nil || string(got) != s {
			t.Errorf("ParseSize(%q) = %q, %v", s, got, err)
		}
	}
	for _, s := range []string{"x", "", "../s"} {
		if _, err := ParseSize(s); !errors.Is(err, ErrBadSize) {
			t.Errorf("ParseSize(%q) err = %v, want ErrBadSize", s, err)
		}
	}
}

func TestWriteThenOpen(t *testing.T) {
	st := &Store{Dir: t.TempDir()}
	g, p := uuid.New(), uuid.New()
	if err := st.Write(g, p, Medium, bytes.NewReader(jpegBytes)); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(st.Dir, g.String(), p.String(), "m.jpg")
	if got := st.Path(g, p, Medium); got != want {
		t.Fatalf("Path = %q, want %q", got, want)
	}
	f, err := st.Open(g, p, Medium)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	if !bytes.Equal(b, jpegBytes) {
		t.Fatalf("bytes = %v", b)
	}
	if _, err := st.Open(g, p, Small); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing Open err = %v", err)
	}
}

func TestWriteRejectsNonJPEG(t *testing.T) {
	st := &Store{Dir: t.TempDir()}
	g, p := uuid.New(), uuid.New()
	png := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	if err := st.Write(g, p, Small, bytes.NewReader(png)); !errors.Is(err, ErrNotJPEG) {
		t.Fatalf("err = %v", err)
	}
	if err := st.Write(g, p, Small, bytes.NewReader(nil)); !errors.Is(err, ErrNotJPEG) {
		t.Fatalf("empty err = %v", err)
	}
	if _, err := os.Stat(st.Path(g, p, Small)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file left behind: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(st.Path(g, p, Small))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("photo directory exists after rejected write: %v", err)
	}
}

func TestWriteReaderErrorLeavesNothing(t *testing.T) {
	st := &Store{Dir: t.TempDir()}
	g, p := uuid.New(), uuid.New()
	body := http.MaxBytesReader(nil, io.NopCloser(strings.NewReader(string(jpegBytes)+strings.Repeat("x", 100))), 20)
	err := st.Write(g, p, Large, body)
	var mbe *http.MaxBytesError
	if !errors.As(err, &mbe) {
		t.Fatalf("err = %v, want MaxBytesError", err)
	}
	entries, err := os.ReadDir(filepath.Dir(st.Path(g, p, Large)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("leftover files: %v", entries)
	}
}

func TestWriteOverwrites(t *testing.T) {
	st := &Store{Dir: t.TempDir()}
	g, p := uuid.New(), uuid.New()
	second := append([]byte{0xFF, 0xD8, 0xFF}, []byte("second")...)
	for _, b := range [][]byte{jpegBytes, second} {
		if err := st.Write(g, p, Large, bytes.NewReader(b)); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(st.Path(g, p, Large))
	if !bytes.Equal(got, second) {
		t.Fatalf("got %v", got)
	}
	entries, err := os.ReadDir(filepath.Dir(st.Path(g, p, Large)))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %v", entries)
	}
}

func TestHasAll(t *testing.T) {
	st := &Store{Dir: t.TempDir()}
	g, p := uuid.New(), uuid.New()
	if ok, err := st.HasAll(g, p); err != nil || ok {
		t.Fatalf("empty: %v %v", ok, err)
	}
	for _, sz := range []Size{Small, Tile, Medium} {
		if err := st.Write(g, p, sz, bytes.NewReader(jpegBytes)); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := st.HasAll(g, p); err != nil || ok {
		t.Fatalf("s,t,m: %v %v", ok, err)
	}
	if err := st.Write(g, p, Large, bytes.NewReader(jpegBytes)); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.HasAll(g, p); err != nil || !ok {
		t.Fatalf("all: %v %v", ok, err)
	}
}

// Photos uploaded before the tile copy existed get the medium one in its
// place until a rebuild makes theirs. No other size is stood in for.
func TestOpenTileFallsBackToMedium(t *testing.T) {
	st := &Store{Dir: t.TempDir()}
	g, p := uuid.New(), uuid.New()
	if _, err := st.Open(g, p, Tile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no copies: err = %v, want ErrNotExist", err)
	}
	medium := append(append([]byte{}, jpegBytes...), 'm')
	if err := st.Write(g, p, Medium, bytes.NewReader(medium)); err != nil {
		t.Fatal(err)
	}
	read := func() []byte {
		t.Helper()
		f, err := st.Open(g, p, Tile)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if got := read(); !bytes.Equal(got, medium) {
		t.Errorf("without a tile copy: got %q, want the medium one", got)
	}
	if err := st.Write(g, p, Tile, bytes.NewReader(jpegBytes)); err != nil {
		t.Fatal(err)
	}
	if got := read(); !bytes.Equal(got, jpegBytes) {
		t.Errorf("with a tile copy: got %q, want it", got)
	}
	for _, sz := range []Size{Small, Large} {
		if _, err := st.Open(g, p, sz); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: err = %v, want ErrNotExist", sz, err)
		}
	}
}

// Copies are readable by the palla user and its group only (files 0640,
// directories 0750), not by other accounts on the server.
func TestWritePermissions(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	g, p := uuid.New(), uuid.New()
	if err := s.Write(g, p, Small, bytes.NewReader([]byte{0xFF, 0xD8, 0xFF, 1})); err != nil {
		t.Fatal(err)
	}
	path := s.Path(g, p, Small)
	for name, tc := range map[string]struct {
		path string
		want os.FileMode
	}{
		"file":        {path, 0o640},
		"photo dir":   {filepath.Dir(path), 0o750},
		"gallery dir": {filepath.Dir(filepath.Dir(path)), 0o750},
	} {
		info, err := os.Stat(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != tc.want {
			t.Errorf("%s mode = %o, want %o", name, got, tc.want)
		}
	}
}

// fill writes every rendition of a photo so it has a directory on disk.
func fill(t *testing.T, s *Store, galleryID, photoID uuid.UUID) {
	t.Helper()
	for _, sz := range Sizes {
		if err := s.Write(galleryID, photoID, sz, bytes.NewReader(jpegBytes)); err != nil {
			t.Fatal(err)
		}
	}
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

func TestRemovePhotoOnlyThatDir(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	g, p, sibling := uuid.New(), uuid.New(), uuid.New()
	fill(t, s, g, p)
	fill(t, s, g, sibling)

	if err := s.RemovePhoto(g, p); err != nil {
		t.Fatal(err)
	}
	if exists(t, filepath.Join(s.Dir, g.String(), p.String())) {
		t.Error("photo directory survived")
	}
	if ok, err := s.HasAll(g, sibling); err != nil || !ok {
		t.Errorf("sibling photo: HasAll = %v, %v", ok, err)
	}
}

func TestRemoveGallery(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	g, other, p, q := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	fill(t, s, g, p)
	fill(t, s, other, q)

	if err := s.RemoveGallery(g); err != nil {
		t.Fatal(err)
	}
	if exists(t, filepath.Join(s.Dir, g.String())) {
		t.Error("gallery directory survived")
	}
	if ok, err := s.HasAll(other, q); err != nil || !ok {
		t.Errorf("other gallery: HasAll = %v, %v", ok, err)
	}
	if !exists(t, s.Dir) {
		t.Error("media root removed")
	}
}

func TestRemoveGalleryNilID(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	g, p := uuid.New(), uuid.New()
	fill(t, s, g, p)

	if err := s.RemoveGallery(uuid.Nil); err == nil {
		t.Error("RemoveGallery(uuid.Nil): want an error")
	}
	if err := s.RemovePhoto(uuid.Nil, p); err == nil {
		t.Error("RemovePhoto(uuid.Nil, p): want an error")
	}
	if err := s.RemovePhoto(g, uuid.Nil); err == nil {
		t.Error("RemovePhoto(g, uuid.Nil): want an error")
	}
	if ok, err := s.HasAll(g, p); err != nil || !ok {
		t.Errorf("after refused removals: HasAll = %v, %v", ok, err)
	}
}

func TestRemoveMissingDirIsNil(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if err := s.RemovePhoto(uuid.New(), uuid.New()); err != nil {
		t.Errorf("RemovePhoto: %v", err)
	}
	if err := s.RemoveGallery(uuid.New()); err != nil {
		t.Errorf("RemoveGallery: %v", err)
	}
	// A store whose root was never created is fine too.
	missing := &Store{Dir: filepath.Join(t.TempDir(), "never-made")}
	if err := missing.RemoveGallery(uuid.New()); err != nil {
		t.Errorf("RemoveGallery under a missing root: %v", err)
	}
}

func TestSweepOrphansMissingRoot(t *testing.T) {
	s := &Store{Dir: filepath.Join(t.TempDir(), "not-created-yet")}
	removed, err := s.SweepOrphans(context.Background(), time.Now(), func(string, uuid.UUID) (bool, error) {
		t.Fatal("exists called with no directory")
		return false, nil
	})
	if removed != 0 || err != nil {
		t.Errorf("got (%d, %v), want (0, nil)", removed, err)
	}
}

func TestMinFree(t *testing.T) {
	s := &Store{Dir: filepath.Join(t.TempDir(), "not", "there", "yet"), MinFree: 1}
	if err := s.CheckSpace(); err != nil {
		t.Fatalf("plenty of space: %v", err)
	}
	s.MinFree = math.MaxUint64
	if err := s.CheckSpace(); !errors.Is(err, ErrNoSpace) {
		t.Fatalf("err = %v, want ErrNoSpace", err)
	}
	g, p := uuid.New(), uuid.New()
	if err := s.Write(g, p, Small, bytes.NewReader([]byte{0xFF, 0xD8, 0xFF, 0xD9})); !errors.Is(err, ErrNoSpace) {
		t.Fatalf("write: err = %v, want ErrNoSpace", err)
	}
	if exists(t, s.Path(g, p, Small)) {
		t.Error("a copy was written")
	}
}
