package gallery_test

import (
	"context"
	"errors"
	"os"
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
		"abcDEF1234é":   false,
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

	v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil)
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
	v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.CoverID == nil || *v.CoverID != b.ID {
		t.Errorf("chosen cover = %v, want %v", v.CoverID, b.ID)
	}

	setGallery(t, f, g, "cover_photo_id=$1", pending.ID)
	v, err = f.svc.PublicGallery(ctx, g.Slug, pubNow, nil)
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
	v, err := f.svc.PublicGallery(context.Background(), g.Slug, pubNow, nil)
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
		if _, err := f.svc.PublicGallery(context.Background(), slug, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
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
	v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil)
	if !errors.Is(err, gallery.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if v.Gallery.ID != uuid.Nil || v.Gallery.Title != "" || len(v.Photos) != 0 {
		t.Errorf("view leaks an expired gallery: %+v", v)
	}

	setGallery(t, f, g, "expires_at=$1", pubNow)
	if _, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("expires exactly now: err = %v, want ErrNotFound", err)
	}

	setGallery(t, f, g, "expires_at=$1", pubNow.Add(time.Minute))
	if v, err = f.svc.PublicGallery(ctx, g.Slug, pubNow, nil); err != nil || len(v.Photos) != 1 {
		t.Errorf("future expiry: photos = %d, err = %v", len(v.Photos), err)
	}

	setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
	setGallery(t, f, g, "password_hash=$1", "x")
	if _, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("expired and locked: err = %v, want ErrNotFound", err)
	}
}

func TestPublicGalleryLocked(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	addPhoto(t, f, g, "a", true)
	setGallery(t, f, g, "password_hash=$1", "x")
	v, err := f.svc.PublicGallery(context.Background(), g.Slug, pubNow, nil)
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
	never := addPhoto(t, f, g, "never", true)
	for _, p := range []db.Photo{ready, pending, gone} {
		writeAll(t, f, f.owner.ID, p.ID)
	}
	// A copy that existed and was removed from disk since.
	if err := os.Remove(f.svc.Media.Path(g.ID, gone.ID, media.Small)); err != nil {
		t.Fatal(err)
	}

	file, err := f.svc.OpenVisitorCopy(ctx, ready.ID, media.Small, pubNow, nil)
	if err != nil {
		t.Fatalf("ready photo: %v", err)
	}
	file.Close()

	for name, id := range map[string]uuid.UUID{"uploading": pending.ID, "unknown": uuid.New(), "file deleted": gone.ID, "never written": never.ID} {
		if _, err := f.svc.OpenVisitorCopy(ctx, id, media.Small, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}

	setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
	if _, err := f.svc.OpenVisitorCopy(ctx, ready.ID, media.Small, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("expired: err = %v, want ErrNotFound", err)
	}
	setGallery(t, f, g, "expires_at=$1", nil)
	setGallery(t, f, g, "password_hash=$1", "x")
	if _, err := f.svc.OpenVisitorCopy(ctx, ready.ID, media.Small, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("locked: err = %v, want ErrNotFound", err)
	}
}

// gate returns a gate with a fixed answer that records the galleries it saw.
func gate(answer bool, seen *[]uuid.UUID) gallery.Gate {
	return func(g db.Gallery) bool {
		*seen = append(*seen, g.ID)
		return answer
	}
}

func TestPublicGalleryGate(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	a := addPhoto(t, f, g, "a", true)

	// An open gallery ignores the gate.
	var seen []uuid.UUID
	if v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, gate(false, &seen)); err != nil || len(v.Photos) != 1 {
		t.Fatalf("open, gate false: photos = %d, err = %v", len(v.Photos), err)
	}

	setGallery(t, f, g, "password_hash=$1", "x")
	if _, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, gate(false, &seen)); !errors.Is(err, gallery.ErrLocked) {
		t.Errorf("password, gate false: err = %v, want ErrLocked", err)
	}
	seen = nil
	v, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, gate(true, &seen))
	if err != nil || len(v.Photos) != 1 || v.Photos[0].ID != a.ID {
		t.Fatalf("password, gate true: photos = %+v, err = %v", v.Photos, err)
	}
	if len(seen) != 1 || seen[0] != g.ID {
		t.Errorf("gate saw %v, want [%v]", seen, g.ID)
	}

	// Expired still wins over the gate.
	setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
	if _, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, gate(true, &seen)); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("expired, gate true: err = %v, want ErrNotFound", err)
	}
}

func TestOpenVisitorCopyGate(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	ready := addPhoto(t, f, g, "ready", true)
	pending := addPhoto(t, f, g, "pending", false)
	writeAll(t, f, f.owner.ID, ready.ID)
	writeAll(t, f, f.owner.ID, pending.ID)

	var seen []uuid.UUID
	open := func(id uuid.UUID, answer bool) error {
		file, err := f.svc.OpenVisitorCopy(ctx, id, media.Small, pubNow, gate(answer, &seen))
		if err == nil {
			file.Close()
		}
		return err
	}

	if err := open(ready.ID, false); err != nil {
		t.Errorf("open gallery, gate false: %v", err)
	}

	setGallery(t, f, g, "password_hash=$1", "x")
	if err := open(ready.ID, false); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("password, gate false: err = %v, want ErrNotFound", err)
	}
	seen = nil
	if err := open(ready.ID, true); err != nil {
		t.Errorf("password, gate true: %v", err)
	}
	if len(seen) != 1 || seen[0] != g.ID {
		t.Errorf("gate saw %v, want [%v]", seen, g.ID)
	}
	if err := open(pending.ID, true); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("uploading, gate true: err = %v, want ErrNotFound", err)
	}

	setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
	if err := open(ready.ID, true); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("expired, gate true: err = %v, want ErrNotFound", err)
	}
}

func TestCheckGalleryPassword(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)

	if _, err := f.svc.CheckGalleryPassword(ctx, g.Slug, "anything", pubNow); !errors.Is(err, gallery.ErrInvalid) {
		t.Errorf("no password set: err = %v, want ErrInvalid", err)
	}

	pw := "correct horse"
	if _, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Password: gallery.Optional[string]{Set: true, Value: &pw}}); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.CheckGalleryPassword(ctx, g.Slug, pw, pubNow)
	if err != nil || got.ID != g.ID || got.PasswordHash == nil {
		t.Fatalf("right password: gallery = %v, err = %v", got.ID, err)
	}
	for _, wrong := range []string{"", "correct horse ", "Correct horse"} {
		if _, err := f.svc.CheckGalleryPassword(ctx, g.Slug, wrong, pubNow); !errors.Is(err, gallery.ErrInvalid) {
			t.Errorf("%q: err = %v, want ErrInvalid", wrong, err)
		}
	}
	for _, slug := range []string{"abcDEF123456", "../etc"} {
		if _, err := f.svc.CheckGalleryPassword(ctx, slug, pw, pubNow); !errors.Is(err, gallery.ErrNotFound) {
			t.Errorf("slug %q: err = %v, want ErrNotFound", slug, err)
		}
	}

	setGallery(t, f, g, "expires_at=$1", pubNow)
	if _, err := f.svc.CheckGalleryPassword(ctx, g.Slug, pw, pubNow); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("expired: err = %v, want ErrNotFound", err)
	}
}

// passwordGallery makes a gallery with password pw.
func passwordGallery(t *testing.T, f *fixture, pw string) db.Gallery {
	t.Helper()
	g := newGallery(t, f)
	if _, err := f.svc.UpdateSettings(context.Background(), f.owner.ID, g.ID, gallery.SettingsPatch{Password: gallery.Optional[string]{Set: true, Value: &pw}}); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestPasswordSlots(t *testing.T) {
	f := newFixture(t, "root-1", false)
	pw := "correct horse"
	g := passwordGallery(t, f, pw)
	checks := gallery.CountPasswordChecks(t)
	slots := make(chan struct{}, 1)
	f.svc.PasswordSlots = slots
	f.svc.PasswordWait = 5 * time.Second

	// With the only slot held, a check waits for it.
	slots <- struct{}{}
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.CheckGalleryPassword(context.Background(), g.Slug, pw, pubNow)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("check finished while the slot was held: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	<-slots
	if err := <-done; err != nil {
		t.Fatalf("after the slot freed: %v", err)
	}
	if n := checks(); n != 1 {
		t.Fatalf("checks = %d, want 1", n)
	}
	if len(slots) != 0 {
		t.Fatal("check kept its slot")
	}

	// A cancelled request gives up without hashing, slot free or not.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.svc.CheckGalleryPassword(ctx, g.Slug, pw, pubNow); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled, slot free: err = %v, want context.Canceled", err)
	}
	slots <- struct{}{}
	if _, err := f.svc.CheckGalleryPassword(ctx, g.Slug, pw, pubNow); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled, slot held: err = %v, want context.Canceled", err)
	}

	// Every slot held past the wait: busy, without hashing.
	f.svc.PasswordWait = 50 * time.Millisecond
	start := time.Now()
	if _, err := f.svc.CheckGalleryPassword(context.Background(), g.Slug, pw, pubNow); !errors.Is(err, gallery.ErrBusy) {
		t.Errorf("all slots held: err = %v, want ErrBusy", err)
	}
	if waited := time.Since(start); waited < 50*time.Millisecond {
		t.Errorf("gave up after %v, want at least the 50ms wait", waited)
	}
	if n := checks(); n != 1 {
		t.Errorf("checks = %d, want 1 (no hashing when refused)", n)
	}
	<-slots

	// No slots configured: unlimited.
	f.svc.PasswordSlots = nil
	if _, err := f.svc.CheckGalleryPassword(context.Background(), g.Slug, pw, pubNow); err != nil {
		t.Errorf("unlimited: %v", err)
	}
}
