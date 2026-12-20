package httpapi

import (
	"net/http/httptest"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

// try makes one password attempt: wrong says how it turned out.
func try(l *unlockLimiter, ip, gallery string, wrong bool) bool {
	end, ok := l.Begin(ip, gallery)
	if ok {
		end(wrong)
	}
	return ok
}

func TestLimiterRefillsAndForgets(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
	l := newUnlockLimiter(clock.now)

	for i := 0; i < 5; i++ {
		if !try(l, "1.2.3.4", "g1", true) {
			t.Fatalf("attempt %d refused within the burst", i+1)
		}
	}
	if try(l, "1.2.3.4", "g1", true) {
		t.Fatal("6th attempt allowed")
	}
	// The right password doesn't get past the limit either.
	if try(l, "1.2.3.4", "g1", false) {
		t.Fatal("limited client allowed a right password")
	}
	clock.advance(11 * time.Second)
	if try(l, "1.2.3.4", "g1", true) {
		t.Fatal("allowed after 11s")
	}
	clock.advance(time.Second)
	if !try(l, "1.2.3.4", "g1", true) {
		t.Fatal("refused after 12s")
	}
	if try(l, "1.2.3.4", "g1", true) {
		t.Fatal("two attempts allowed after 12s")
	}

	if n := l.size(); n != 1 {
		t.Fatalf("entries = %d, want 1", n)
	}
	clock.advance(9 * time.Minute)
	try(l, "5.6.7.8", "g1", true)
	if n := l.size(); n != 2 {
		t.Fatalf("entries after 9m idle = %d, want 2", n)
	}
	clock.advance(time.Minute)
	try(l, "5.6.7.8", "g1", true)
	if n := l.size(); n != 1 {
		t.Fatalf("entries after 10m idle = %d, want 1", n)
	}
	// A forgotten client starts again with a full burst.
	for i := 0; i < 5; i++ {
		if !try(l, "1.2.3.4", "g1", true) {
			t.Fatalf("forgotten client: attempt %d refused", i+1)
		}
	}
}

func TestLimiterChargesOnlyWrongPasswords(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
	l := newUnlockLimiter(clock.now)

	for i := 0; i < 10; i++ {
		if !try(l, "1.2.3.4", "g1", false) {
			t.Fatalf("right password %d refused", i+1)
		}
	}
	for i := 0; i < 5; i++ {
		if !try(l, "1.2.3.4", "g1", true) {
			t.Fatalf("wrong password %d refused after right ones", i+1)
		}
	}
	if try(l, "1.2.3.4", "g1", true) {
		t.Fatal("6th wrong password allowed")
	}
}

// Attempts still being checked hold their slot, so parallel guesses can't
// all pass the peek before any of them is charged.
func TestLimiterHoldsAttemptsInFlight(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
	l := newUnlockLimiter(clock.now)

	var ends []func(bool)
	for i := 0; i < 5; i++ {
		end, ok := l.Begin("1.2.3.4", "g1")
		if !ok {
			t.Fatalf("parallel attempt %d refused within the burst", i+1)
		}
		ends = append(ends, end)
	}
	if _, ok := l.Begin("1.2.3.4", "g1"); ok {
		t.Fatal("6th parallel attempt allowed")
	}
	// An entry with attempts in flight isn't dropped as idle.
	clock.advance(10 * time.Minute)
	try(l, "5.6.7.8", "g1", false)
	if n := l.size(); n != 2 {
		t.Fatalf("entries = %d, want 2", n)
	}
	for _, end := range ends {
		end(false)
	}
	if !try(l, "1.2.3.4", "g1", true) {
		t.Fatal("refused after the parallel attempts were right")
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "192.0.2.7:51234"
	if got := clientIP(r); got != "192.0.2.7" {
		t.Errorf("no header: %q", got)
	}
	r.RemoteAddr = "[2001:db8::1]:443"
	if got := clientIP(r); got != "2001:db8::1" {
		t.Errorf("IPv6: %q", got)
	}
	r.Header.Set("CF-Connecting-IP", "203.0.113.9")
	if got := clientIP(r); got != "203.0.113.9" {
		t.Errorf("header: %q", got)
	}
}
