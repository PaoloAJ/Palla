package gallery_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/db/testdb"
	"palla/internal/gallery"
	"palla/internal/secret"
)

func mkPhoto(t *testing.T, f *fixture, galleryID uuid.UUID, ready bool) db.Photo {
	t.Helper()
	ctx := context.Background()
	p, err := f.q.CreatePhoto(ctx, db.CreatePhotoParams{GalleryID: galleryID, Filename: "p.jpg", Mime: "image/jpeg", Bytes: 1, Width: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	if ready {
		fid := "f" + p.ID.String()
		if p, err = f.q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: p.ID, DriveFileID: &fid}); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func str(s string) gallery.Optional[string] { return gallery.Optional[string]{Set: true, Value: &s} }

// Hashing a new password takes real memory, so it waits its turn like a check.
func TestSettingPasswordTakesASlot(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	slots := make(chan struct{}, 1)
	f.svc.PasswordSlots = slots
	f.svc.PasswordWait = 20 * time.Millisecond

	slots <- struct{}{}
	if _, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Password: str("secret1")}); !errors.Is(err, gallery.ErrBusy) {
		t.Fatalf("every slot taken: err = %v, want ErrBusy", err)
	}
	// Settings that hash nothing don't wait.
	off := false
	if _, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{
		Password: gallery.Optional[string]{Set: true}, Downloads: gallery.Optional[bool]{Set: true, Value: &off},
	}); err != nil {
		t.Fatalf("clearing the password: %v", err)
	}
	<-slots
	got, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Password: str("secret1")})
	if err != nil || got.PasswordHash == nil {
		t.Fatalf("slot free: %v, %v", got.PasswordHash, err)
	}
	if len(slots) != 0 {
		t.Error("the slot was kept")
	}
}

func TestUpdateSettingsPassword(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)

	got, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Password: str("secret1")})
	if err != nil {
		t.Fatal(err)
	}
	if got.PasswordHash == nil || !strings.HasPrefix(*got.PasswordHash, "$argon2id$") || !secret.CheckPassword(*got.PasswordHash, "secret1") {
		t.Fatalf("hash = %v", got.PasswordHash)
	}

	got, err = f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Password: gallery.Optional[string]{Set: true}})
	if err != nil || got.PasswordHash != nil {
		t.Fatalf("clear: %v, %v", got.PasswordHash, err)
	}

	for _, pw := range []string{"abc", strings.Repeat("x", 129)} {
		if _, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Password: str(pw)}); !errors.Is(err, gallery.ErrInvalid) {
			t.Errorf("len %d: err = %v", len(pw), err)
		}
	}
	// Spaces count and are not trimmed.
	if _, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Password: str("  a ")}); err != nil {
		t.Errorf("padded password: %v", err)
	}
}

func TestUpdateSettingsLeavesUnsetFields(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p := mkPhoto(t, f, g.ID, true)
	exp := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	_, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{
		Password:     str("secret1"),
		ExpiresAt:    gallery.Optional[time.Time]{Set: true, Value: &exp},
		CoverPhotoID: gallery.Optional[uuid.UUID]{Set: true, Value: &p.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	off := false
	got, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Downloads: gallery.Optional[bool]{Set: true, Value: &off}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Downloads || got.PasswordHash == nil || got.ExpiresAt == nil || !got.ExpiresAt.Equal(exp) || got.CoverPhotoID == nil || *got.CoverPhotoID != p.ID {
		t.Fatalf("gallery = %+v", got)
	}
	// Downloads cannot be null.
	if _, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Downloads: gallery.Optional[bool]{Set: true}}); !errors.Is(err, gallery.ErrInvalid) {
		t.Errorf("null downloads: err = %v", err)
	}
	// Expiry can be cleared, and may be in the past.
	got, err = f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{ExpiresAt: gallery.Optional[time.Time]{Set: true}})
	if err != nil || got.ExpiresAt != nil {
		t.Fatalf("clear expiry: %v, %v", got.ExpiresAt, err)
	}
	past := time.Now().Add(-time.Hour)
	if _, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{ExpiresAt: gallery.Optional[time.Time]{Set: true, Value: &past}}); err != nil {
		t.Errorf("past expiry: %v", err)
	}
}

func TestUpdateSettingsCoverMustBeReadyInGallery(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	g2 := newGallery(t, f)
	uploading := mkPhoto(t, f, g.ID, false)
	foreign := mkPhoto(t, f, g2.ID, true)
	ready := mkPhoto(t, f, g.ID, true)
	random := uuid.New()

	cover := func(id uuid.UUID) gallery.SettingsPatch {
		return gallery.SettingsPatch{CoverPhotoID: gallery.Optional[uuid.UUID]{Set: true, Value: &id}}
	}
	for name, id := range map[string]uuid.UUID{"uploading": uploading.ID, "foreign": foreign.ID, "random": random} {
		if _, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, cover(id)); !errors.Is(err, gallery.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	got, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, cover(ready.ID))
	if err != nil || got.CoverPhotoID == nil || *got.CoverPhotoID != ready.ID {
		t.Fatalf("set: %+v, %v", got.CoverPhotoID, err)
	}
	got, err = f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{CoverPhotoID: gallery.Optional[uuid.UUID]{Set: true}})
	if err != nil || got.CoverPhotoID != nil {
		t.Fatalf("clear: %+v, %v", got.CoverPhotoID, err)
	}
}

func TestUpdateSettingsForeignGallery(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	other := otherUser(t, f)
	off := false
	_, err := f.svc.UpdateSettings(context.Background(), other.ID, g.ID, gallery.SettingsPatch{Downloads: gallery.Optional[bool]{Set: true, Value: &off}})
	if !errors.Is(err, gallery.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetIncludesMissingPhotos(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p := mkPhoto(t, f, g.ID, true)
	if err := f.q.MarkPhotoMissing(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	_, photos, err := f.svc.Get(ctx, f.owner.ID, g.ID)
	if err != nil || len(photos) != 1 || photos[0].Status != "missing" {
		t.Fatalf("photos = %+v, %v", photos, err)
	}
}

// hookDB runs before just ahead of the gallery settings write, so a test can
// act between UpdateSettings' read and its write.
type hookDB struct {
	db.DBTX
	before func()
}

func (h *hookDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "UPDATE galleries") && h.before != nil {
		h.before()
	}
	return h.DBTX.QueryRow(ctx, sql, args...)
}

func TestConcurrentSettingsKeepBothChanges(t *testing.T) {
	ctx := context.Background()
	pool, err := db.Open(ctx, testdb.URL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	q := db.New(pool)
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "conc-" + uuid.NewString(), Email: "c@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM galleries WHERE owner_id = $1", u.ID)
		_, _ = pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID)
	})
	g, err := q.CreateGallery(ctx, db.CreateGalleryParams{OwnerID: u.ID, Slug: uuid.NewString()[:12], Title: "G", DriveFolderID: "f"})
	if err != nil {
		t.Fatal(err)
	}

	// Both updates have read the gallery before either writes.
	var arrived sync.WaitGroup
	arrived.Add(2)
	release := make(chan struct{})
	go func() { arrived.Wait(); close(release) }()
	hooked := db.New(&hookDB{DBTX: pool, before: func() {
		arrived.Done()
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
	}})
	svc := &gallery.Service{Q: hooked}

	off := false
	errs := make(chan error, 2)
	go func() {
		_, err := svc.UpdateSettings(ctx, u.ID, g.ID, gallery.SettingsPatch{Password: str("secret1")})
		errs <- err
	}()
	go func() {
		_, err := svc.UpdateSettings(ctx, u.ID, g.ID, gallery.SettingsPatch{Downloads: gallery.Optional[bool]{Set: true, Value: &off}})
		errs <- err
	}()
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got, err := q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: u.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got.PasswordHash == nil || got.Downloads {
		t.Fatalf("password set = %v, downloads = %v; want both changes kept", got.PasswordHash != nil, got.Downloads)
	}
}

func TestUpdateSettingsUnsetFieldsUntouched(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	exp := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	f.svc.Q = db.New(&hookDB{DBTX: f.tx, before: func() {
		if _, err := f.tx.Exec(ctx, "UPDATE galleries SET expires_at = $1 WHERE id = $2", exp, g.ID); err != nil {
			t.Error(err)
		}
	}})
	off := false
	got, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Downloads: gallery.Optional[bool]{Set: true, Value: &off}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Downloads || got.ExpiresAt == nil || !got.ExpiresAt.Equal(exp) {
		t.Fatalf("downloads = %v, expires = %v; want false and %v", got.Downloads, got.ExpiresAt, exp)
	}
}

func TestSettingsCoverDeletedMidUpdate(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p := mkPhoto(t, f, g.ID, true)
	if _, err := f.tx.Exec(ctx, "SAVEPOINT before_update"); err != nil {
		t.Fatal(err)
	}
	f.svc.Q = db.New(&hookDB{DBTX: f.tx, before: func() {
		// The cover passed validation; now another request deletes it.
		if _, err := f.tx.Exec(ctx, "DELETE FROM photos WHERE id = $1", p.ID); err != nil {
			t.Error(err)
		}
	}})
	off := false
	_, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{
		Downloads:    gallery.Optional[bool]{Set: true, Value: &off},
		CoverPhotoID: gallery.Optional[uuid.UUID]{Set: true, Value: &p.ID},
	})
	if !errors.Is(err, gallery.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	// The failed statement aborted the transaction; step back to before it.
	if _, err := f.tx.Exec(ctx, "ROLLBACK TO SAVEPOINT before_update"); err != nil {
		t.Fatal(err)
	}
	got, err := f.q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: f.owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Downloads || got.CoverPhotoID != nil {
		t.Fatalf("downloads = %v, cover = %v; want settings unchanged", got.Downloads, got.CoverPhotoID)
	}
}
