package gallery_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/media"
)

var pubNow = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func TestValidSlug(t *testing.T) {
	for s, want := range map[string]bool{
		"abcDEF123456":  true,
		"":              false,
		"abcDEF12345":   false,
		"abcDEF1234567": false,
		"abcDEF12345-":  false,
		"abcDEF12345é":  false,
	} {
		if got := gallery.ValidSlug(s); got != want {
			t.Errorf("ValidSlug(%q) = %v, want %v", s, got, want)
		}
	}
}

// addPhoto creates a photo in g, ready or still uploading.
func addPhoto(t *testing.T, f *fixture, g db.Gallery, name string, ready bool) db.Photo {
	t.Helper()
	ctx := context.Background()
	p, err := f.q.CreatePhoto(ctx, db.CreatePhotoParams{GalleryID: g.ID, Filename: name, Mime: "image/jpeg", Bytes: 1, Width: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	if ready {
		fid := "f-" + p.ID.String()
		if p, err = f.q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: p.ID, DriveFileID: &fid}); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func setGallery(t *testing.T, f *fixture, g db.Gallery, set string, arg any) {
	t.Helper()
	if _, err := f.tx.Exec(context.Background(), "UPDATE galleries SET "+set+" WHERE id=$2", arg, g.ID); err != nil {
		t.Fatal(err)
	}
}

func TestPublicGalleryOpen(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	if _, err := f.tx.Exec(ctx, "UPDATE users SET name='Ana Cruz' WHERE id=$1", f.owner.ID); err != nil {
		t.Fatal(err)
	}
	g := newGallery(t, f)
	a := addPhoto(t, f, g, "a", true)
	addPhoto(t, f, g, "pending", false)
	b := addPhoto(t, f, g, "b", true)

	v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Photos) != 2 || v.Photos[0].ID != a.ID || v.Photos[1].ID != b.ID {
		t.Fatalf("photos = %+v", v.Photos)
	}
	if v.OwnerName != "Ana Cruz" || v.Gallery.ID != g.ID {
		t.Errorf("owner = %q, gallery = %v", v.OwnerName, v.Gallery.ID)
	}
	if v.CoverID == nil || *v.CoverID != a.ID {
		t.Errorf("cover = %v, want %v", v.CoverID, a.ID)
	}
}

func TestPublicGalleryCover(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	a := addPhoto(t, f, g, "a", true)
	b := addPhoto(t, f, g, "b", true)
	pending := addPhoto(t, f, g, "pending", false)

	setGallery(t, f, g, "cover_photo_id=$1", b.ID)
	v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow)
	if err != nil {
		t.Fatal(err)
	}
	if v.CoverID == nil || *v.CoverID != b.ID {
		t.Errorf("chosen cover = %v, want %v", v.CoverID, b.ID)
	}

	setGallery(t, f, g, "cover_photo_id=$1", pending.ID)
	v, err = f.svc.PublicGallery(ctx, g.Slug, pubNow)
	if err != nil {
		t.Fatal(err)
	}
	if v.CoverID == nil || *v.CoverID != a.ID {
		t.Errorf("unready cover = %v, want %v", v.CoverID, a.ID)
	}
}

func TestPublicGalleryEmpty(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	v, err := f.svc.PublicGallery(context.Background(), g.Slug, pubNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Photos) != 0 || v.CoverID != nil {
		t.Errorf("photos = %d, cover = %v", len(v.Photos), v.CoverID)
	}
}

func TestPublicGalleryNotFound(t *testing.T) {
	f := newFixture(t, "root-1", false)
	for _, slug := range []string{"abcDEF123456", "../etc"} {
		if _, err := f.svc.PublicGallery(context.Background(), slug, pubNow); !errors.Is(err, gallery.ErrNotFound) {
			t.Errorf("%q: err = %v, want ErrNotFound", slug, err)
		}
	}
}

func TestPublicGalleryExpired(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	addPhoto(t, f, g, "a", true)

	setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
	v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow)
	if !errors.Is(err, gallery.ErrExpired) {
		t.Fatalf("err = %v, want ErrExpired", err)
	}
	if v.Gallery.Title != "G" || len(v.Photos) != 0 {
		t.Errorf("title = %q, photos = %d", v.Gallery.Title, len(v.Photos))
	}

	setGallery(t, f, g, "expires_at=$1", pubNow)
	if _, err := f.svc.PublicGallery(ctx, g.Slug, pubNow); !errors.Is(err, gallery.ErrExpired) {
		t.Errorf("expires exactly now: err = %v, want ErrExpired", err)
	}

	setGallery(t, f, g, "expires_at=$1", pubNow.Add(time.Minute))
	if v, err = f.svc.PublicGallery(ctx, g.Slug, pubNow); err != nil || len(v.Photos) != 1 {
		t.Errorf("future expiry: photos = %d, err = %v", len(v.Photos), err)
	}

	setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
	setGallery(t, f, g, "password_hash=$1", "x")
	if _, err := f.svc.PublicGallery(ctx, g.Slug, pubNow); !errors.Is(err, gallery.ErrExpired) {
		t.Errorf("expired and locked: err = %v, want ErrExpired", err)
	}
}

func TestPublicGalleryLocked(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	addPhoto(t, f, g, "a", true)
	setGallery(t, f, g, "password_hash=$1", "x")
	v, err := f.svc.PublicGallery(context.Background(), g.Slug, pubNow)
	if !errors.Is(err, gallery.ErrLocked) {
		t.Fatalf("err = %v, want ErrLocked", err)
	}
	if v.Gallery.Title != "G" || len(v.Photos) != 0 {
		t.Errorf("title = %q, photos = %d", v.Gallery.Title, len(v.Photos))
	}
}

func TestOpenVisitorCopy(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	ready := addPhoto(t, f, g, "ready", true)
	pending := addPhoto(t, f, g, "pending", false)
	gone := addPhoto(t, f, g, "gone", true)
	for _, p := range []db.Photo{ready, pending} {
		writeAll(t, f, f.owner.ID, p.ID)
	}

	file, err := f.svc.OpenVisitorCopy(ctx, ready.ID, media.Small, pubNow)
	if err != nil {
		t.Fatalf("ready photo: %v", err)
	}
	file.Close()

	for name, id := range map[string]uuid.UUID{"uploading": pending.ID, "unknown": uuid.New(), "file deleted": gone.ID} {
		if _, err := f.svc.OpenVisitorCopy(ctx, id, media.Small, pubNow); !errors.Is(err, gallery.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}

	setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
	if _, err := f.svc.OpenVisitorCopy(ctx, ready.ID, media.Small, pubNow); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("expired: err = %v, want ErrNotFound", err)
	}
	setGallery(t, f, g, "expires_at=$1", nil)
	setGallery(t, f, g, "password_hash=$1", "x")
	if _, err := f.svc.OpenVisitorCopy(ctx, ready.ID, media.Small, pubNow); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("locked: err = %v, want ErrNotFound", err)
	}
}
