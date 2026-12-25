package gallery_test

import (
	"os"
	"testing"
	"time"
)

// TestMain gives the package a fixed non-UTC local zone, so a dropped .UTC()
// shows up as a shifted hour. It is set before any test runs because the
// database pool's goroutines read time.Local through time.Now.
func TestMain(m *testing.M) {
	time.Local = time.FixedZone("X", -5*3600)
	os.Exit(m.Run())
}
