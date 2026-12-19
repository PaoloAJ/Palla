package gallery_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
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
