package google

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/db/testdb"
)

type fakeRoots struct {
	usable  bool
	created []string // "name|parent"
	newID   string
}

func (f *fakeRoots) FolderUsable(ctx context.Context, tok, id string) (bool, error) {
	return f.usable, nil
}

func (f *fakeRoots) CreateFolder(ctx context.Context, tok, name, parent string) (string, error) {
	f.created = append(f.created, name+"|"+parent)
	return f.newID, nil
}

func rootFixture(t *testing.T, stored *string) (*db.Queries, uuid.UUID) {
	t.Helper()
	q, _ := testdb.New(t)
	ctx := context.Background()
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "root-" + t.Name(), Email: "r@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: u.ID, RefreshToken: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	if stored != nil {
		if err := q.SetRootFolder(ctx, db.SetRootFolderParams{UserID: u.ID, RootFolderID: stored}); err != nil {
			t.Fatal(err)
		}
	}
	return q, u.ID
}

func storedRoot(t *testing.T, q *db.Queries, id uuid.UUID) string {
	t.Helper()
	c, err := q.GetCredential(context.Background(), id)
	if err != nil || c.RootFolderID == nil {
		t.Fatalf("GetCredential = %+v, %v", c, err)
	}
	return *c.RootFolderID
}

func TestEnsureRootFolderKeepsUsable(t *testing.T) {
	old := "old-root"
	q, uid := rootFixture(t, &old)
	f := &fakeRoots{usable: true, newID: "new-root"}
	got, err := EnsureRootFolder(context.Background(), q, f, uid, "tok", "Palla")
	if err != nil || got != "old-root" {
		t.Fatalf("EnsureRootFolder = %q, %v", got, err)
	}
	if len(f.created) != 0 {
		t.Errorf("created = %v, want none", f.created)
	}
}

func TestEnsureRootFolderReplacesTrashed(t *testing.T) {
	old := "old-root"
	q, uid := rootFixture(t, &old)
	f := &fakeRoots{usable: false, newID: "new-root"}
	got, err := EnsureRootFolder(context.Background(), q, f, uid, "tok", "Palla")
	if err != nil || got != "new-root" {
		t.Fatalf("EnsureRootFolder = %q, %v", got, err)
	}
	if len(f.created) != 1 || f.created[0] != "Palla|" {
		t.Errorf("created = %v", f.created)
	}
	if s := storedRoot(t, q, uid); s != "new-root" {
		t.Errorf("stored = %q", s)
	}
}

func TestEnsureRootFolderCreatesWhenUnset(t *testing.T) {
	q, uid := rootFixture(t, nil)
	f := &fakeRoots{newID: "new-root"}
	got, err := EnsureRootFolder(context.Background(), q, f, uid, "tok", "Palla")
	if err != nil || got != "new-root" {
		t.Fatalf("EnsureRootFolder = %q, %v", got, err)
	}
	if len(f.created) != 1 || f.created[0] != "Palla|" {
		t.Errorf("created = %v", f.created)
	}
	if s := storedRoot(t, q, uid); s != "new-root" {
		t.Errorf("stored = %q", s)
	}
}

var _ RootFolders = (*Drive)(nil)
