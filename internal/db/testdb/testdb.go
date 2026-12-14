// Package testdb gives tests a migrated Postgres database, isolating each
// test in a transaction that is rolled back when the test ends.
package testdb

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"palla/internal/db"
)

const defaultURL = "postgres://localhost/palla_test?sslmode=disable"

var (
	once    sync.Once
	pool    *pgxpool.Pool
	initErr error
)

// URL returns TEST_DATABASE_URL or the local default.
func URL() string {
	if u := os.Getenv("TEST_DATABASE_URL"); u != "" {
		return u
	}
	return defaultURL
}

// New returns queries bound to a fresh transaction on the test database.
func New(t *testing.T) (*db.Queries, pgx.Tx) {
	t.Helper()
	ctx := context.Background()
	once.Do(func() {
		pool, initErr = db.Open(ctx, URL())
		if initErr == nil {
			initErr = db.Migrate(ctx, pool)
		}
	})
	if initErr != nil {
		t.Fatalf("test database (%s): %v", URL(), initErr)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	// Fail fast instead of hanging if two transactions in one test contend for a row.
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '5s'"); err != nil {
		t.Fatalf("lock_timeout: %v", err)
	}
	return db.New(tx), tx
}
