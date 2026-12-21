package gallery_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/download"
	"palla/internal/gallery"
	"palla/internal/gallery/gallerytest"
	"palla/internal/google"
)

// stock gives a photo's Drive file some bytes.
func stock(f *fixture, p db.Photo, data string) {
	f.drive.Mu.Lock()
	defer f.drive.Mu.Unlock()
	if f.drive.Contents == nil {
		f.drive.Contents = map[string][]byte{}
	}
	f.drive.Contents[*p.DriveFileID] = []byte(data)
}

func downloads(f *fixture) int {
	f.drive.Mu.Lock()
	defer f.drive.Mu.Unlock()
	return len(f.drive.Downloads)
}

func readOriginal(t *testing.T, o gallery.Original) string {
	t.Helper()
	defer o.Body.Close()
	b, err := io.ReadAll(o.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestOpenOriginal(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	p := addPhoto(t, f, g, "Café.jpg", true)
	stock(f, p, "original bytes")

	o, err := f.svc.OpenOriginal(context.Background(), p.ID, uuid.Nil, pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if o.Filename != "Café.jpg" || o.Mime != "image/jpeg" || o.Size != 14 || o.Gallery.ID != g.ID {
		t.Errorf("original = %+v", o)
	}
	if got := readOriginal(t, o); got != "original bytes" {
		t.Errorf("body = %q", got)
	}
}

func TestOpenOriginalRules(t *testing.T) {
	type setup struct {
		downloadsOff, expired, password bool
	}
	cases := []struct {
		name   string
		setup  setup
		viewer string // "owner", "visitor" or "other" (another photographer)
		gate   bool
		photo  string // "ready", "uploading", "missing", "unknown"
		want   error
	}{
		{name: "visitor, open gallery", viewer: "visitor", photo: "ready"},
		{name: "visitor, downloads off", setup: setup{downloadsOff: true}, viewer: "visitor", photo: "ready", want: gallery.ErrDownloadsOff},
		{name: "visitor, expired is not found", setup: setup{expired: true}, viewer: "visitor", photo: "ready", want: gallery.ErrNotFound},
		{name: "expired is not found even when locked", setup: setup{expired: true, password: true}, viewer: "visitor", photo: "ready", want: gallery.ErrNotFound},
		{name: "visitor, locked", setup: setup{password: true}, viewer: "visitor", photo: "ready", want: gallery.ErrLocked},
		{name: "locked wins over downloads off", setup: setup{password: true, downloadsOff: true}, viewer: "visitor", photo: "ready", want: gallery.ErrLocked},
		{name: "visitor past the password", setup: setup{password: true}, viewer: "visitor", gate: true, photo: "ready"},
		{name: "owner, downloads off and expired", setup: setup{downloadsOff: true, expired: true, password: true}, viewer: "owner", photo: "ready"},
		{name: "another photographer, downloads off", setup: setup{downloadsOff: true}, viewer: "other", photo: "ready", want: gallery.ErrDownloadsOff},
		{name: "uploading", viewer: "owner", photo: "uploading", want: gallery.ErrNotFound},
		{name: "missing", viewer: "owner", photo: "missing", want: gallery.ErrNotFound},
		{name: "unknown", viewer: "owner", photo: "unknown", want: gallery.ErrNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "root-1", false)
			ctx := context.Background()
			g := newGallery(t, f)
			var id uuid.UUID
			switch tc.photo {
			case "unknown":
				id = uuid.New()
			case "uploading":
				id = addPhoto(t, f, g, "a.jpg", false).ID
			default:
				p := addPhoto(t, f, g, "a.jpg", true)
				stock(f, p, "x")
				id = p.ID
				if tc.photo == "missing" {
					if err := f.q.MarkPhotoMissing(ctx, p.ID); err != nil {
						t.Fatal(err)
					}
				}
			}
			if tc.setup.downloadsOff {
				setGallery(t, f, g, "downloads=$1", false)
			}
			if tc.setup.expired {
				setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
			}
			if tc.setup.password {
				setGallery(t, f, g, "password_hash=$1", "x")
			}
			viewer := uuid.Nil
			switch tc.viewer {
			case "owner":
				viewer = f.owner.ID
			case "other":
				viewer = otherUser(t, f).ID
			}
			tokens := &countingTokens{Tokens: f.svc.Tokens}
			f.svc.Tokens = tokens
			var seen []uuid.UUID
			o, err := f.svc.OpenOriginal(ctx, id, viewer, pubNow, gate(tc.gate, &seen))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			wantDownloads := 0
			if tc.want == nil {
				readOriginal(t, o)
				wantDownloads = 1
			}
			if n := downloads(f); n != wantDownloads || tokens.n != wantDownloads {
				t.Errorf("Drive downloads = %d, token requests = %d, want %d", n, tokens.n, wantDownloads)
			}
			if tc.setup.password && tc.viewer == "visitor" && !tc.setup.expired && (len(seen) != 1 || seen[0] != g.ID) {
				t.Errorf("gate saw %v, want [%v]", seen, g.ID)
			}
			if (tc.want == nil || errors.Is(tc.want, gallery.ErrLocked)) && (o.Gallery.Slug != g.Slug || o.Gallery.Title != "G") {
				t.Errorf("gallery = %+v, want slug and title for the page", o.Gallery)
			}
		})
	}
}

func TestOpenOriginalOtherGalleryPhoto(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	other := otherUser(t, f)
	g, err := f.q.CreateGallery(ctx, db.CreateGalleryParams{OwnerID: other.ID, Slug: "otherGallery", Title: "Theirs", DriveFolderID: "folder-x"})
	if err != nil {
		t.Fatal(err)
	}
	setGallery(t, f, g, "downloads=$1", false)
	p := addPhoto(t, f, g, "theirs.jpg", true)
	stock(f, p, "x")

	// Being an owner of some gallery is no pass into another's.
	if _, err := f.svc.OpenOriginal(ctx, p.ID, f.owner.ID, pubNow, nil); !errors.Is(err, gallery.ErrDownloadsOff) {
		t.Errorf("err = %v, want ErrDownloadsOff", err)
	}
	if n := downloads(f); n != 0 {
		t.Errorf("Drive downloads = %d", n)
	}
}

func TestOpenOriginalMarksMissing(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	keep := addPhoto(t, f, g, "keep.jpg", true)
	gone := addPhoto(t, f, g, "gone.jpg", true) // no Drive contents: Drive says not found

	if _, err := f.svc.OpenOriginal(ctx, gone.ID, uuid.Nil, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	var status string
	if err := f.tx.QueryRow(ctx, "SELECT status FROM photos WHERE id=$1", gone.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "missing" {
		t.Errorf("status = %q, want missing", status)
	}
	v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Photos) != 1 || v.Photos[0].ID != keep.ID {
		t.Errorf("public photos = %+v, want only keep.jpg", v.Photos)
	}
}

func TestOpenOriginalRevoked(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p := addPhoto(t, f, g, "a.jpg", true)
	stock(f, p, "x")

	f.svc.Tokens = &revokedTokens{}
	o, err := f.svc.OpenOriginal(ctx, p.ID, uuid.Nil, pubNow, nil)
	if !errors.Is(err, google.ErrReconnect) {
		t.Fatalf("revoked credential: err = %v, want ErrReconnect", err)
	}
	if o.Gallery.Title != "G" {
		t.Errorf("gallery = %+v, want the title for the page", o.Gallery)
	}

	f.svc.Tokens = &gallerytest.FakeTokens{Token: "tok"}
	f.drive.Mu.Lock()
	f.drive.DownloadErr = map[string]error{*p.DriveFileID: fmt.Errorf("download: %w", google.ErrUnauthorized)}
	f.drive.Mu.Unlock()
	if _, err := f.svc.OpenOriginal(ctx, p.ID, uuid.Nil, pubNow, nil); !errors.Is(err, google.ErrReconnect) {
		t.Errorf("rejected token: err = %v, want ErrReconnect", err)
	}
}

// countingTokens counts token requests.
type countingTokens struct {
	gallery.Tokens
	n int
}

func (c *countingTokens) Access(ctx context.Context, userID uuid.UUID) (string, error) {
	c.n++
	return c.Tokens.Access(ctx, userID)
}

type revokedTokens struct{}

func (revokedTokens) Access(context.Context, uuid.UUID) (string, error) {
	return "", fmt.Errorf("refresh: %w", google.ErrReconnect)
}

func TestZipGallery(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	taken := time.Date(2026, 5, 4, 3, 2, 1, 0, time.UTC)
	a := addPhoto(t, f, g, "a.jpg", true)
	addPhoto(t, f, g, "pending.jpg", false)
	b := addPhoto(t, f, g, "b.jpg", true)
	c := addPhoto(t, f, g, "c.jpg", true)
	if _, err := f.tx.Exec(ctx, "UPDATE photos SET taken_at=$1 WHERE id=$2", taken, b.ID); err != nil {
		t.Fatal(err)
	}
	stock(f, a, "A")
	stock(f, c, "C") // b has no Drive contents

	got, files, open, err := f.svc.ZipGallery(ctx, g.Slug, uuid.Nil, pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != g.ID || got.Title != "G" {
		t.Errorf("gallery = %+v", got)
	}
	if len(files) != 3 || files[0].Name != "a.jpg" || files[1].Name != "b.jpg" || files[2].Name != "c.jpg" {
		t.Fatalf("files = %+v", files)
	}
	if !files[0].Modified.Equal(a.CreatedAt) || !files[1].Modified.Equal(taken) {
		t.Errorf("modified = %v, %v; want created %v, taken %v", files[0].Modified, files[1].Modified, a.CreatedAt, taken)
	}
	if n := downloads(f); n != 0 {
		t.Errorf("Drive downloads before open = %d", n)
	}

	rc, err := open(ctx, files[0])
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(rc); string(b) != "A" {
		t.Errorf("a.jpg = %q", b)
	}
	rc.Close()

	if _, err := open(ctx, files[1]); !errors.Is(err, download.ErrSkip) {
		t.Fatalf("missing original: err = %v, want ErrSkip", err)
	}
	var status string
	if err := f.tx.QueryRow(ctx, "SELECT status FROM photos WHERE id=$1", b.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "missing" {
		t.Errorf("b.jpg status = %q, want missing", status)
	}

	f.drive.Mu.Lock()
	f.drive.DownloadErr = map[string]error{*c.DriveFileID: fmt.Errorf("download: %w", google.ErrUnauthorized)}
	f.drive.Mu.Unlock()
	if _, err := open(ctx, files[2]); !errors.Is(err, google.ErrReconnect) || errors.Is(err, download.ErrSkip) {
		t.Errorf("rejected token: err = %v, want ErrReconnect", err)
	}
}

func TestZipGalleryRules(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	stock(f, addPhoto(t, f, g, "a.jpg", true), "A")

	for _, slug := range []string{"", "nope", "ZZZZZZZZZZZZ"} {
		if _, _, _, err := f.svc.ZipGallery(ctx, slug, f.owner.ID, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
			t.Errorf("slug %q: err = %v, want ErrNotFound", slug, err)
		}
	}

	setGallery(t, f, g, "downloads=$1", false)
	if got, _, _, err := f.svc.ZipGallery(ctx, g.Slug, uuid.Nil, pubNow, nil); !errors.Is(err, gallery.ErrDownloadsOff) || got.Title != "G" {
		t.Errorf("downloads off: gallery %q, err = %v", got.Title, err)
	}
	setGallery(t, f, g, "password_hash=$1", "x")
	if got, _, _, err := f.svc.ZipGallery(ctx, g.Slug, uuid.Nil, pubNow, nil); !errors.Is(err, gallery.ErrLocked) || got.Slug != g.Slug {
		t.Errorf("locked: gallery %q, err = %v", got.Slug, err)
	}
	setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
	if _, _, _, err := f.svc.ZipGallery(ctx, g.Slug, uuid.Nil, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("expired: err = %v, want ErrNotFound", err)
	}
	if n := downloads(f); n != 0 {
		t.Errorf("Drive downloads on refusals = %d", n)
	}

	// The owner gets everything regardless.
	_, files, _, err := f.svc.ZipGallery(ctx, g.Slug, f.owner.ID, pubNow, nil)
	if err != nil || len(files) != 1 {
		t.Errorf("owner: files = %d, err = %v", len(files), err)
	}
}

func TestZipGalleryUsesTakenAtWallClock(t *testing.T) {
	// A fixed non-UTC local zone: a dropped .UTC() would shift the name.
	oldLocal := time.Local
	time.Local = time.FixedZone("X", -5*3600)
	defer func() { time.Local = oldLocal }()
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	withTaken := addPhoto(t, f, g, "a.jpg", true)
	without := addPhoto(t, f, g, "b.jpg", true)
	// Stored as the camera's wall clock in UTC; the session zone must not matter.
	if _, err := f.tx.Exec(ctx, "UPDATE photos SET taken_at=$1 WHERE id=$2", time.Date(2026, 12, 18, 14, 3, 0, 0, time.UTC), withTaken.ID); err != nil {
		t.Fatal(err)
	}
	_, files, _, err := f.svc.ZipGallery(ctx, g.Slug, uuid.Nil, pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := files[0].Modified
	if a.Hour() != 14 || a.Minute() != 3 || a.Day() != 18 {
		t.Errorf("taken wall clock = %v, want 14:03 on the 18th", a)
	}
	c := without.CreatedAt.In(time.Local)
	b := files[1].Modified
	if b.Location() != time.Local || b.Hour() != c.Hour() || b.Minute() != c.Minute() || b.Day() != c.Day() {
		t.Errorf("created wall clock = %v, want %v in time.Local", b, c)
	}
}
