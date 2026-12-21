// Package download streams files to a client, one at a time, as a zip.
package download

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ErrSkip, wrapped in an error from Zip's open function, leaves that file out
// and carries on with the next.
var ErrSkip = errors.New("download: skip file")

// File is one entry of a zip. Key is for the open function.
type File struct {
	Name     string
	Modified time.Time
	Key      any
}

// Zip writes files to w as a zip, in order, each opened only when its turn
// comes. Entries are stored, not compressed: photos don't shrink, and storing
// keeps the server's work to copying bytes. A file whose open error wraps
// ErrSkip is left out and returned in skipped; any other error stops the zip
// and is returned, leaving w holding a truncated archive.
func Zip(ctx context.Context, w io.Writer, files []File, open func(context.Context, File) (io.ReadCloser, error)) (skipped []File, err error) {
	zw := zip.NewWriter(w)
	taken := map[string]bool{}
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return skipped, err
		}
		body, err := open(ctx, f)
		if errors.Is(err, ErrSkip) {
			skipped = append(skipped, f)
			continue
		}
		if err != nil {
			return skipped, err
		}
		err = writeEntry(zw, uniqueName(SafeName(f.Name, "photo"), taken), f.Modified, body)
		if cerr := body.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return skipped, err
		}
	}
	return skipped, zw.Close()
}

func writeEntry(zw *zip.Writer, name string, modified time.Time, body io.Reader) error {
	// Only the DOS fields are set. A non-zero Modified would make the writer add
	// an extended timestamp (a UTC instant), which unzip tools convert to the
	// reader's time zone; the DOS fields are shown as written.
	ew, err := zw.CreateHeader(&zip.FileHeader{
		Name:         name,
		Method:       zip.Store,
		ModifiedDate: dosDate(modified),
		ModifiedTime: dosTime(modified),
	})
	if err != nil {
		return err
	}
	_, err = io.Copy(ew, body)
	return err
}

// dosDate and dosTime encode t's own wall-clock fields, whatever its zone, in
// the MS-DOS format zip headers use (2-second resolution, years from 1980). A
// zero time, or one before 1980, becomes 1980-01-01 00:00:00.
func dosDate(t time.Time) uint16 {
	if t.IsZero() || t.Year() < 1980 {
		return 1<<5 | 1
	}
	y := min(t.Year()-1980, 127)
	return uint16(y<<9 | int(t.Month())<<5 | t.Day())
}

func dosTime(t time.Time) uint16 {
	if t.IsZero() || t.Year() < 1980 {
		return 0
	}
	return uint16(t.Hour()<<11 | t.Minute()<<5 | t.Second()/2)
}

// uniqueName returns name, or "name (2).ext", "name (3).ext" and so on when
// it is already taken, and marks the result taken. Names are compared without
// case because macOS and Windows unzip into case-insensitive folders.
func uniqueName(name string, taken map[string]bool) string {
	ext := path.Ext(name)
	if ext == name {
		ext = "" // a dotfile has no extension
	}
	base := strings.TrimSuffix(name, ext)
	out := name
	for n := 2; taken[strings.ToLower(out)]; n++ {
		out = base + " (" + strconv.Itoa(n) + ")" + ext
	}
	taken[strings.ToLower(out)] = true
	return out
}

// maxNameBytes bounds a file name; most file systems allow 255 bytes, and the
// rest is room for " (2)" and for ".zip".
const maxNameBytes = 200

var windowsReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// SafeName makes name usable as a filename on any system. Control characters,
// path separators and Windows' reserved characters become "_".
// Trailing dots and spaces (Windows strips them) are removed, a name that is
// a reserved Windows device name (CON, NUL, COM1 ... with or without an
// extension) gets a "_" in front, and the result is cut to 200 bytes without
// splitting a character, keeping the extension. A name that ends up empty or
// all dots becomes fallback.
func SafeName(name, fallback string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), strings.ContainsRune(`/\:*?"<>|`, r):
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if name == "" {
		return fallback
	}
	stem := strings.ToUpper(strings.TrimRight(strings.SplitN(name, ".", 2)[0], " "))
	if windowsReserved[stem] {
		name = "_" + name
	}
	return truncateName(name, maxNameBytes)
}

// truncateName cuts name to at most n bytes at a character boundary, trimming
// the stem rather than a short extension.
func truncateName(name string, n int) string {
	if len(name) <= n {
		return name
	}
	ext := path.Ext(name)
	if ext == name || len(ext) > 20 {
		ext = ""
	}
	stem := name[:len(name)-len(ext)]
	cut := n - len(ext)
	for cut > 0 && !utf8.RuneStart(stem[cut]) {
		cut--
	}
	return strings.TrimRight(stem[:cut], ". ") + ext
}

// ZipFilename is the download name of a zip of a gallery titled title.
func ZipFilename(title string) string {
	return SafeName(title, "gallery") + ".zip"
}
