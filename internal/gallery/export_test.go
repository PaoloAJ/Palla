package gallery

import (
	"sync/atomic"
	"testing"
)

// CountPasswordChecks counts the Argon2 checks CheckGalleryPassword runs for
// the rest of the test.
func CountPasswordChecks(t testing.TB) func() int64 {
	var n atomic.Int64
	old := checkPassword
	checkPassword = func(phc, pw string) bool {
		n.Add(1)
		return old(phc, pw)
	}
	t.Cleanup(func() { checkPassword = old })
	return n.Load
}
