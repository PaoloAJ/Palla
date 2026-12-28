package gallery_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/gallery/gallerytest"
	"palla/internal/google"
	"palla/internal/media"
)

var jpegBytes = []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3}

func validInput() gallery.PhotoInput {
	return gallery.PhotoInput{Filename: "a.jpg", Mime: "image/jpeg", Bytes: 1000, Width: 400, Height: 300}
}

func newGallery(t *testing.T, f *fixture) db.Gallery {
	t.Helper()
	g, err := f.svc.Create(context.Background(), f.owner.ID, "G")
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func photoCount(t *testing.T, f *fixture) int {
	t.Helper()
	var n int
	if err := f.tx.QueryRow(context.Background(), "SELECT count(*) FROM photos").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func sessions(f *fixture) []google.UploadRequest {
	f.drive.Mu.Lock()
	defer f.drive.Mu.Unlock()
	return append([]google.UploadRequest(nil), f.drive.Sessions...)
}

func writeAll(t *testing.T, f *fixture, owner, photoID uuid.UUID) {
	t.Helper()
	for _, sz := range media.Sizes {
		if err := f.svc.PutSize(context.Background(), owner, photoID, sz, bytes.NewReader(jpegBytes)); err != nil {
			t.Fatal(err)
		}
	}
}

func otherUser(t *testing.T, f *fixture) db.User {
	t.Helper()
	u, err := f.q.UpsertUser(context.Background(), db.UpsertUserParams{GoogleSub: "other-" + t.Name(), Email: "x@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestRegisterOpensSessionInGalleryFolder(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	in := validInput()
	p, url, err := f.svc.RegisterPhoto(context.Background(), f.owner.ID, g.ID, in, "https://palla.example")
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://upload.example/1" {
		t.Errorf("url = %q", url)
	}
	ss := sessions(f)
	if len(ss) != 1 {
		t.Fatalf("sessions = %v", ss)
	}
	want := google.UploadRequest{Name: "a.jpg", MimeType: "image/jpeg", ParentID: g.DriveFolderID, Origin: "https://palla.example", Size: 1000}
	if ss[0] != want {
		t.Errorf("session = %+v, want %+v", ss[0], want)
	}
	if p.Status != "uploading" || p.GalleryID != g.ID || p.Bytes != 1000 || p.DriveFileID != nil {
		t.Errorf("photo = %+v", p)
	}
}

// With the disk almost full nothing is sent to Drive and no row is made.
func TestRegisterRefusesOnAFullDisk(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	f.svc.Media.MinFree = math.MaxUint64
	if _, _, err := f.svc.RegisterPhoto(context.Background(), f.owner.ID, g.ID, validInput(), "https://palla.example"); !errors.Is(err, media.ErrNoSpace) {
		t.Fatalf("err = %v, want ErrNoSpace", err)
	}
	if ss := sessions(f); len(ss) != 0 {
		t.Errorf("upload sessions opened: %v", ss)
	}
}

func TestRegisterRejects(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*gallery.PhotoInput)
		want   error
	}{
		{"heic", func(in *gallery.PhotoInput) { in.Mime = "image/heic" }, gallery.ErrUnsupportedType},
		{"too large", func(in *gallery.PhotoInput) { in.Bytes = 200<<20 + 1 }, gallery.ErrTooLarge},
		{"zero bytes", func(in *gallery.PhotoInput) { in.Bytes = 0 }, gallery.ErrInvalid},
		{"zero width", func(in *gallery.PhotoInput) { in.Width = 0 }, gallery.ErrInvalid},
		{"huge height", func(in *gallery.PhotoInput) { in.Height = 100001 }, gallery.ErrInvalid},
		{"empty name", func(in *gallery.PhotoInput) { in.Filename = "" }, gallery.ErrInvalid},
		{"long name", func(in *gallery.PhotoInput) { in.Filename = strings.Repeat("a", 256) }, gallery.ErrInvalid},
		{"NUL in name", func(in *gallery.PhotoInput) { in.Filename = "a\x00.jpg" }, gallery.ErrInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "root-1", false)
			g := newGallery(t, f)
			in := validInput()
			tc.mutate(&in)
			if _, _, err := f.svc.RegisterPhoto(context.Background(), f.owner.ID, g.ID, in, "o"); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(sessions(f)) != 0 || photoCount(t, f) != 0 {
				t.Error("session or row created")
			}
		})
	}
}

// macOS and Linux allow newlines and tabs in filenames; such a file still
// uploads under its own name.
func TestRegisterAcceptsOddButLegalFilenames(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	for _, name := range []string{"line\nbreak.jpg", "tab\there.jpg", "café 🎉.jpg"} {
		in := validInput()
		in.Filename = name
		if _, _, err := f.svc.RegisterPhoto(context.Background(), f.owner.ID, g.ID, in, "o"); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestRegisterAcceptsLimits(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	in := validInput()
	in.Mime, in.Bytes, in.Width, in.Height = "image/png", 200<<20, 100000, 1
	if _, _, err := f.svc.RegisterPhoto(context.Background(), f.owner.ID, g.ID, in, "o"); err != nil {
		t.Fatal(err)
	}
}

func TestRegisterStorageFull(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	f.drive.StartErr = google.ErrStorageFull
	if _, _, err := f.svc.RegisterPhoto(context.Background(), f.owner.ID, g.ID, validInput(), "o"); !errors.Is(err, google.ErrStorageFull) {
		t.Fatalf("err = %v", err)
	}
	if photoCount(t, f) != 0 {
		t.Error("row created")
	}
}

func TestRegisterUnauthorizedMeansReconnect(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	f.drive.StartErr = google.ErrUnauthorized
	if _, _, err := f.svc.RegisterPhoto(context.Background(), f.owner.ID, g.ID, validInput(), "o"); !errors.Is(err, google.ErrReconnect) {
		t.Fatalf("err = %v", err)
	}
}

func TestForeignPhoto(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, validInput(), "o")
	if err != nil {
		t.Fatal(err)
	}
	other := otherUser(t, f)
	if _, _, err := f.svc.RegisterPhoto(ctx, other.ID, g.ID, validInput(), "o"); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("register: err = %v", err)
	}
	if len(sessions(f)) != 1 {
		t.Error("session opened for foreign gallery")
	}
	if err := f.svc.PutSize(ctx, other.ID, p.ID, media.Small, bytes.NewReader(jpegBytes)); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("put: err = %v", err)
	}
	if _, err := f.svc.Complete(ctx, other.ID, p.ID, "file-1"); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("complete: err = %v", err)
	}
	if err := f.svc.PutSize(ctx, f.owner.ID, uuid.New(), media.Small, bytes.NewReader(jpegBytes)); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("put missing: err = %v", err)
	}
	entries, err := os.ReadDir(f.svc.Media.Dir)
	if err != nil || len(entries) != 0 {
		t.Errorf("media dir = %v, %v", entries, err)
	}
}

func TestPutSizeRejectsNonJPEG(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	p, _, err := f.svc.RegisterPhoto(context.Background(), f.owner.ID, g.ID, validInput(), "o")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.PutSize(context.Background(), f.owner.ID, p.ID, media.Small, bytes.NewReader([]byte("nope"))); !errors.Is(err, media.ErrNotJPEG) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.svc.Media.Dir, g.ID.String(), p.ID.String(), "s.jpg")); err == nil {
		t.Error("file written")
	}
}

func TestCompleteHappyPath(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, validInput(), "o")
	if err != nil {
		t.Fatal(err)
	}
	writeAll(t, f, f.owner.ID, p.ID)
	f.drive.Files = map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1000, Parents: []string{g.DriveFolderID}}}
	got, err := f.svc.Complete(ctx, f.owner.ID, p.ID, "file-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "ready" || got.DriveFileID == nil || *got.DriveFileID != "file-1" {
		t.Fatalf("photo = %+v", got)
	}
	again, err := f.svc.Complete(ctx, f.owner.ID, p.ID, "file-1")
	if err != nil || again.ID != got.ID || again.Status != "ready" {
		t.Fatalf("again = %+v, %v", again, err)
	}
	if _, err := f.svc.Complete(ctx, f.owner.ID, p.ID, "file-2"); !errors.Is(err, gallery.ErrUploadIncomplete) {
		t.Errorf("different id: err = %v", err)
	}
}

func TestCompleteSizesMissing(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, validInput(), "o")
	if err != nil {
		t.Fatal(err)
	}
	for _, sz := range []media.Size{media.Small, media.Medium} {
		if err := f.svc.PutSize(ctx, f.owner.ID, p.ID, sz, bytes.NewReader(jpegBytes)); err != nil {
			t.Fatal(err)
		}
	}
	f.drive.Files = map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1000, Parents: []string{g.DriveFolderID}}}
	if _, err := f.svc.Complete(ctx, f.owner.ID, p.ID, "file-1"); !errors.Is(err, gallery.ErrSizesMissing) {
		t.Fatalf("err = %v", err)
	}
	assertUploading(t, f, p.ID)
}

func assertUploading(t *testing.T, f *fixture, id uuid.UUID) {
	t.Helper()
	row, err := f.q.GetOwnedPhoto(context.Background(), db.GetOwnedPhotoParams{ID: id, OwnerID: f.owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != "uploading" || row.DriveFileID != nil {
		t.Errorf("photo = %+v", row)
	}
}

func TestCompleteWrongFile(t *testing.T) {
	cases := []struct {
		name string
		file func(folder string) map[string]google.FileInfo
	}{
		{"absent", func(string) map[string]google.FileInfo { return nil }},
		{"other folder", func(string) map[string]google.FileInfo {
			return map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1000, Parents: []string{"elsewhere"}}}
		}},
		{"trashed", func(folder string) map[string]google.FileInfo {
			return map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1000, Parents: []string{folder}, Trashed: true}}
		}},
		{"size off by one", func(folder string) map[string]google.FileInfo {
			return map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1001, Parents: []string{folder}}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "root-1", false)
			ctx := context.Background()
			g := newGallery(t, f)
			p, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, validInput(), "o")
			if err != nil {
				t.Fatal(err)
			}
			writeAll(t, f, f.owner.ID, p.ID)
			f.drive.Files = tc.file(g.DriveFolderID)
			if _, err := f.svc.Complete(ctx, f.owner.ID, p.ID, "file-1"); !errors.Is(err, gallery.ErrUploadIncomplete) {
				t.Fatalf("err = %v", err)
			}
			assertUploading(t, f, p.ID)
		})
	}
}

type unauthorizedFileDrive struct{ *gallerytest.FakeDrive }

func (unauthorizedFileDrive) GetFile(context.Context, string, string) (google.FileInfo, error) {
	return google.FileInfo{}, google.ErrUnauthorized
}

func TestCompleteUnauthorizedMeansReconnect(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, validInput(), "o")
	if err != nil {
		t.Fatal(err)
	}
	writeAll(t, f, f.owner.ID, p.ID)
	f.svc.Drive = unauthorizedFileDrive{f.drive}
	if _, err := f.svc.Complete(ctx, f.owner.ID, p.ID, "file-1"); !errors.Is(err, google.ErrReconnect) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetReturnsOnlyReadyPhotosInOrder(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	var ids []uuid.UUID
	for _, name := range []string{"first", "pending", "third"} {
		p, err := f.q.CreatePhoto(ctx, db.CreatePhotoParams{GalleryID: g.ID, Filename: name, Mime: "image/jpeg", Bytes: 1, Width: 1, Height: 1})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	for _, i := range []int{2, 0} {
		fid := "f" + ids[i].String()
		if _, err := f.q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: ids[i], DriveFileID: &fid}); err != nil {
			t.Fatal(err)
		}
	}
	_, photos, err := f.svc.Get(ctx, f.owner.ID, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(photos) != 2 || photos[0].ID != ids[0] || photos[1].ID != ids[2] {
		t.Fatalf("photos = %+v", photos)
	}
}

func TestListExcludesOtherOwners(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	mine := newGallery(t, f)
	other := otherUser(t, f)
	if _, err := f.q.CreateGallery(ctx, db.CreateGalleryParams{OwnerID: other.ID, Slug: "abcdefghijkl", Title: "Theirs", DriveFolderID: "x"}); err != nil {
		t.Fatal(err)
	}
	rows, err := f.svc.List(ctx, f.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != mine.ID {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestOpenCopy(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, validInput(), "o")
	if err != nil {
		t.Fatal(err)
	}
	writeAll(t, f, f.owner.ID, p.ID)

	if _, err := f.svc.OpenCopy(ctx, f.owner.ID, p.ID, media.Small); !errors.Is(err, gallery.ErrNotFound) {
		t.Fatalf("uploading photo: err = %v, want ErrNotFound", err)
	}

	f.drive.Files = map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1000, Parents: []string{g.DriveFolderID}}}
	if _, err := f.svc.Complete(ctx, f.owner.ID, p.ID, "file-1"); err != nil {
		t.Fatal(err)
	}
	file, err := f.svc.OpenCopy(ctx, f.owner.ID, p.ID, media.Small)
	if err != nil {
		t.Fatalf("ready photo: %v", err)
	}
	defer file.Close()
	got, err := io.ReadAll(file)
	if err != nil || !bytes.Equal(got, jpegBytes) {
		t.Errorf("content = %v, %v", got, err)
	}

	if _, err := f.svc.OpenCopy(ctx, otherUser(t, f).ID, p.ID, media.Small); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("foreign: err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.OpenCopy(ctx, f.owner.ID, uuid.New(), media.Small); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("missing: err = %v, want ErrNotFound", err)
	}
	if err := os.Remove(f.svc.Media.Path(g.ID, p.ID, media.Medium)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.OpenCopy(ctx, f.owner.ID, p.ID, media.Medium); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("missing file: err = %v, want ErrNotFound", err)
	}
}

func TestCompleteRejectsFileOfAnotherPhoto(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	a, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, validInput(), "o")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := f.svc.RegisterPhoto(ctx, f.owner.ID, g.ID, validInput(), "o")
	if err != nil {
		t.Fatal(err)
	}
	writeAll(t, f, f.owner.ID, a.ID)
	writeAll(t, f, f.owner.ID, b.ID)
	f.drive.Files = map[string]google.FileInfo{"file-1": {ID: "file-1", Size: 1000, Parents: []string{g.DriveFolderID}}}
	if _, err := f.svc.Complete(ctx, f.owner.ID, a.ID, "file-1"); err != nil {
		t.Fatal(err)
	}

	// The unique violation aborts a transaction, so run B in a savepoint.
	sp, err := f.tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	svc := &gallery.Service{Q: db.New(sp), Tokens: f.svc.Tokens, Drive: f.svc.Drive, Media: f.svc.Media}
	_, err = svc.Complete(ctx, f.owner.ID, b.ID, "file-1")
	if !errors.Is(err, gallery.ErrUploadIncomplete) {
		t.Fatalf("err = %v, want ErrUploadIncomplete", err)
	}
	if err := sp.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := f.q.GetOwnedPhoto(ctx, db.GetOwnedPhotoParams{ID: b.ID, OwnerID: f.owner.ID})
	if err != nil || row.Status != "uploading" || row.DriveFileID != nil {
		t.Errorf("b = %+v, %v", row, err)
	}
}
