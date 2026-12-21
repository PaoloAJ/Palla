package download

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// contents opens each file with the bytes stored under its Key.
func contents(data map[string]string) func(context.Context, File) (io.ReadCloser, error) {
	return func(_ context.Context, f File) (io.ReadCloser, error) {
		s, ok := data[f.Key.(string)]
		if !ok {
			return nil, fmt.Errorf("%s: %w", f.Name, ErrSkip)
		}
		return io.NopCloser(strings.NewReader(s)), nil
	}
}

func readZip(t *testing.T, b []byte) []*zip.File {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	return r.File
}

func entryBytes(t *testing.T, f *zip.File) string {
	t.Helper()
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(files []*zip.File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Name)
	}
	return out
}

func TestZipStoresEntriesInOrder(t *testing.T) {
	t1 := time.Date(2026, 6, 1, 10, 30, 0, 0, time.UTC)
	t2 := time.Date(2025, 1, 2, 3, 4, 6, 0, time.UTC)
	files := []File{
		{Name: "b.jpg", Modified: t1, Key: "b"},
		{Name: "a.jpg", Modified: t2, Key: "a"},
	}
	var buf bytes.Buffer
	skipped, err := Zip(context.Background(), &buf, files, contents(map[string]string{"a": "AAAA", "b": "BB"}))
	if err != nil || len(skipped) != 0 {
		t.Fatalf("skipped = %v, err = %v", skipped, err)
	}
	got := readZip(t, buf.Bytes())
	if len(got) != 2 {
		t.Fatalf("entries = %v", names(got))
	}
	for i, want := range []struct {
		name, data string
		mod        time.Time
	}{{"b.jpg", "BB", t1}, {"a.jpg", "AAAA", t2}} {
		f := got[i]
		if f.Name != want.name || entryBytes(t, f) != want.data {
			t.Errorf("entry %d = %q %q, want %q %q", i, f.Name, entryBytes(t, f), want.name, want.data)
		}
		if f.Method != zip.Store {
			t.Errorf("%s: method = %d, want Store", f.Name, f.Method)
		}
		if !f.Modified.Equal(want.mod) {
			t.Errorf("%s: modified = %v, want %v", f.Name, f.Modified, want.mod)
		}
	}
}

func TestZipSkipsAndDedupes(t *testing.T) {
	files := []File{
		{Name: "IMG_1.JPG", Key: "1"},
		{Name: "gone.jpg", Key: "missing"},
		{Name: "IMG_1.JPG", Key: "2"},
		{Name: "img_1.jpg", Key: "3"},
		{Name: "noext", Key: "4"},
		{Name: "noext", Key: "5"},
	}
	var buf bytes.Buffer
	skipped, err := Zip(context.Background(), &buf, files, contents(map[string]string{"1": "one", "2": "two", "3": "three", "4": "four", "5": "five"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 1 || skipped[0].Key != "missing" {
		t.Errorf("skipped = %v, want the missing file", skipped)
	}
	got := readZip(t, buf.Bytes())
	want := []string{"IMG_1.JPG", "IMG_1 (2).JPG", "img_1 (3).jpg", "noext", "noext (2)"}
	if strings.Join(names(got), "|") != strings.Join(want, "|") {
		t.Fatalf("names = %q, want %q", names(got), want)
	}
	if entryBytes(t, got[1]) != "two" {
		t.Errorf("second IMG_1 holds %q", entryBytes(t, got[1]))
	}
}

// Path separators in a name would make an entry land outside the folder it
// is unzipped into.
func TestZipFlattensPaths(t *testing.T) {
	files := []File{{Name: "../../evil.jpg", Key: "1"}, {Name: `a\b.jpg`, Key: "2"}, {Name: "..", Key: "3"}}
	var buf bytes.Buffer
	if _, err := Zip(context.Background(), &buf, files, contents(map[string]string{"1": "x", "2": "y", "3": "z"})); err != nil {
		t.Fatal(err)
	}
	for _, f := range readZip(t, buf.Bytes()) {
		if strings.ContainsAny(f.Name, `/\`) || strings.Trim(f.Name, ".") == "" {
			t.Errorf("unsafe entry name %q", f.Name)
		}
	}
}

func TestZipStopsOnError(t *testing.T) {
	boom := errors.New("boom")
	var opened []string
	open := func(_ context.Context, f File) (io.ReadCloser, error) {
		opened = append(opened, f.Name)
		if f.Name == "b.jpg" {
			return nil, boom
		}
		return io.NopCloser(strings.NewReader("x")), nil
	}
	files := []File{{Name: "a.jpg"}, {Name: "b.jpg"}, {Name: "c.jpg"}}
	_, err := Zip(context.Background(), io.Discard, files, open)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if strings.Join(opened, ",") != "a.jpg,b.jpg" {
		t.Errorf("opened = %v, want to stop at b.jpg", opened)
	}
}

func TestZipStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opened := 0
	open := func(context.Context, File) (io.ReadCloser, error) {
		opened++
		return io.NopCloser(strings.NewReader("x")), nil
	}
	if _, err := Zip(ctx, io.Discard, []File{{Name: "a.jpg"}}, open); !errors.Is(err, context.Canceled) || opened != 0 {
		t.Errorf("err = %v, opened = %d", err, opened)
	}
}

func TestZipFilename(t *testing.T) {
	for title, want := range map[string]string{
		"Wedding":            "Wedding.zip",
		`A/B\C:D*E?F"G<H>I|`: "A_B_C_D_E_F_G_H_I_.zip",
		"tab\there":          "tab_here.zip",
		"Café 2026":          "Café 2026.zip",
		"":                   "gallery.zip",
		"   ":                "gallery.zip",
	} {
		if got := ZipFilename(title); got != want {
			t.Errorf("ZipFilename(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestZipWritesWallClockOnly(t *testing.T) {
	var buf bytes.Buffer
	mod := time.Date(2026, 12, 18, 14, 3, 22, 0, time.UTC)
	files := []File{{Name: "a.jpg", Modified: mod, Key: "a"}}
	if _, err := Zip(context.Background(), &buf, files, contents(map[string]string{"a": "A"})); err != nil {
		t.Fatal(err)
	}
	e := readZip(t, buf.Bytes())[0]
	d, tm := e.ModifiedDate, e.ModifiedTime
	got := fmt.Sprintf("%04d-%02d-%02d %02d:%02d:%02d", 1980+int(d>>9), d>>5&15, d&31, tm>>11, tm>>5&63, (tm&31)*2)
	if got != "2026-12-18 14:03:22" {
		t.Errorf("DOS time = %s, want 2026-12-18 14:03:22", got)
	}
	// Walk the extra field blocks: 0x5455 is the extended timestamp.
	for x := e.Extra; len(x) >= 4; {
		id, n := int(x[0])|int(x[1])<<8, int(x[2])|int(x[3])<<8
		if id == 0x5455 {
			t.Errorf("entry has an extended timestamp block")
		}
		if 4+n > len(x) {
			break
		}
		x = x[4+n:]
	}
}

func TestSafeNameEdgeCases(t *testing.T) {
	if got := SafeName("..", "fb"); got != "fb" {
		t.Errorf(`".." = %q, want fallback`, got)
	}
	if got := SafeName("a/b\\c.jpg", "fb"); strings.ContainsAny(got, `/\`) || got == "fb" {
		t.Errorf("separators kept: %q", got)
	}
	long := strings.Repeat("é", 150) // 300 bytes
	got := SafeName(long+".jpg", "fb")
	if len(got) > 200 || !utf8.ValidString(got) {
		t.Errorf("long name: %d bytes, valid=%v", len(got), utf8.ValidString(got))
	}
	if got := SafeName("a\x00b\x1f\n.jpg", "fb"); strings.ContainsFunc(got, unicode.IsControl) || !strings.HasSuffix(got, ".jpg") {
		t.Errorf("control chars kept: %q", got)
	}
	for _, name := range []string{"CON.jpg", "con", "NUL.tar.gz", "lpt1.png", "COM9.jpg"} {
		got := SafeName(name, "fb")
		stem := strings.ToUpper(strings.SplitN(got, ".", 2)[0])
		for _, r := range []string{"CON", "NUL", "PRN", "AUX", "COM9", "LPT1"} {
			if stem == r {
				t.Errorf("%q → %q is a reserved Windows name", name, got)
			}
		}
		if !strings.Contains(strings.ToLower(got), strings.ToLower(strings.SplitN(name, ".", 2)[0])) {
			t.Errorf("%q → %q lost the name", name, got)
		}
	}
	for _, name := range []string{". . .", "   ", "...", " . "} {
		if got := SafeName(name, "fb"); got != "fb" {
			t.Errorf("%q = %q, want fallback", name, got)
		}
	}
	if got := SafeName("photo. ", "fb"); strings.HasSuffix(got, ".") || strings.HasSuffix(got, " ") {
		t.Errorf("trailing dot or space kept: %q", got)
	}
}
