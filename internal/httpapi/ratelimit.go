package httpapi

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	unlockBurst = 5
	unlockEvery = 12 * time.Second
	unlockIdle  = 10 * time.Minute
	pruneEvery  = time.Minute
)

// unlockLimiter limits password guesses per client IP and gallery: a burst of
// five, then one every 12 seconds. Entries idle for ten minutes are dropped
// (by then their bucket is full again, so forgetting them changes nothing).
type unlockLimiter struct {
	now func() time.Time

	mu        sync.Mutex
	entries   map[limitKey]*limitEntry
	lastPrune time.Time
}

type limitKey struct{ ip, gallery string }

type limitEntry struct {
	lim  *rate.Limiter
	last time.Time
}

func newUnlockLimiter(now func() time.Time) *unlockLimiter {
	return &unlockLimiter{now: now, entries: map[limitKey]*limitEntry{}}
}

// Allow reports whether ip may try another password on the gallery now, and
// counts the attempt if so.
func (l *unlockLimiter) Allow(ip, galleryID string) bool {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	// Pruning here instead of on a timer keeps the limiter goroutine-free
	// and its tests on the injected clock.
	if now.Sub(l.lastPrune) >= pruneEvery {
		for k, e := range l.entries {
			if now.Sub(e.last) >= unlockIdle {
				delete(l.entries, k)
			}
		}
		l.lastPrune = now
	}
	k := limitKey{ip, galleryID}
	e, ok := l.entries[k]
	if !ok {
		e = &limitEntry{lim: rate.NewLimiter(rate.Every(unlockEvery), unlockBurst)}
		l.entries[k] = e
	}
	e.last = now
	return e.lim.AllowN(now, 1)
}

func (l *unlockLimiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// clientIP is the visitor's address: Cloudflare's CF-Connecting-IP when
// present, else the host part of RemoteAddr.
func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
