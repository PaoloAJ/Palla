package account_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"palla/internal/account"
	"palla/internal/db"
	"palla/internal/db/testdb"
	"palla/internal/media"
)

type fakeRevoker struct {
	calls []uuid.UUID
	err   error
}

func (r *fakeRevoker) Revoke(ctx context.Context, userID uuid.UUID) error {
	r.calls = append(r.calls, userID)
	return r.err
}

type fixture struct {
	svc     *account.Service
	q       *db.Queries
	revoker *fakeRevoker
	user    db.User
	other   db.User
	// galleries are the user's; keep is the other user's.
	galleries []db.Gallery
	keep      db.Gallery
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	q, _ := testdb.New(t)
	ctx := context.Background()
	store := &media.Store{Dir: t.TempDir()}
	user := mustUser(t, q, "ana")
	other := mustUser(t, q, "ben")
	f := &fixture{q: q, revoker: &fakeRevoker{}, user: user, other: other}
	f.svc = &account.Service{Q: q, Revoker: f.revoker, Media: store}
	for i, owner := range []uuid.UUID{user.ID, user.ID, other.ID} {
		g, err := q.CreateGallery(ctx, db.CreateGalleryParams{
			OwnerID: owner, Slug: strings.Repeat(string(rune('a'+i)), 12), Title: "G", DriveFolderID: "folder",
		})
		if err != nil {
			t.Fatal(err)
		}
		p, err := q.CreatePhoto(ctx, db.CreatePhotoParams{GalleryID: g.ID, Filename: "a.jpg", Mime: "image/jpeg", Bytes: 1, Width: 1, Height: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Write(g.ID, p.ID, media.Small, bytes.NewReader([]byte{0xFF, 0xD8, 0xFF, 1})); err != nil {
			t.Fatal(err)
		}
		if owner == user.ID {
			f.galleries = append(f.galleries, g)
		} else {
			f.keep = g
		}
	}
	return f
}

func mustUser(t *testing.T, q *db.Queries, name string) db.User {
	t.Helper()
	u, err := q.UpsertUser(context.Background(), db.UpsertUserParams{GoogleSub: name + "-" + t.Name(), Email: name + "@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.UpsertCredential(context.Background(), db.UpsertCredentialParams{UserID: u.ID, RefreshToken: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	return u
}

func (f *fixture) galleryDir(g db.Gallery) string {
	return filepath.Join(f.svc.Media.Dir, g.ID.String())
}

func dirExists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

// checkDeleted asserts the user, their galleries and their media are gone and
// the other user's are untouched.
func checkDeleted(t *testing.T, f *fixture) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.q.GetUser(ctx, f.user.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("user row: err = %v, want no rows", err)
	}
	if _, err := f.q.GetCredential(ctx, f.user.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("credential row: err = %v, want no rows", err)
	}
	for _, g := range f.galleries {
		if _, err := f.q.GetGallery(ctx, db.GetGalleryParams{ID: g.ID, OwnerID: f.user.ID}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("gallery %s: err = %v, want no rows", g.ID, err)
		}
		if dirExists(t, f.galleryDir(g)) {
			t.Errorf("gallery %s directory survived", g.ID)
		}
	}
	if _, err := f.q.GetUser(ctx, f.other.ID); err != nil {
		t.Errorf("other user: %v", err)
	}
	if _, err := f.q.GetGallery(ctx, db.GetGalleryParams{ID: f.keep.ID, OwnerID: f.other.ID}); err != nil {
		t.Errorf("other user's gallery: %v", err)
	}
	if !dirExists(t, f.galleryDir(f.keep)) {
		t.Error("other user's gallery directory removed")
	}
}

func TestDeleteAccount(t *testing.T) {
	f := newFixture(t)
	if err := f.svc.Delete(context.Background(), f.user.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.revoker.calls) != 1 || f.revoker.calls[0] != f.user.ID {
		t.Errorf("revoke calls = %v, want [%s]", f.revoker.calls, f.user.ID)
	}
	checkDeleted(t, f)
}

func TestDeleteAccountRevokeFailsStillDeletes(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	f := newFixture(t)
	f.revoker.err = errors.New("google: 503")
	if err := f.svc.Delete(context.Background(), f.user.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.revoker.calls) != 1 {
		t.Errorf("revoke calls = %v", f.revoker.calls)
	}
	checkDeleted(t, f)
	if !strings.Contains(logs.String(), "google: 503") {
		t.Errorf("revoke failure not logged: %q", logs.String())
	}
}
