package db_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"palla/internal/db"
	"palla/internal/db/testdb"
)

func TestMigrateIdempotent(t *testing.T) {
	ctx := context.Background()
	pool, err := db.Open(ctx, testdb.URL())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer pool.Close()
	for i := 0; i < 2; i++ {
		if err := db.Migrate(ctx, pool); err != nil {
			t.Fatalf("Migrate #%d: %v", i+1, err)
		}
	}
}

func TestUpsertUserNoDuplicate(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	a, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "sub-1", Email: "old@example.com", Name: "A"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "sub-1", Email: "new@example.com", Name: "A"})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != b.ID {
		t.Errorf("second upsert created a new user: %v != %v", a.ID, b.ID)
	}
	if b.Email != "new@example.com" {
		t.Errorf("email = %q, want new@example.com", b.Email)
	}
}

func TestSessionExpiry(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "sub-2", Email: "x@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreateSession(ctx, db.CreateSessionParams{ID: "expired", UserID: u.ID, ExpiresAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.GetSessionUser(ctx, "expired"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("GetSessionUser(expired) err = %v, want pgx.ErrNoRows", err)
	}
}

// Signing in again with a fresh refresh token must reactivate a revoked credential
// and drop the cached access token (it belongs to the old grant), but keep the
// Palla folder so no duplicate is created in Drive.
func TestUpsertCredentialResetsGrantKeepsFolder(t *testing.T) {
	q, _ := testdb.New(t)
	ctx := context.Background()
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "cred-1", Email: "c@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(time.Hour)
	root := "root-1"
	for _, err := range []error{
		q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: u.ID, RefreshToken: []byte("old")}),
		q.CacheAccessToken(ctx, db.CacheAccessTokenParams{UserID: u.ID, AccessToken: []byte("acc"), AccessExpires: &exp}),
		q.SetRootFolder(ctx, db.SetRootFolderParams{UserID: u.ID, RootFolderID: &root}),
		q.SetCredentialStatus(ctx, db.SetCredentialStatusParams{UserID: u.ID, Status: "revoked"}),
		q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: u.ID, RefreshToken: []byte("new")}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	c, err := q.GetCredential(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != "active" || string(c.RefreshToken) != "new" {
		t.Errorf("status = %q, refresh = %q; want active, new", c.Status, c.RefreshToken)
	}
	if c.AccessToken != nil || c.AccessExpires != nil {
		t.Errorf("cached access token kept: %q, %v", c.AccessToken, c.AccessExpires)
	}
	if c.RootFolderID == nil || *c.RootFolderID != "root-1" {
		t.Errorf("RootFolderID = %v, want root-1", c.RootFolderID)
	}
}

func TestCredentialStatusIsConstrained(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "cred-2", Email: "c@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: u.ID, RefreshToken: []byte("r")}); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SAVEPOINT s"); err != nil {
		t.Fatal(err)
	}
	if err := q.SetCredentialStatus(ctx, db.SetCredentialStatusParams{UserID: u.ID, Status: "paused"}); err == nil {
		t.Error("status 'paused' was accepted")
	}
	_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT s")
}

func TestDeletingUserRemovesSessionsAndCredential(t *testing.T) {
	q, tx := testdb.New(t)
	ctx := context.Background()
	u, err := q.UpsertUser(ctx, db.UpsertUserParams{GoogleSub: "cred-3", Email: "c@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.UpsertCredential(ctx, db.UpsertCredentialParams{UserID: u.ID, RefreshToken: []byte("r")}); err != nil {
		t.Fatal(err)
	}
	if err := q.CreateSession(ctx, db.CreateSessionParams{ID: "s-cred-3", UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.GetSessionUser(ctx, "s-cred-3"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("session survived its user: err = %v", err)
	}
	if _, err := q.GetCredential(ctx, u.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("credential survived its user: err = %v", err)
	}
}
