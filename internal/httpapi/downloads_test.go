package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"

	"palla/internal/gallery"
	"palla/internal/google"
)

// quietLogs sends slog output to a buffer for the rest of the test.
func quietLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// stock gives Drive file id some bytes.
func (e *env) stock(id string, data []byte) {
	e.drive.Mu.Lock()
	defer e.drive.Mu.Unlock()
	if e.drive.Contents == nil {
		e.drive.Contents = map[string][]byte{}
	}
	e.drive.Contents[id] = data
}

func (e *env) photoStatus(t *testing.T, id string) string {
	t.Helper()
	var s string
	if err := e.tx.QueryRow(context.Background(), "SELECT status FROM photos WHERE id = $1", id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *env) drivePhotoFile(t *testing.T, id string) string {
	t.Helper()
	var f string
	if err := e.tx.QueryRow(context.Background(), "SELECT drive_file_id FROM photos WHERE id = $1", id).Scan(&f); err != nil {
		t.Fatal(err)
	}
	return f
}

// stockedGallery is openGallery with Drive bytes for both photos.
func (e *env) stockedGallery(t *testing.T) (id, slug string, photos []string) {
	t.Helper()
	id, slug, photos = e.openGallery(t)
	for i, p := range photos {
		e.stock(e.drivePhotoFile(t, p), []byte("photo-"+strconv.Itoa(i)))
	}
	return id, slug, photos
}

func zipEntries(t *testing.T, body []byte) map[string]string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(b)
	}
	return out
}

func TestDownloadPhoto(t *testing.T) {
	e := newEnv(t)
	gid, photo := e.readyPhoto(t)
	e.stock("file-"+photo, []byte("original-bytes"))

	rec := e.do(nil, "GET", "/dl/photo/"+photo, nil)
	e.expect(t, rec, http.StatusOK, "")
	for k, want := range map[string]string{
		"Content-Type":           "image/jpeg",
		"Content-Length":         "14",
		"Content-Disposition":    "attachment; filename=a.jpg",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if rec.Body.String() != "original-bytes" {
		t.Errorf("body = %q", rec.Body)
	}

	if _, err := e.tx.Exec(context.Background(), "UPDATE photos SET filename = 'Café.jpg' WHERE id = $1", photo); err != nil {
		t.Fatal(err)
	}
	rec = e.do(nil, "GET", "/dl/photo/"+photo, nil)
	e.expect(t, rec, http.StatusOK, "")
	if got := rec.Header().Get("Content-Disposition"); got != "attachment; filename*=utf-8''Caf%C3%A9.jpg" {
		t.Errorf("Content-Disposition = %q", got)
	}

	// The owner downloads even with downloads off and the gallery expired.
	e.setGallery(t, gid, "downloads = false, expires_at = now() - interval '1 day'")
	e.expect(t, e.do(e.owner, "GET", "/dl/photo/"+photo, nil), http.StatusOK, "")
}

func TestDownloadPhotoPastPassword(t *testing.T) {
	e := newEnv(t)
	gid, slug, photo := e.passwordGallery(t)
	e.stock("file-"+photo, []byte("x"))
	rec := e.unlock(nil, slug, galleryPassword)
	cookie := accessCookie(t, rec, gid)
	e.expect(t, e.do(cookie, "GET", "/dl/photo/"+photo, nil), http.StatusOK, "")
	e.expect(t, e.do(cookie, "GET", "/dl/gallery/"+slug+".zip", nil), http.StatusOK, "")
}

func TestDownloadZip(t *testing.T) {
	e := newEnv(t)
	gid, slug, _ := e.stockedGallery(t)

	rec := e.do(nil, "GET", "/dl/gallery/"+slug+".zip", nil)
	e.expect(t, rec, http.StatusOK, "")
	for k, want := range map[string]string{
		"Content-Type":        "application/zip",
		"Content-Disposition": "attachment; filename=Wedding.zip",
		"Content-Length":      "",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	got := zipEntries(t, rec.Body.Bytes())
	if len(got) != 2 || got["a.jpg"] != "photo-0" || got["p.jpg"] != "photo-1" {
		t.Errorf("entries = %v", got)
	}

	e.setGallery(t, gid, `title = 'Ana/Ben: "Día"'`)
	rec = e.do(nil, "GET", "/dl/gallery/"+slug+".zip", nil)
	e.expect(t, rec, http.StatusOK, "")
	if got := rec.Header().Get("Content-Disposition"); got != "attachment; filename*=utf-8''Ana_Ben_%20_D%C3%ADa_.zip" {
		t.Errorf("Content-Disposition = %q", got)
	}

	// An empty gallery is still a valid zip.
	g := e.createGallery(t)
	rec = e.do(nil, "GET", "/dl/gallery/"+g.Slug+".zip", nil)
	e.expect(t, rec, http.StatusOK, "")
	if got := zipEntries(t, rec.Body.Bytes()); len(got) != 0 {
		t.Errorf("empty gallery entries = %v", got)
	}

	e.setGallery(t, gid, "downloads = false, expires_at = now() - interval '1 day'")
	e.expect(t, e.do(e.owner, "GET", "/dl/gallery/"+slug+".zip", nil), http.StatusOK, "")
}

func TestZipSkipsMissing(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.stockedGallery(t)
	third := e.dbPhoto(t, gid, "ready") // nothing in Drive

	rec := e.do(nil, "GET", "/dl/gallery/"+slug+".zip", nil)
	e.expect(t, rec, http.StatusOK, "")
	if got := zipEntries(t, rec.Body.Bytes()); len(got) != 2 {
		t.Errorf("entries = %v, want 2", got)
	}
	if s := e.photoStatus(t, third); s != "missing" {
		t.Errorf("third photo status = %q, want missing", s)
	}
	for _, p := range photos {
		if s := e.photoStatus(t, p); s != "ready" {
			t.Errorf("photo %s status = %q", p, s)
		}
	}
}

func TestZipAbortsConnectionMidStream(t *testing.T) {
	quietLogs(t)
	e := newEnv(t)
	_, slug, photos := e.openGallery(t)
	// Enough bytes that the headers and the first entry reach the client
	// before the second file fails.
	e.stock(e.drivePhotoFile(t, photos[0]), bytes.Repeat([]byte("x"), 256<<10))
	e.drive.Mu.Lock()
	e.drive.DownloadErr = map[string]error{e.drivePhotoFile(t, photos[1]): errors.New("drive went away")}
	e.drive.Mu.Unlock()

	srv := httptest.NewServer(e.h)
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/dl/gallery/" + slug + ".zip")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Fatal("body ended cleanly; want the connection dropped")
	}
	srv.Close() // wait for the handler before the test's transaction is touched again
}

func TestDownloadRefusals(t *testing.T) {
	const (
		photoGone    = "This photo is no longer available."
		downloadsOff = "Downloads are turned off for this gallery."
		paused       = "Downloads are paused. Please try again later."
		noGallery    = "Gallery not found"
	)
	e := newEnv(t)
	gid, slug, photos := e.stockedGallery(t)
	photo := "/dl/photo/" + photos[0]
	zipURL := "/dl/gallery/" + slug + ".zip"

	backLink := `<a href="/g/` + slug + `">Back to the gallery</a>`
	noBackLink := func(p string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if strings.Contains(rec.Body.String(), "Back to the gallery") {
			t.Errorf("%s: page links back to a gallery\n%s", p, rec.Body)
		}
	}

	// Unknown and malformed links.
	for _, p := range []string{"/dl/photo/nope", "/dl/photo/00000000-0000-0000-0000-000000000001"} {
		rec := e.do(nil, "GET", p, nil)
		expectPage(t, rec, http.StatusNotFound, photoGone)
		noBackLink(p, rec)
	}
	for _, p := range []string{"/dl/gallery/" + slug, "/dl/gallery/nope.zip", "/dl/gallery/ZZZZZZZZZZZZ.zip", "/dl/gallery/.zip"} {
		rec := e.do(nil, "GET", p, nil)
		expectPage(t, rec, http.StatusNotFound, noGallery)
		noBackLink(p, rec)
	}

	// A photo whose original is gone from Drive.
	gone := e.dbPhoto(t, gid, "ready")
	expectPage(t, e.do(nil, "GET", "/dl/photo/"+gone, nil), http.StatusNotFound, photoGone)
	if s := e.photoStatus(t, gone); s != "missing" {
		t.Errorf("status = %q, want missing", s)
	}
	expectPage(t, e.do(nil, "GET", "/dl/photo/"+gone, nil), http.StatusNotFound, photoGone)

	e.setGallery(t, gid, "downloads = false")
	for _, p := range []string{photo, zipURL} {
		rec := e.do(nil, "GET", p, nil)
		expectPage(t, rec, http.StatusForbidden, downloadsOff, "<h1>Wedding</h1>", backLink)
		if cd := rec.Header().Get("Content-Disposition"); cd != "" {
			t.Errorf("%s: Content-Disposition = %q on a refusal", p, cd)
		}
	}
	e.setGallery(t, gid, "downloads = true")
	// Refusals count against the zip limit too; start the rest afresh.
	e.clock.advance(zipBurst * zipEvery)

	e.tokens.Err = google.ErrReconnect
	for _, p := range []string{photo, zipURL} {
		rec := e.do(nil, "GET", p, nil)
		expectPage(t, rec, http.StatusServiceUnavailable, paused, backLink)
		if cd := rec.Header().Get("Content-Disposition"); cd != "" {
			t.Errorf("%s: Content-Disposition = %q on a refusal", p, cd)
		}
	}
	e.tokens.Err = nil

	rec := e.do(e.owner, "PATCH", "/api/galleries/"+gid, []byte(`{"password":"`+galleryPassword+`"}`))
	e.expect(t, rec, http.StatusOK, "")
	for _, p := range []string{photo, zipURL} {
		rec := e.do(nil, "GET", p, nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/g/"+slug {
			t.Errorf("%s locked: %d Location %q", p, rec.Code, rec.Header().Get("Location"))
		}
		// Another photographer is a visitor here.
		if rec := e.do(e.other, "GET", p, nil); rec.Code != http.StatusSeeOther {
			t.Errorf("%s locked, other photographer: %d", p, rec.Code)
		}
	}

	e.setGallery(t, gid, "expires_at = now() - interval '1 day'")
	// Expired reads as unknown, whoever asks, and never names the gallery.
	expectPage(t, e.do(nil, "GET", photo, nil), http.StatusNotFound, photoGone)
	expectPage(t, e.do(nil, "GET", zipURL, nil), http.StatusNotFound, noGallery)
	for _, p := range []string{photo, zipURL} {
		if rec := e.do(nil, "GET", p, nil); strings.Contains(rec.Body.String(), "Wedding") {
			t.Errorf("%s: expired gallery's title leaks\n%s", p, rec.Body)
		}
	}

	e.drive.Mu.Lock()
	defer e.drive.Mu.Unlock()
	if n := len(e.drive.Downloads); n != 1 {
		t.Errorf("Drive downloads = %d, want only the missing photo's", n)
	}
}

func TestDownloadAllLinkVisibility(t *testing.T) {
	e := newEnv(t)
	gid, slug, _ := e.openGallery(t)
	link := `<a class="download-all" href="/dl/gallery/` + slug + `.zip">Download all</a>`
	grid := `<ul class="grid" id="photos" data-downloads="true">`

	rec := e.do(nil, "GET", "/g/"+slug, nil)
	expectPage(t, rec, http.StatusOK, link, grid)

	e.setGallery(t, gid, "downloads = false")
	rec = e.do(nil, "GET", "/g/"+slug, nil)
	expectPage(t, rec, http.StatusOK, `<ul class="grid" id="photos">`)
	if strings.Contains(rec.Body.String(), "Download") || strings.Contains(rec.Body.String(), "data-downloads") {
		t.Errorf("downloads off: page offers downloads\n%s", rec.Body)
	}
	if rec := e.do(e.other, "GET", "/g/"+slug, nil); strings.Contains(rec.Body.String(), "Download all") {
		t.Error("downloads off: another photographer sees Download all")
	}

	// The owner can always download, so the owner always sees the link.
	expectPage(t, e.do(e.owner, "GET", "/g/"+slug, nil), http.StatusOK, link, grid)

	// A locked gallery shows its password page to a visitor, with no link.
	e.setGallery(t, gid, "downloads = true")
	e.expect(t, e.do(e.owner, "PATCH", "/api/galleries/"+gid, []byte(`{"password":"`+galleryPassword+`"}`)), http.StatusOK, "")
	if rec := e.do(nil, "GET", "/g/"+slug, nil); strings.Contains(rec.Body.String(), "Download all") {
		t.Error("locked gallery shows Download all")
	}
}

// brokenDrive serves every original as a body of unknown length that fails
// after some bytes, as when Drive drops the connection mid-file.
type brokenDrive struct{ gallery.Drive }

func (brokenDrive) Download(ctx context.Context, accessToken, id string) (io.ReadCloser, int64, error) {
	body := io.MultiReader(bytes.NewReader(bytes.Repeat([]byte("x"), 256<<10)), iotest.ErrReader(errors.New("drive went away")))
	return io.NopCloser(body), -1, nil
}

// Without a Content-Length, a single original cut short must drop the
// connection too, or the client keeps a truncated photo that looks complete.
func TestDownloadPhotoAbortsConnectionMidStream(t *testing.T) {
	quietLogs(t)
	e := newEnv(t)
	_, photo := e.readyPhoto(t)
	e.svc.Drive = brokenDrive{e.svc.Drive}

	srv := httptest.NewServer(e.h)
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/dl/photo/" + photo)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if resp.ContentLength != -1 {
		t.Fatalf("Content-Length = %d, want none", resp.ContentLength)
	}
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Fatal("body ended cleanly; want the connection dropped")
	}
	srv.Close() // wait for the handler before the test's transaction is touched again
}
