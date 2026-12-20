package gallery_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/gallery/gallerytest"
	"palla/internal/google"
)

// missingPhoto adds a missing photo with the given Drive file ID.
func missingPhoto(t *testing.T, f *fixture, g db.Gallery, fileID string) db.Photo {
	t.Helper()
	ctx := context.Background()
	p, err := f.q.CreatePhoto(ctx, db.CreatePhotoParams{GalleryID: g.ID, Filename: "a.jpg", Mime: "image/jpeg", Bytes: 1, Width: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	if p, err = f.q.MarkPhotoReady(ctx, db.MarkPhotoReadyParams{ID: p.ID, DriveFileID: &fileID}); err != nil {
		t.Fatal(err)
	}
	if err := f.q.MarkPhotoMissing(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	return p
}

type photoState struct {
	Status  string
	Checked *time.Time
}

func state(t *testing.T, f *fixture, id uuid.UUID) photoState {
	t.Helper()
	var s photoState
	err := f.tx.QueryRow(context.Background(), "SELECT status, missing_checked_at FROM photos WHERE id = $1", id).Scan(&s.Status, &s.Checked)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRecheckMissing(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	f.drive.Files = map[string]google.FileInfo{
		"present": {ID: "present"},
		"trashed": {ID: "trashed", Trashed: true},
	}
	present := missingPhoto(t, f, g, "present")
	trashed := missingPhoto(t, f, g, "trashed")
	gone := missingPhoto(t, f, g, "gone")
	recent := missingPhoto(t, f, g, "recent")
	if _, err := f.tx.Exec(ctx, "UPDATE photos SET missing_checked_at = now() - interval '1 hour' WHERE id = $1", recent.ID); err != nil {
		t.Fatal(err)
	}
	f.drive.Files["recent"] = google.FileInfo{ID: "recent"}

	restored, err := f.svc.RecheckMissing(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	if restored != 1 {
		t.Errorf("restored = %d", restored)
	}
	if s := state(t, f, present.ID); s.Status != "ready" || s.Checked == nil {
		t.Errorf("present = %+v", s)
	}
	for name, id := range map[string]uuid.UUID{"trashed": trashed.ID, "gone": gone.ID} {
		if s := state(t, f, id); s.Status != "missing" || s.Checked == nil {
			t.Errorf("%s = %+v", name, s)
		}
	}
	if s := state(t, f, recent.ID); s.Status != "missing" {
		t.Errorf("recently checked photo was rechecked: %+v", s)
	}
}

func TestRecheckMissingLimit(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g := newGallery(t, f)
	f.drive.Files = map[string]google.FileInfo{}
	var ids []uuid.UUID
	for _, n := range []string{"a", "b", "c"} {
		f.drive.Files[n] = google.FileInfo{ID: n}
		ids = append(ids, missingPhoto(t, f, g, n).ID)
	}
	restored, err := f.svc.RecheckMissing(context.Background(), 2)
	if err != nil || restored != 2 {
		t.Fatalf("restored = %d, err = %v", restored, err)
	}
	checked := 0
	for _, id := range ids {
		if state(t, f, id).Checked != nil {
			checked++
		}
	}
	if checked != 2 {
		t.Errorf("checked = %d, want 2", checked)
	}
}

// perOwnerTokens fails for one owner.
type perOwnerTokens struct{ bad uuid.UUID }

func (p perOwnerTokens) Access(_ context.Context, id uuid.UUID) (string, error) {
	if id == p.bad {
		return "", google.ErrReconnect
	}
	return "tok", nil
}

func TestRecheckMissingSkipsRevokedOwner(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	other := otherUser(t, f)
	og, err := f.q.CreateGallery(ctx, db.CreateGalleryParams{OwnerID: other.ID, Slug: "zzzzzzzzzzzz", Title: "O", DriveFolderID: "x"})
	if err != nil {
		t.Fatal(err)
	}
	f.drive.Files = map[string]google.FileInfo{"mine": {ID: "mine"}, "theirs": {ID: "theirs"}}
	mine := missingPhoto(t, f, g, "mine")
	theirs := missingPhoto(t, f, og, "theirs")
	f.svc.Tokens = perOwnerTokens{bad: other.ID}

	restored, err := f.svc.RecheckMissing(ctx, 50)
	if err != nil || restored != 1 {
		t.Fatalf("restored = %d, err = %v", restored, err)
	}
	if s := state(t, f, mine.ID); s.Status != "ready" {
		t.Errorf("mine = %+v", s)
	}
	if s := state(t, f, theirs.ID); s.Status != "missing" || s.Checked != nil {
		t.Errorf("revoked owner's photo = %+v", s)
	}
}

func TestRecheckPhoto(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	f.drive.Files = map[string]google.FileInfo{"present": {ID: "present"}}
	back := missingPhoto(t, f, g, "present")
	gone := missingPhoto(t, f, g, "gone")

	p, err := f.svc.RecheckPhoto(ctx, f.owner.ID, back.ID)
	if err != nil || p.Status != "ready" {
		t.Fatalf("restored: %+v, %v", p, err)
	}
	p, err = f.svc.RecheckPhoto(ctx, f.owner.ID, gone.ID)
	if err != nil || p.Status != "missing" {
		t.Fatalf("gone: %+v, %v", p, err)
	}
	if state(t, f, gone.ID).Checked == nil {
		t.Error("missing_checked_at not set")
	}
	// A photo that is not missing comes back as it is.
	if p, err = f.svc.RecheckPhoto(ctx, f.owner.ID, back.ID); err != nil || p.Status != "ready" {
		t.Errorf("ready photo: %+v, %v", p, err)
	}
	if _, err := f.svc.RecheckPhoto(ctx, otherUser(t, f).ID, gone.ID); !errors.Is(err, gallery.ErrNotFound) {
		t.Errorf("foreign photo err = %v", err)
	}
	f.svc.Tokens = &gallerytest.FakeTokens{Err: google.ErrReconnect}
	if _, err := f.svc.RecheckPhoto(ctx, f.owner.ID, gone.ID); !errors.Is(err, google.ErrReconnect) {
		t.Errorf("revoked err = %v", err)
	}
}

func TestRecheckMissingRevokedOwnersDoNotStarveOthers(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g := newGallery(t, f)
	other := otherUser(t, f)
	if err := f.q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: other.ID, RefreshToken: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tx.Exec(ctx, "UPDATE google_credentials SET status = 'revoked' WHERE user_id = $1", other.ID); err != nil {
		t.Fatal(err)
	}
	og, err := f.q.CreateGallery(ctx, db.CreateGalleryParams{OwnerID: other.ID, Slug: "yyyyyyyyyyyy", Title: "O", DriveFolderID: "x"})
	if err != nil {
		t.Fatal(err)
	}
	f.drive.Files = map[string]google.FileInfo{"mine": {ID: "mine"}}
	f.svc.Tokens = perOwnerTokens{bad: other.ID}
	// More revoked photos than the limit, created first so they sort first.
	for _, n := range []string{"r1", "r2", "r3", "r4", "r5", "r6", "r7", "r8", "r9", "r10", "r11", "r12", "r13", "r14", "r15", "r16", "r17", "r18", "r19", "r20"} {
		missingPhoto(t, f, og, n)
	}
	mine := missingPhoto(t, f, g, "mine")
	restored, err := f.svc.RecheckMissing(ctx, 2)
	if err != nil || restored != 1 {
		t.Fatalf("restored = %d, err = %v", restored, err)
	}
	if s := state(t, f, mine.ID); s.Status != "ready" {
		t.Errorf("active owner's photo = %+v", s)
	}
}
