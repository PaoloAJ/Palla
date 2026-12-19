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
	ew, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: modified})
	if err != nil {
		return err
	}
	_, err = io.Copy(ew, body)
	return err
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

// SafeName replaces characters that aren't allowed in a filename on some
// system (path separators, Windows' reserved characters and control
// characters) with "_". A name that ends up empty or all dots becomes
// fallback.
func SafeName(name, fallback string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name))
	if strings.Trim(name, ".") == "" {
		return fallback
	}
	return name
}

// ZipFilename is the download name of a zip of a gallery titled title.
func ZipFilename(title string) string {
	return SafeName(title, "gallery") + ".zip"
}
