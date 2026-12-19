package httpapi

import (
	"net/http/httptest"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func TestLimiterRefillsAndForgets(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
	l := newUnlockLimiter(clock.now)

	for i := 0; i < 5; i++ {
		if !l.Allow("1.2.3.4", "g1") {
			t.Fatalf("attempt %d refused within the burst", i+1)
		}
	}
	if l.Allow("1.2.3.4", "g1") {
		t.Fatal("6th attempt allowed")
	}
	clock.advance(11 * time.Second)
	if l.Allow("1.2.3.4", "g1") {
		t.Fatal("allowed after 11s")
	}
	clock.advance(time.Second)
	if !l.Allow("1.2.3.4", "g1") {
		t.Fatal("refused after 12s")
	}
	if l.Allow("1.2.3.4", "g1") {
		t.Fatal("two attempts allowed after 12s")
	}

	if n := l.size(); n != 1 {
		t.Fatalf("entries = %d, want 1", n)
	}
	clock.advance(9 * time.Minute)
	l.Allow("5.6.7.8", "g1")
	if n := l.size(); n != 2 {
		t.Fatalf("entries after 9m idle = %d, want 2", n)
	}
	clock.advance(time.Minute)
	l.Allow("5.6.7.8", "g1")
	if n := l.size(); n != 1 {
		t.Fatalf("entries after 10m idle = %d, want 1", n)
	}
	// A forgotten client starts again with a full burst.
	for i := 0; i < 5; i++ {
		if !l.Allow("1.2.3.4", "g1") {
			t.Fatalf("forgotten client: attempt %d refused", i+1)
		}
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
