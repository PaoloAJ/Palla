package media_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/db/testdb"
	"palla/internal/gallery"
	"palla/internal/gallery/gallerytest"
	"palla/internal/google"
	"palla/internal/media"
)

// exifAPP1 is a big-endian APP1 Exif segment with Orientation and
// DateTimeOriginal.
func exifAPP1(orientation uint16, date string) []byte {
	var t bytes.Buffer
	w := func(v any) { _ = binary.Write(&t, binary.BigEndian, v) }
	t.WriteString("MM")
	w(uint16(42))
	w(uint32(8))
	w(uint16(2))
	w([]uint16{0x0112, 3})
	w(uint32(1))
	w([]uint16{orientation, 0})
	w([]uint16{0x8769, 4})
	w(uint32(1))
	w(uint32(38))
	w(uint32(0))
	w(uint16(1))
	w([]uint16{0x9003, 2})
	w(uint32(len(date) + 1))
	w(uint32(56))
	w(uint32(0))
	t.WriteString(date + "\x00")
	payload := append([]byte("Exif\x00\x00"), t.Bytes()...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(seg, payload...)
}

// portraitJPEG is a landscape-stored w x h JPEG with orientation 6, as a phone
// writes a portrait shot. The stored top-left quarter is red, the rest gray.
func portraitJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{128, 128, 128, 255}
			if x < w/4 && y < h/4 {
				c = color.RGBA{255, 0, 0, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	out := append([]byte{}, b[:2]...)
	out = append(out, exifAPP1(6, "2026:12:18 14:03:22")...)
	return append(out, b[2:]...)
}

func clearPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.SetNRGBA(w-1, h-1, color.NRGBA{0, 0, 255, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// perOwnerTokens refuses the owners in revoked with google.ErrReconnect.
type perOwnerTokens struct{ revoked map[uuid.UUID]bool }

func (p perOwnerTokens) Access(_ context.Context, id uuid.UUID) (string, error) {
	if p.revoked[id] {
		return "", google.ErrReconnect
	}
	return "tok", nil
}

type fixture struct {
	q     *db.Queries
	tx    pgx.Tx
	drive *gallerytest.FakeDrive
	store *media.Store
	svc   *gallery.Service
	log   *bytes.Buffer
	n     int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	q, tx := testdb.New(t)
	drive := &gallerytest.FakeDrive{Contents: map[string][]byte{}, DownloadErr: map[string]error{}}
	store := &media.Store{Dir: t.TempDir()}
	svc := &gallery.Service{Q: q, Tokens: &gallerytest.FakeTokens{Token: "tok"}, Drive: drive, Media: store}
	return &fixture{q: q, tx: tx, drive: drive, store: store, svc: svc, log: &bytes.Buffer{}}
}

func (f *fixture) rebuilder() *media.Rebuilder {
	return &media.Rebuilder{Q: f.q, Store: f.store, Open: f.svc.OpenForRebuild, Log: f.log}
}

func (f *fixture) owner(t *testing.T) db.User {
	t.Helper()
	ctx := context.Background()
	f.n++
	u, err := f.q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "g-" + uuid.NewString(), Email: "o@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: u.ID, RefreshToken: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	return u
}

func (f *fixture) gallery(t *testing.T, owner db.User) db.Gallery {
	t.Helper()
	slug := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	g, err := f.q.CreateGallery(context.Background(), db.CreateGalleryParams{OwnerID: owner.ID, Slug: slug, Title: "G", DriveFolderID: "folder"})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// photo adds a ready photo whose original in Drive is data (nil: not in Drive).
// Its stored width, height and taken_at are deliberately wrong.
func (f *fixture) photo(t *testing.T, g db.Gallery, mime string, data []byte) db.Photo {
	t.Helper()
	ctx := context.Background()
	shifted := time.Date(2026, 12, 18, 22, 3, 22, 0, time.UTC) // as a pre-M4 browser in UTC-8 stored it
	p, err := f.q.CreatePhoto(ctx, db.CreatePhotoParams{GalleryID: g.ID, Filename: "p", Mime: mime, Bytes: int64(len(data)), Width: 1, Height: 1, TakenAt: &shifted})
	if err != nil {
		t.Fatal(err)
	}
	fileID := "file-" + p.ID.String()
	if p, err = f.q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: p.ID, DriveFileID: &fileID}); err != nil {
		t.Fatal(err)
	}
	if data != nil {
		f.drive.Contents[fileID] = data
	}
	return p
}

func (f *fixture) row(t *testing.T, id uuid.UUID) db.Photo {
	t.Helper()
	var p db.Photo
	err := f.tx.QueryRow(context.Background(), "SELECT status, width, height, taken_at, copy_bytes FROM photos WHERE id = $1", id).
		Scan(&p.Status, &p.Width, &p.Height, &p.TakenAt, &p.CopyBytes)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func decodeCopy(t *testing.T, s *media.Store, p db.Photo, size media.Size) image.Image {
	t.Helper()
	file, err := s.Open(p.GalleryID, p.ID, size)
	if err != nil {
		t.Fatalf("%s copy: %v", size, err)
	}
	defer file.Close()
	img, err := jpeg.Decode(file)
	if err != nil {
		t.Fatalf("%s copy: %v", size, err)
	}
	return img
}

func TestRebuildWritesAllSizes(t *testing.T) {
	f := newFixture(t)
	g := f.gallery(t, f.owner(t))
	portrait := f.photo(t, g, "image/jpeg", portraitJPEG(t, 3000, 2000))
	clear := f.photo(t, g, "image/png", clearPNG(t, 300, 200))

	rep, err := f.rebuilder().Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep != (media.Report{Rebuilt: 2}) {
		t.Errorf("report = %+v", rep)
	}

	// The portrait comes out upright, the same shape as its row.
	row := f.row(t, portrait.ID)
	if row.Width != 2000 || row.Height != 3000 {
		t.Errorf("portrait row = %dx%d, want 2000x3000", row.Width, row.Height)
	}
	if n, err := f.store.PhotoBytes(portrait.GalleryID, portrait.ID); err != nil || n == 0 || row.CopyBytes.Int64 != n {
		t.Errorf("portrait copy_bytes = %d, want the %d on disk (%v)", row.CopyBytes.Int64, n, err)
	}
	want := time.Date(2026, 12, 18, 14, 3, 22, 0, time.UTC)
	if row.TakenAt == nil || !row.TakenAt.Equal(want) {
		t.Errorf("portrait taken_at = %v, want %v", row.TakenAt, want)
	}
	for size, wantWH := range map[media.Size][2]int{media.Small: {267, 400}, media.Tile: {533, 800}, media.Medium: {1067, 1600}, media.Large: {1707, 2560}} {
		img := decodeCopy(t, f.store, portrait, size)
		b := img.Bounds()
		if b.Dx() != wantWH[0] || b.Dy() != wantWH[1] {
			t.Errorf("portrait %s = %dx%d, want %dx%d", size, b.Dx(), b.Dy(), wantWH[0], wantWH[1])
		}
		// Stored top-left red turns into displayed top-right red.
		r, gg, _, _ := img.At(b.Dx()-3, 3).RGBA()
		if r>>8 < 200 || gg>>8 > 60 {
			t.Errorf("portrait %s: top-right is (%d,%d,..), want red: not upright", size, r>>8, gg>>8)
		}
		r, gg, _, _ = img.At(3, 3).RGBA()
		if r>>8 > 160 || gg>>8 < 100 {
			t.Errorf("portrait %s: top-left is (%d,%d,..), want gray", size, r>>8, gg>>8)
		}
	}

	// The PNG is never upscaled and its transparent pixels are white.
	row = f.row(t, clear.ID)
	if row.Width != 300 || row.Height != 200 {
		t.Errorf("png row = %dx%d, want 300x200", row.Width, row.Height)
	}
	if row.TakenAt == nil || !row.TakenAt.Equal(time.Date(2026, 12, 18, 22, 3, 22, 0, time.UTC)) {
		t.Errorf("png taken_at = %v, want the stored value kept (no EXIF to replace it)", row.TakenAt)
	}
	for _, size := range media.Sizes {
		img := decodeCopy(t, f.store, clear, size)
		if b := img.Bounds(); b.Dx() != 300 || b.Dy() != 200 {
			t.Errorf("png %s = %v, want 300x200", size, b)
		}
		r, gg, bb, _ := img.At(10, 10).RGBA()
		if r>>8 < 250 || gg>>8 < 250 || bb>>8 < 250 {
			t.Errorf("png %s: transparent pixel is (%d,%d,%d), want white", size, r>>8, gg>>8, bb>>8)
		}
	}
	if !strings.Contains(f.log.String(), "rebuilt 2/2") {
		t.Errorf("log has no progress: %q", f.log.String())
	}
}

func TestRebuildTrashedOriginalMarksMissing(t *testing.T) {
	f := newFixture(t)
	g := f.gallery(t, f.owner(t))
	trashed := f.photo(t, g, "image/png", clearPNG(t, 4, 4))
	f.drive.DownloadErr["file-"+trashed.ID.String()] = google.ErrNotFound // Download reports a trashed file as not found
	gone := f.photo(t, g, "image/png", nil)
	fine := f.photo(t, g, "image/png", clearPNG(t, 4, 4))

	rep, err := f.rebuilder().Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep != (media.Report{Rebuilt: 1, Missing: 2}) {
		t.Errorf("report = %+v", rep)
	}
	for _, p := range []db.Photo{trashed, gone} {
		if s := f.row(t, p.ID).Status; s != "missing" {
			t.Errorf("photo status = %s, want missing", s)
		}
	}
	if s := f.row(t, fine.ID); s.Status != "ready" || s.Width != 4 {
		t.Errorf("fine photo = %+v", s)
	}
}

func TestRebuildSkipsRevokedOwner(t *testing.T) {
	f := newFixture(t)
	a, b, c := f.owner(t), f.owner(t), f.owner(t)
	ga, gb, gc := f.gallery(t, a), f.gallery(t, b), f.gallery(t, c)
	a1 := f.photo(t, ga, "image/png", clearPNG(t, 4, 4))
	a2 := f.photo(t, ga, "image/png", clearPNG(t, 4, 4))
	b1 := f.photo(t, gb, "image/png", clearPNG(t, 6, 4))
	// c's token works but Drive rejects it: the same as revoked.
	c1 := f.photo(t, gc, "image/png", clearPNG(t, 4, 4))
	c2 := f.photo(t, gc, "image/png", clearPNG(t, 4, 4))
	for _, p := range []db.Photo{c1, c2} {
		f.drive.DownloadErr["file-"+p.ID.String()] = google.ErrUnauthorized
	}
	f.svc.Tokens = perOwnerTokens{revoked: map[uuid.UUID]bool{a.ID: true}}

	rep, err := f.rebuilder().Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep != (media.Report{Rebuilt: 1, Skipped: 4}) {
		t.Errorf("report = %+v", rep)
	}
	if rep.Failed != 0 {
		t.Error("a revoked owner counted as a failure")
	}
	for _, p := range []db.Photo{a1, a2, c1, c2} {
		if s := f.row(t, p.ID); s.Status != "ready" || s.Width != 1 {
			t.Errorf("skipped photo changed: %+v", s)
		}
	}
	if s := f.row(t, b1.ID); s.Width != 6 {
		t.Errorf("b's photo not rebuilt: %+v", s)
	}
	f.drive.Mu.Lock()
	defer f.drive.Mu.Unlock()
	cCalls := 0
	for _, id := range f.drive.Downloads {
		if id == "file-"+a1.ID.String() || id == "file-"+a2.ID.String() {
			t.Errorf("downloaded a revoked owner's file %s", id)
		}
		if id == "file-"+c1.ID.String() || id == "file-"+c2.ID.String() {
			cCalls++
		}
	}
	if cCalls != 1 {
		t.Errorf("Drive asked %d times for c's files, want 1 (then the owner is skipped)", cCalls)
	}
}

func TestRebuildBadOriginalFailsAndContinues(t *testing.T) {
	f := newFixture(t)
	g := f.gallery(t, f.owner(t))
	bad := f.photo(t, g, "image/jpeg", []byte("not a jpeg at all"))
	fine := f.photo(t, g, "image/png", clearPNG(t, 4, 4))
	rep, err := f.rebuilder().Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep != (media.Report{Rebuilt: 1, Failed: 1}) {
		t.Errorf("report = %+v", rep)
	}
	if s := f.row(t, bad.ID); s.Status != "ready" || s.Width != 1 {
		t.Errorf("bad photo changed: %+v", s)
	}
	if s := f.row(t, fine.ID); s.Width != 4 {
		t.Errorf("fine photo not rebuilt: %+v", s)
	}
	if !strings.Contains(f.log.String(), bad.ID.String()) {
		t.Errorf("log does not name the failed photo: %q", f.log.String())
	}
}

func TestRebuildGalleryFlag(t *testing.T) {
	f := newFixture(t)
	o := f.owner(t)
	g1, g2 := f.gallery(t, o), f.gallery(t, o)
	in := f.photo(t, g1, "image/png", clearPNG(t, 4, 4))
	out := f.photo(t, g2, "image/png", clearPNG(t, 4, 4))
	rep, err := f.rebuilder().Run(context.Background(), &g1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rep != (media.Report{Rebuilt: 1}) {
		t.Errorf("report = %+v", rep)
	}
	if s := f.row(t, in.ID); s.Width != 4 {
		t.Errorf("gallery's photo not rebuilt: %+v", s)
	}
	if s := f.row(t, out.ID); s.Width != 1 {
		t.Errorf("other gallery's photo changed: %+v", s)
	}
	if _, err := os.Stat(f.store.Path(g2.ID, out.ID, media.Small)); !os.IsNotExist(err) {
		t.Errorf("other gallery's copy written: %v", err)
	}
}

func TestRebuildLeavesOtherStatusesAlone(t *testing.T) {
	f := newFixture(t)
	g := f.gallery(t, f.owner(t))
	missing := f.photo(t, g, "image/png", clearPNG(t, 4, 4))
	if err := f.q.MarkPhotoMissing(context.Background(), missing.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.q.CreatePhoto(context.Background(), db.CreatePhotoParams{GalleryID: g.ID, Filename: "u", Mime: "image/png", Width: 1, Height: 1}); err != nil {
		t.Fatal(err)
	}
	rep, err := f.rebuilder().Run(context.Background(), nil)
	if err != nil || rep != (media.Report{}) {
		t.Errorf("report = %+v, err = %v", rep, err)
	}
}

func TestRebuildStopsWhenCancelled(t *testing.T) {
	f := newFixture(t)
	g := f.gallery(t, f.owner(t))
	f.photo(t, g, "image/png", clearPNG(t, 4, 4))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.rebuilder().Run(ctx, nil); err == nil {
		t.Error("a cancelled run reported no error")
	}
}
