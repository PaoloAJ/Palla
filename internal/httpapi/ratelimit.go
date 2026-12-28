package httpapi

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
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

// Begin starts a password attempt by ip on the gallery. When the client has no
// attempt left it reports false and how long until one is back, counting
// attempts still being checked as spent. Otherwise the caller checks the password and
// then calls end exactly once: end(true) spends the attempt (wrong password),
// end(false) gives it back.
func (l *unlockLimiter) Begin(ip, galleryID string) (end func(wrong bool), retryAfter time.Duration, ok bool) {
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
	if left := e.lim.TokensAt(now) - float64(e.held); left < 1 {
		return nil, untilToken(left, unlockEvery), false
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
	}, 0, true
}

func (l *unlockLimiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// clientIP is the visitor's address: the host part of RemoteAddr, or
// Cloudflare's CF-Connecting-IP when the request comes from this machine
// (cloudflared and the Vite proxy both connect from localhost). Anyone else
// could set that header to whatever they like.
func clientIP(r *http.Request) string {
	host, loopback := remoteHost(r)
	if loopback {
		if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
			return ip
		}
	}
	return host
}

// remoteHost is the address the connection comes from, and whether that is
// this machine: only then are a proxy's headers to be believed.
func remoteHost(r *http.Request) (host string, loopback bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	return host, err == nil && addr.IsLoopback()
}

// ipKey is the rate-limit key for a client IP: an IPv4 address as is, an
// IPv6 address as its /64, since one household or phone gets a whole /64 and
// can pick any address in it. Anything unparsable is its own key.
func ipKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.WithZone("").Unmap()
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}

// clientKey is the rate-limit key for the request's client IP.
func clientKey(r *http.Request) string { return ipKey(clientIP(r)) }

// Route limits: a burst, then one request every so often, per key.
const (
	limitIdle = 10 * time.Minute

	signInBurst   = 10
	signInEvery   = 6 * time.Second
	photoDLBurst  = 60
	photoDLEvery  = time.Second
	zipBurst      = 5
	zipEvery      = time.Minute
	zipsAtOnce    = 2
	joinBurst     = 30
	joinEvery     = time.Second
	favoriteBurst = 60
	favoriteEvery = time.Second
	// The per-IP ceiling on favorites, so minting visitors doesn't multiply
	// the per-visitor limit.
	favoriteIPBurst = 600
	favoriteIPEvery = 100 * time.Millisecond

	// zipBusyRetry is the Retry-After for a zip refused because two are
	// already streaming; there is no better guess at when one ends.
	zipBusyRetry = time.Minute
	// passwordBusyRetry is the Retry-After when every password-check slot
	// stayed taken.
	passwordBusyRetry = 5 * time.Second
)

// keyedLimiter is a token bucket per key: burst requests at once, then one
// every `every`. Keys idle for `idle` (ten minutes when zero) are dropped;
// every bucket in this package refills well within that, so forgetting one
// changes nothing.
type keyedLimiter struct {
	every time.Duration
	burst int
	idle  time.Duration
	now   func() time.Time

	mu        sync.Mutex
	entries   map[string]*keyedEntry
	lastPrune time.Time
}

type keyedEntry struct {
	lim  *rate.Limiter
	last time.Time
}

// Allow spends a token for key. When none is left it reports false and how
// long until one is.
func (l *keyedLimiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	idle := l.idle
	if idle <= 0 {
		idle = limitIdle
	}
	// Pruning here instead of on a timer keeps the limiter goroutine-free
	// and its tests on the injected clock.
	if now.Sub(l.lastPrune) >= pruneEvery {
		for k, e := range l.entries {
			if now.Sub(e.last) >= idle {
				delete(l.entries, k)
			}
		}
		l.lastPrune = now
	}
	if l.entries == nil {
		l.entries = map[string]*keyedEntry{}
	}
	e, found := l.entries[key]
	if !found {
		e = &keyedEntry{lim: rate.NewLimiter(rate.Every(l.every), l.burst)}
		l.entries[key] = e
	}
	e.last = now
	if e.lim.AllowN(now, 1) {
		return true, 0
	}
	return false, untilToken(e.lim.TokensAt(now), l.every)
}

// untilToken is how long a bucket holding tokens (less than one) needs to
// refill to one, at one token every `every`. It is rounded to the millisecond
// so float error doesn't turn 2s into 2.000000001s (and a Retry-After of 3).
func untilToken(tokens float64, every time.Duration) time.Duration {
	return time.Duration((1 - tokens) * float64(every)).Round(time.Millisecond)
}

func (l *keyedLimiter) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// rateLimit refuses requests over l's limit for the client's IP key.
func rateLimit(l *keyedLimiter, refuse func(c *gin.Context, retryAfter time.Duration)) gin.HandlerFunc {
	return rateLimitBy(l, func(c *gin.Context) string { return clientKey(c.Request) }, refuse)
}

// rateLimitBy refuses requests over l's limit for the key key returns.
func rateLimitBy(l *keyedLimiter, key func(c *gin.Context) string, refuse func(c *gin.Context, retryAfter time.Duration)) gin.HandlerFunc {
	return func(c *gin.Context) {
		if ok, retry := l.Allow(key(c)); !ok {
			c.Abort()
			refuse(c, retry)
			return
		}
		c.Next()
	}
}

// setRetryAfter sets Retry-After in whole seconds, rounded up, at least 1.
func setRetryAfter(c *gin.Context, d time.Duration) {
	secs := int64(math.Ceil(d.Seconds()))
	if secs < 1 {
		secs = 1
	}
	c.Header("Retry-After", strconv.FormatInt(secs, 10))
}

// zipGate bounds how many zips stream at once per key.
type zipGate struct {
	max int

	mu      sync.Mutex
	running map[string]int
}

// Acquire takes a place for key, or reports false when key already has max
// zips streaming. release gives the place back; calls after the first do
// nothing.
func (g *zipGate) Acquire(key string) (release func(), ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running[key] >= g.max {
		return nil, false
	}
	if g.running == nil {
		g.running = map[string]int{}
	}
	g.running[key]++
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			// A key with nothing streaming is dropped, so the map only
			// holds keys with a zip in progress.
			if g.running[key]--; g.running[key] <= 0 {
				delete(g.running, key)
			}
		})
	}, true
}

func (g *zipGate) size() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.running)
}

// zipLimit admits a zip when the client has fewer than the gate's max
// streaming, holding its place until the handler returns, panics included
// (a zip that fails mid-stream aborts with http.ErrAbortHandler).
func zipLimit(g *zipGate, refuse func(c *gin.Context, retryAfter time.Duration)) gin.HandlerFunc {
	return func(c *gin.Context) {
		release, ok := g.Acquire(clientKey(c.Request))
		if !ok {
			c.Abort()
			refuse(c, zipBusyRetry)
			return
		}
		defer release()
		c.Next()
	}
}
