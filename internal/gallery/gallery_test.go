package gallery_test

import (
	"context"
	"errors"
	"regexp"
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

var (
	_ gallery.Drive  = (*gallerytest.FakeDrive)(nil)
	_ gallery.Tokens = (*gallerytest.FakeTokens)(nil)
)

type fixture struct {
	svc   *gallery.Service
	q     *db.Queries
	tx    pgx.Tx
	drive *gallerytest.FakeDrive
	owner db.User
}

func newFixture(t *testing.T, root string, trashed bool) *fixture {
	t.Helper()
	q, tx := testdb.New(t)
	ctx := context.Background()
	owner, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "g-" + t.Name(), Email: "o@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: owner.ID, RefreshToken: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	drive := &gallerytest.FakeDrive{Folders: map[string]gallerytest.Folder{}}
	if root != "" {
		if err := q.SetRootFolder(ctx, db.SetRootFolderParams{UserID: owner.ID, RootFolderID: &root}); err != nil {
			t.Fatal(err)
		}
		drive.Folders[root] = gallerytest.Folder{Name: "Palla", Trashed: trashed}
	}
	svc := &gallery.Service{
		Q: q, Tokens: &gallerytest.FakeTokens{Token: "tok"}, Drive: drive,
		Media: &media.Store{Dir: t.TempDir()}, RootName: "Palla",
	}
	return &fixture{svc: svc, q: q, tx: tx, drive: drive, owner: owner}
}

func TestCreatePutsFolderUnderRoot(t *testing.T) {
	f := newFixture(t, "root-1", false)
	g, err := f.svc.Create(context.Background(), f.owner.ID, "  Wedding  ")
	if err != nil {
		t.Fatal(err)
	}
	folder, ok := f.drive.Folders[g.DriveFolderID]
	if !ok {
		t.Fatalf("gallery folder %q not in drive", g.DriveFolderID)
	}
	if folder.Parent != "root-1" || folder.Name != "Wedding" || g.Title != "Wedding" {
		t.Errorf("folder = %+v, title = %q", folder, g.Title)
	}
	if !regexp.MustCompile(`^[0-9A-Za-z]{12}$`).MatchString(g.Slug) {
		t.Errorf("slug = %q", g.Slug)
	}
}

func TestCreateRecreatesTrashedRoot(t *testing.T) {
	f := newFixture(t, "root-1", true)
	g, err := f.svc.Create(context.Background(), f.owner.ID, "Wedding")
	if err != nil {
		t.Fatal(err)
	}
	cred, err := f.q.GetCredential(context.Background(), f.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cred.RootFolderID == nil || *cred.RootFolderID == "root-1" {
		t.Fatalf("root not replaced: %v", cred.RootFolderID)
	}
	newRoot := f.drive.Folders[*cred.RootFolderID]
	if newRoot.Name != "Palla" || newRoot.Parent != "" {
		t.Errorf("new root = %+v", newRoot)
	}
	if f.drive.Folders[g.DriveFolderID].Parent != *cred.RootFolderID {
		t.Errorf("gallery folder parent = %q, want %q", f.drive.Folders[g.DriveFolderID].Parent, *cred.RootFolderID)
	}
}

func TestCreateValidatesTitle(t *testing.T) {
	f := newFixture(t, "root-1", false)
	before := len(f.drive.Folders)
	// Control characters never belong in a title, and Postgres rejects NUL
	// outright: catching them here keeps an orphan folder out of Drive.
	for _, title := range []string{"   ", strings.Repeat("é", 101), "Wed\x00ding", "Smith\nwedding", "Tab\there"} {
		if _, err := f.svc.Create(context.Background(), f.owner.ID, title); !errors.Is(err, gallery.ErrInvalid) {
			t.Errorf("title %q: err = %v, want ErrInvalid", title, err)
		}
	}
	if len(f.drive.Folders) != before {
		t.Error("drive was called for an invalid title")
	}
	if _, err := f.svc.Create(context.Background(), f.owner.ID, strings.Repeat("é", 100)); err != nil {
		t.Errorf("100 runes should be valid: %v", err)
	}
	if _, err := f.svc.Create(context.Background(), f.owner.ID, "Café 🎉 / Été"); err != nil {
		t.Errorf("accents, emoji and slashes should be valid: %v", err)
	}
}

func TestCreateReconnect(t *testing.T) {
	f := newFixture(t, "root-1", false)
	f.svc.Tokens = &gallerytest.FakeTokens{Err: google.ErrReconnect}
	if _, err := f.svc.Create(context.Background(), f.owner.ID, "Wedding"); !errors.Is(err, google.ErrReconnect) {
		t.Fatalf("err = %v, want ErrReconnect", err)
	}
	rows, err := f.q.ListGalleries(context.Background(), f.owner.ID)
	if err != nil || len(rows) != 0 {
		t.Errorf("rows = %v, err = %v", rows, err)
	}
}

type unauthorizedDrive struct{ *gallerytest.FakeDrive }

func (unauthorizedDrive) CreateFolder(context.Context, string, string, string) (string, error) {
	return "", google.ErrUnauthorized
}

func TestCreateMapsUnauthorizedToReconnect(t *testing.T) {
	f := newFixture(t, "", false)
	f.svc.Drive = unauthorizedDrive{f.drive}
	if _, err := f.svc.Create(context.Background(), f.owner.ID, "Wedding"); !errors.Is(err, google.ErrReconnect) {
		t.Fatalf("err = %v, want ErrReconnect", err)
	}
}

type fullDrive struct{ *gallerytest.FakeDrive }

func (fullDrive) CreateFolder(context.Context, string, string, string) (string, error) {
	return "", google.ErrStorageFull
}

func TestCreateKeepsStorageFull(t *testing.T) {
	f := newFixture(t, "", false)
	f.svc.Drive = fullDrive{f.drive}
	if _, err := f.svc.Create(context.Background(), f.owner.ID, "Wedding"); !errors.Is(err, google.ErrStorageFull) {
		t.Fatalf("err = %v, want ErrStorageFull", err)
	}
}

func TestGetForeignGallery(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	g, err := f.svc.Create(ctx, f.owner.ID, "Mine")
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "other-" + t.Name(), Email: "x@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Get(ctx, other.ID, g.ID); !errors.Is(err, gallery.ErrNotFound) {
		t.Fatalf("foreign: err = %v, want ErrNotFound", err)
	}
	if _, _, err := f.svc.Get(ctx, f.owner.ID, uuid.New()); !errors.Is(err, gallery.ErrNotFound) {
		t.Fatalf("missing: err = %v, want ErrNotFound", err)
	}
	got, photos, err := f.svc.Get(ctx, f.owner.ID, g.ID)
	if err != nil || got.ID != g.ID || len(photos) != 0 {
		t.Fatalf("own: %v %v %v", got, photos, err)
	}
}

func TestListNewestFirst(t *testing.T) {
	f := newFixture(t, "root-1", false)
	ctx := context.Background()
	var ids []uuid.UUID
	for _, title := range []string{"A", "B", "C"} {
		g, err := f.svc.Create(ctx, f.owner.ID, title)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, g.ID)
	}
	// now() is constant inside the test transaction, so spread the times out.
	base := time.Now().Add(-time.Hour)
	for i, id := range ids {
		if _, err := f.tx.Exec(ctx, "UPDATE galleries SET created_at = $1 WHERE id = $2", base.Add(time.Duration(i)*time.Minute), id); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := f.svc.List(ctx, f.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Title != "C" || rows[1].Title != "B" || rows[2].Title != "A" {
		t.Errorf("order = %v", rows)
	}
}
