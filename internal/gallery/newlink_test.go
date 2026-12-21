package gallery_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/gallery"
)

func expiryPatch(t *time.Time) gallery.SettingsPatch {
	return gallery.SettingsPatch{ExpiresAt: gallery.Optional[time.Time]{Set: true, Value: t}}
}

func TestExpiredSlugNeverReturns(t *testing.T) {
	week := pubNow.Add(7 * 24 * time.Hour)
	for _, tc := range []struct {
		name  string
		patch gallery.SettingsPatch
	}{
		{"extended a week ahead", expiryPatch(&week)},
		{"cleared", expiryPatch(nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "root-1", false)
			f.svc.Now = func() time.Time { return pubNow }
			ctx := context.Background()
			g := newGallery(t, f)
			addPhoto(t, f, g, "a", true)
			setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))

			got, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, tc.patch)
			if err != nil {
				t.Fatal(err)
			}
			if got.Slug == g.Slug || !gallery.ValidSlug(got.Slug) {
				t.Fatalf("slug = %q after the expiry change, was %q", got.Slug, g.Slug)
			}
			if _, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
				t.Errorf("old slug: err = %v, want ErrNotFound", err)
			}
			v, err := f.svc.PublicGallery(ctx, got.Slug, pubNow, nil)
			if err != nil || v.Gallery.ID != g.ID || len(v.Photos) != 1 {
				t.Errorf("new slug: gallery %v, photos %d, err = %v", v.Gallery.ID, len(v.Photos), err)
			}
		})
	}

	t.Run("not yet expired keeps its slug", func(t *testing.T) {
		f := newFixture(t, "root-1", false)
		f.svc.Now = func() time.Time { return pubNow }
		ctx := context.Background()
		g := newGallery(t, f)
		setGallery(t, f, g, "expires_at=$1", pubNow.Add(time.Hour))
		got, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, expiryPatch(&week))
		if err != nil || got.Slug != g.Slug {
			t.Errorf("slug = %q (was %q), err = %v", got.Slug, g.Slug, err)
		}
		got, err = f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, expiryPatch(nil))
		if err != nil || got.Slug != g.Slug {
			t.Errorf("cleared: slug = %q (was %q), err = %v", got.Slug, g.Slug, err)
		}
	})

	t.Run("a gallery with no expiry keeps its slug", func(t *testing.T) {
		f := newFixture(t, "root-1", false)
		f.svc.Now = func() time.Time { return pubNow }
		g := newGallery(t, f)
		got, err := f.svc.UpdateSettings(context.Background(), f.owner.ID, g.ID, expiryPatch(&week))
		if err != nil || got.Slug != g.Slug {
			t.Errorf("slug = %q (was %q), err = %v", got.Slug, g.Slug, err)
		}
	})

	t.Run("other settings keep the slug and it stays not found", func(t *testing.T) {
		f := newFixture(t, "root-1", false)
		f.svc.Now = func() time.Time { return pubNow }
		ctx := context.Background()
		g := newGallery(t, f)
		setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
		off := false
		got, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{Downloads: gallery.Optional[bool]{Set: true, Value: &off}})
		if err != nil || got.Slug != g.Slug {
			t.Fatalf("slug = %q (was %q), err = %v", got.Slug, g.Slug, err)
		}
		// Moving the date but leaving it in the past keeps it expired and the slug too.
		past := pubNow.Add(-time.Second)
		got, err = f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, expiryPatch(&past))
		if err != nil || got.Slug != g.Slug {
			t.Fatalf("past date: slug = %q (was %q), err = %v", got.Slug, g.Slug, err)
		}
		if _, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})
}

func TestNewLink(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	p := addPhoto(t, f, g, "a", true)
	pw := "correct horse"
	week := pubNow.Add(7 * 24 * time.Hour)
	if _, err := f.svc.UpdateSettings(ctx, f.owner.ID, g.ID, gallery.SettingsPatch{
		Password:  gallery.Optional[string]{Set: true, Value: &pw},
		ExpiresAt: gallery.Optional[time.Time]{Set: true, Value: &week},
	}); err != nil {
		t.Fatal(err)
	}
	before, _, err := f.svc.Get(ctx, f.owner.ID, g.ID)
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.svc.NewLink(ctx, f.owner.ID, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Slug == g.Slug || !gallery.ValidSlug(got.Slug) {
		t.Errorf("slug = %q, was %q", got.Slug, g.Slug)
	}
	if _, err := f.svc.PublicGallery(ctx, g.Slug, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("old slug: err = %v, want ErrNotFound", err)
	}
	gate := func(db.Gallery) bool { return true }
	v, err := f.svc.PublicGallery(ctx, got.Slug, pubNow, gate)
	if err != nil || len(v.Photos) != 1 || v.Photos[0].ID != p.ID {
		t.Errorf("new slug: photos %d, err = %v", len(v.Photos), err)
	}

	after, photos, err := f.svc.Get(ctx, f.owner.ID, g.ID)
	if err != nil || len(photos) != 1 {
		t.Fatalf("Get: %d photos, err = %v", len(photos), err)
	}
	before.Slug, after.Slug = "", ""
	if after.ID != before.ID || after.Title != before.Title || after.Downloads != before.Downloads ||
		string(*after.PasswordHash) != string(*before.PasswordHash) || !after.ExpiresAt.Equal(*before.ExpiresAt) ||
		after.DriveFolderID != before.DriveFolderID {
		t.Errorf("settings changed: before %+v, after %+v", before, after)
	}

	other, err := f.q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "someone-else", Email: "x@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.NewLink(ctx, other.ID, g.ID); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("another photographer: err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.NewLink(ctx, f.owner.ID, uuid.New()); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("unknown gallery: err = %v, want ErrNotFound", err)
	}
}
