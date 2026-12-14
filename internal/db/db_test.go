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
