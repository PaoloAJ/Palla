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

func favoriteRows(t *testing.T, f *fixture, visitorID uuid.UUID) int {
	t.Helper()
	var n int
	if err := f.tx.QueryRow(context.Background(), "SELECT count(*) FROM favorites WHERE visitor_id=$1", visitorID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestJoinNormalizesEmail(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)

	jg, v, err := f.svc.Join(ctx, g.Slug, "  Ana@Example.COM ", pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Email != "ana@example.com" || v.GalleryID != g.ID || jg.ID != g.ID {
		t.Errorf("visitor = %+v, gallery = %v", v, jg.ID)
	}
	_, again, err := f.svc.Join(ctx, g.Slug, "ana@example.com", pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != v.ID {
		t.Errorf("second join gave visitor %v, want %v", again.ID, v.ID)
	}

	got, err := f.svc.Visitor(ctx, g.ID, v.ID)
	if err != nil || got.Email != "ana@example.com" {
		t.Errorf("Visitor = %+v, %v", got, err)
	}
	if _, err := f.svc.Visitor(ctx, g.ID, uuid.New()); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("unknown visitor: err = %v, want ErrNotFound", err)
	}

	long := make([]byte, 250)
	for i := range long {
		long[i] = 'a'
	}
	for _, bad := range []string{"nope", "a@", "Ana <ana@x.com>", "<ana@x.com>", "", "   ", string(long) + "@x.com"} {
		if _, _, err := f.svc.Join(ctx, g.Slug, bad, pubNow, nil); !errors.Is(err, gallery.ErrInvalid) {
			t.Errorf("Join(%q): err = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestJoinLockedAndExpired(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	const email = "ana@example.com"

	if _, _, err := f.svc.Join(ctx, "abcDEF123456", email, pubNow, nil); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("unknown slug: err = %v, want ErrNotFound", err)
	}

	setGallery(t, f, g, "password_hash=$1", "x")
	if _, _, err := f.svc.Join(ctx, g.Slug, email, pubNow, nil); !errors.Is(err, gallery.ErrLocked) {
		t.Errorf("locked: err = %v, want ErrLocked", err)
	}
	var seen []uuid.UUID
	if _, _, err := f.svc.Join(ctx, g.Slug, email, pubNow, gate(true, &seen)); err != nil {
		t.Errorf("locked, gate true: %v", err)
	}

	setGallery(t, f, g, "expires_at=$1", pubNow.Add(-time.Minute))
	if _, _, err := f.svc.Join(ctx, g.Slug, email, pubNow, gate(true, &seen)); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("expired: err = %v, want ErrNotFound", err)
	}

	// The same checks guard favorites.
	_, v, err := f.svc.Join(ctx, g.Slug, email, pubNow.Add(-time.Hour), gate(true, &seen))
	if err != nil {
		t.Fatal(err)
	}
	p := addPhoto(t, f, g, "a", true)
	if err := f.svc.SetFavorite(ctx, g.Slug, v.ID, p.ID, true, pubNow, gate(true, &seen)); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("favorite on expired: err = %v, want ErrNotFound", err)
	}
	setGallery(t, f, g, "expires_at=$1", nil)
	if err := f.svc.SetFavorite(ctx, g.Slug, v.ID, p.ID, true, pubNow, nil); !errors.Is(err, gallery.ErrLocked) {
		t.Errorf("favorite on locked: err = %v, want ErrLocked", err)
	}
}

func TestSetFavoriteScopes(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	other := newGallery(t, f)
	p := addPhoto(t, f, g, "a", true)
	uploading := addPhoto(t, f, g, "pending", false)
	foreign := addPhoto(t, f, other, "b", true)

	_, v, err := f.svc.Join(ctx, g.Slug, "ana@example.com", pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, ov, err := f.svc.Join(ctx, other.Slug, "ana@example.com", pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}

	for name, err := range map[string]error{
		"photo of another gallery":   f.svc.SetFavorite(ctx, g.Slug, v.ID, foreign.ID, true, pubNow, nil),
		"visitor of another gallery": f.svc.SetFavorite(ctx, g.Slug, ov.ID, p.ID, true, pubNow, nil),
		"uploading photo":            f.svc.SetFavorite(ctx, g.Slug, v.ID, uploading.ID, true, pubNow, nil),
		"unknown photo":              f.svc.SetFavorite(ctx, g.Slug, v.ID, uuid.New(), true, pubNow, nil),
	} {
		if !errors.Is(err, gallery.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
	if n := favoriteRows(t, f, v.ID) + favoriteRows(t, f, ov.ID); n != 0 {
		t.Fatalf("refused favorites left %d rows", n)
	}

	for _, on := range []bool{true, true} {
		if err := f.svc.SetFavorite(ctx, g.Slug, v.ID, p.ID, on, pubNow, nil); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := f.svc.VisitorFavorites(ctx, v.ID)
	if err != nil || len(ids) != 1 || ids[0] != p.ID {
		t.Fatalf("favorites = %v, %v", ids, err)
	}
	for _, on := range []bool{false, false} {
		if err := f.svc.SetFavorite(ctx, g.Slug, v.ID, p.ID, on, pubNow, nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := favoriteRows(t, f, v.ID); n != 0 {
		t.Errorf("on, on, off, off left %d rows", n)
	}
	if ids, err := f.svc.VisitorFavorites(ctx, v.ID); err != nil || len(ids) != 0 {
		t.Errorf("favorites after off = %v, %v", ids, err)
	}
}

func TestGalleryFavorites(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	a := addPhoto(t, f, g, "a.jpg", true)
	b := addPhoto(t, f, g, "b.jpg", true)
	c := addPhoto(t, f, g, "c.jpg", true)

	_, first, err := f.svc.Join(ctx, g.Slug, "zed@example.com", pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := f.svc.Join(ctx, g.Slug, "amy@example.com", pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, idle, err := f.svc.Join(ctx, g.Slug, "idle@example.com", pubNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Make the visit order explicit, whatever the clock did.
	for i, v := range []db.GalleryVisitor{first, second, idle} {
		if _, err := f.tx.Exec(ctx, "UPDATE gallery_visitors SET created_at=$1 WHERE id=$2", pubNow.Add(time.Duration(i)*time.Hour), v.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, fav := range []struct {
		v db.GalleryVisitor
		p db.Photo
	}{{first, c}, {first, a}, {second, b}} {
		if err := f.svc.SetFavorite(ctx, g.Slug, fav.v.ID, fav.p.ID, true, pubNow, nil); err != nil {
			t.Fatal(err)
		}
	}

	picks, err := f.svc.GalleryFavorites(ctx, f.owner.ID, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(picks) != 2 {
		t.Fatalf("picks = %+v, want 2 visitors with favorites", picks)
	}
	if picks[0].Email != "zed@example.com" || !picks[0].Since.Equal(pubNow) || len(picks[0].Photos) != 2 ||
		picks[0].Photos[0].ID != a.ID || picks[0].Photos[0].Filename != "a.jpg" || picks[0].Photos[1].ID != c.ID {
		t.Errorf("first visitor = %+v", picks[0])
	}
	if picks[1].Email != "amy@example.com" || len(picks[1].Photos) != 1 || picks[1].Photos[0].ID != b.ID {
		t.Errorf("second visitor = %+v", picks[1])
	}
}

func TestGalleryFavoritesForeignOwner(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	other, err := f.q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "other-" + t.Name(), Email: "x@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.GalleryFavorites(ctx, other.ID, g.ID); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("foreign owner: err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.GalleryFavorites(ctx, f.owner.ID, uuid.New()); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("unknown gallery: err = %v, want ErrNotFound", err)
	}
	picks, err := f.svc.GalleryFavorites(ctx, f.owner.ID, g.ID)
	if err != nil || len(picks) != 0 {
		t.Errorf("no favorites = %+v, %v", picks, err)
	}
}
