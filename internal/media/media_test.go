package media

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	for _, sz := range []Size{Small, Medium} {
		if err := st.Write(g, p, sz, bytes.NewReader(jpegBytes)); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := st.HasAll(g, p); err != nil || ok {
		t.Fatalf("s,m: %v %v", ok, err)
	}
	if err := st.Write(g, p, Large, bytes.NewReader(jpegBytes)); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.HasAll(g, p); err != nil || !ok {
		t.Fatalf("all: %v %v", ok, err)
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
