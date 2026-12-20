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

// unlockLimiter limits wrong password guesses per client IP and gallery: a
// burst of five, then one every 12 seconds. A right password costs nothing.
// Entries idle for ten minutes are dropped (by then their bucket is full
// again, so forgetting them changes nothing).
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
	// held counts attempts still being checked. Each holds a token without
	// spending it, so parallel guesses can't all pass before any is charged.
	held int
}

func newUnlockLimiter(now func() time.Time) *unlockLimiter {
	return &unlockLimiter{now: now, entries: map[limitKey]*limitEntry{}}
}

// Begin starts a password attempt by ip on the gallery. It reports false when
// the client has no attempt left. Otherwise the caller checks the password and
// then calls end exactly once: end(true) spends the attempt (wrong password),
// end(false) gives it back.
func (l *unlockLimiter) Begin(ip, galleryID string) (end func(wrong bool), ok bool) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	// Pruning here instead of on a timer keeps the limiter goroutine-free
	// and its tests on the injected clock.
	if now.Sub(l.lastPrune) >= pruneEvery {
		for k, e := range l.entries {
			if e.held == 0 && now.Sub(e.last) >= unlockIdle {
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
	if e.lim.TokensAt(now)-float64(e.held) < 1 {
		return nil, false
	}
	e.held++
	return func(wrong bool) {
		now := l.now()
		l.mu.Lock()
		defer l.mu.Unlock()
		e.held--
		e.last = now
		if wrong {
			// The held token is still there: only this attempt could spend it.
			e.lim.AllowN(now, 1)
		}
	}, true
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
