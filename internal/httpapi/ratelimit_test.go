package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"palla/internal/gallery"
)

// fakeClock is safe to read from handlers running in other goroutines.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// try makes one password attempt: wrong says how it turned out.
func try(l *unlockLimiter, ip, gallery string, wrong bool) bool {
	end, _, ok := l.Begin(ip, gallery)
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
		end, _, ok := l.Begin("1.2.3.4", "g1")
		if !ok {
			t.Fatalf("parallel attempt %d refused within the burst", i+1)
		}
		ends = append(ends, end)
	}
	if _, _, ok := l.Begin("1.2.3.4", "g1"); ok {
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

// A refusal says how long until an attempt comes back, not just the refill
// interval.
func TestLimiterReportsExactWait(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
	l := newUnlockLimiter(clock.now)
	for i := 0; i < 5; i++ {
		try(l, "1.2.3.4", "g1", true)
	}
	for _, tc := range []struct{ after, want time.Duration }{
		{0, 12 * time.Second},
		{7 * time.Second, 5 * time.Second},
		{4 * time.Second, time.Second},
	} {
		clock.advance(tc.after)
		if _, wait, ok := l.Begin("1.2.3.4", "g1"); ok || wait != tc.want {
			t.Errorf("Begin = %v, %v; want a refusal with %v to wait", wait, ok, tc.want)
		}
	}
	clock.advance(time.Second)
	if !try(l, "1.2.3.4", "g1", true) {
		t.Error("refused after the reported wait")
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
}

func TestClientIPTrustsCloudflareOnlyFromLoopback(t *testing.T) {
	for _, c := range []struct{ remote, want string }{
		{"127.0.0.1:5000", "203.0.113.50"},
		{"[::1]:5000", "203.0.113.50"},
		{"203.0.113.9:5000", "203.0.113.9"},
		{"[2001:db8::7]:5000", "2001:db8::7"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		r.Header.Set("CF-Connecting-IP", "203.0.113.50")
		if got := clientIP(r); got != c.want {
			t.Errorf("RemoteAddr %s: clientIP = %q, want %q", c.remote, got, c.want)
		}
	}
	// From loopback without the header, the client is loopback itself.
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	if got := clientIP(r); got != "127.0.0.1" {
		t.Errorf("loopback without header: %q", got)
	}
}

func TestIPKey(t *testing.T) {
	a, b := ipKey("2001:db8:1:2:aaaa::1"), ipKey("2001:db8:1:2:bbbb::9")
	if a != b {
		t.Errorf("same /64: %q != %q", a, b)
	}
	if a != "2001:db8:1:2::/64" {
		t.Errorf("IPv6 key = %q, want 2001:db8:1:2::/64", a)
	}
	if c := ipKey("2001:db8:1:3::1"); c == a {
		t.Errorf("another /64 shares key %q", c)
	}
	if got := ipKey("192.0.2.1"); got != "192.0.2.1" {
		t.Errorf("IPv4 key = %q", got)
	}
	if got := ipKey("::ffff:192.0.2.1"); got != "192.0.2.1" {
		t.Errorf("IPv4-mapped key = %q", got)
	}
	if got := ipKey("not-an-ip"); got != "not-an-ip" {
		t.Errorf("unparsable key = %q", got)
	}
}

func TestKeyedLimiter(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	l := &keyedLimiter{every: 6 * time.Second, burst: 3, idle: 10 * time.Minute, now: clock.now}
	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d refused within the burst", i+1)
		}
	}
	ok, retry := l.Allow("a")
	if ok || retry != 6*time.Second {
		t.Fatalf("over the burst: ok = %v, retry = %v, want refused with 6s", ok, retry)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("another key refused")
	}
	clock.advance(4 * time.Second)
	if ok, retry := l.Allow("a"); ok || retry != 2*time.Second {
		t.Fatalf("after 4s: ok = %v, retry = %v, want refused with 2s", ok, retry)
	}
	clock.advance(2 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("refused after the refill")
	}

	// Idle keys are dropped.
	if n := l.size(); n != 2 {
		t.Fatalf("entries = %d, want 2", n)
	}
	clock.advance(9 * time.Minute)
	l.Allow("c")
	if n := l.size(); n != 3 {
		t.Fatalf("entries after 9m = %d, want 3", n)
	}
	clock.advance(time.Minute)
	l.Allow("c")
	if n := l.size(); n != 1 {
		t.Fatalf("entries after 10m idle = %d, want 1", n)
	}
}

func TestZipGate(t *testing.T) {
	g := &zipGate{max: 2}
	r1, ok1 := g.Acquire("a")
	r2, ok2 := g.Acquire("a")
	if !ok1 || !ok2 {
		t.Fatal("first two refused")
	}
	if _, ok := g.Acquire("a"); ok {
		t.Fatal("third allowed")
	}
	if r, ok := g.Acquire("b"); !ok {
		t.Fatal("another key refused")
	} else {
		r()
	}
	r1()
	r1() // a second release changes nothing
	if _, ok := g.Acquire("a"); !ok {
		t.Fatal("refused after a release")
	}
	if _, ok := g.Acquire("a"); ok {
		t.Fatal("double release freed two slots")
	}
	r2()
	if n := g.size(); n != 1 {
		t.Fatalf("keys = %d, want 1", n)
	}
}

const tooManyText = "Too many requests. Try again in a minute."

// expectRetryAfter checks the refusal's Retry-After is a positive number of
// seconds.
func expectRetryAfter(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	n, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || n < 1 {
		t.Errorf("Retry-After = %q, want seconds", rec.Header().Get("Retry-After"))
	}
}

func expectLimitedJSON(t *testing.T, e *env, rec *httptest.ResponseRecorder) {
	t.Helper()
	e.expect(t, rec, http.StatusTooManyRequests, "rate_limited")
	expectRetryAfter(t, rec)
}

func expectLimitedPage(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	expectPage(t, rec, http.StatusTooManyRequests, tooManyText)
	expectRetryAfter(t, rec)
}

const otherIP = "RemoteAddr"

func TestRouteLimits(t *testing.T) {
	t.Run("single downloads", func(t *testing.T) {
		e := newEnv(t)
		gid, photo := e.readyPhoto(t)
		e.setGallery(t, gid, "downloads = true")
		e.stock(e.drivePhotoFile(t, photo), []byte("original"))
		path := "/dl/photo/" + photo
		for i := 0; i < 60; i++ {
			e.expect(t, e.do(nil, "GET", path, nil), http.StatusOK, "")
		}
		expectLimitedPage(t, e.do(nil, "GET", path, nil))
		e.expect(t, e.do(nil, "GET", path, nil, otherIP, "198.51.100.7:4000"), http.StatusOK, "")
		e.clock.advance(time.Second)
		e.expect(t, e.do(nil, "GET", path, nil), http.StatusOK, "")
		expectLimitedPage(t, e.do(nil, "GET", path, nil))
	})

	t.Run("zips", func(t *testing.T) {
		e := newEnv(t)
		gid, slug, _ := e.stockedGallery(t)
		e.setGallery(t, gid, "downloads = true")
		path := "/dl/gallery/" + slug + ".zip"
		for i := 0; i < 5; i++ {
			e.expect(t, e.do(nil, "GET", path, nil), http.StatusOK, "")
		}
		rec := e.do(nil, "GET", path, nil)
		expectLimitedPage(t, rec)
		if rec.Header().Get("Content-Disposition") != "" {
			t.Error("refusal is an attachment")
		}
		e.expect(t, e.do(nil, "GET", path, nil, otherIP, "198.51.100.7:4000"), http.StatusOK, "")
		e.clock.advance(59 * time.Second)
		expectLimitedPage(t, e.do(nil, "GET", path, nil))
		e.clock.advance(time.Second)
		e.expect(t, e.do(nil, "GET", path, nil), http.StatusOK, "")
	})

	t.Run("joins", func(t *testing.T) {
		e := newEnv(t)
		_, slug, _ := e.openGallery(t)
		for i := 0; i < 30; i++ {
			e.expect(t, e.join(t, nil, slug, "guest"+strconv.Itoa(i)+"@example.com"), http.StatusOK, "")
		}
		expectLimitedJSON(t, e, e.join(t, nil, slug, "late@example.com"))
		e.expect(t, e.do(nil, "POST", "/g/"+slug+"/visitor", []byte(`{"email":"x@example.com"}`), otherIP, "198.51.100.7:4000"), http.StatusOK, "")
		e.clock.advance(time.Second)
		e.expect(t, e.join(t, nil, slug, "late@example.com"), http.StatusOK, "")
	})

	t.Run("favorites", func(t *testing.T) {
		e := newEnv(t)
		gid, slug, photos := e.openGallery(t)
		ana := e.joined(t, slug, gid, "ana@example.com")
		ben := e.joined(t, slug, gid, "ben@example.com")
		path := "/g/" + slug + "/favorites/" + photos[0]
		for i := 0; i < 60; i++ {
			method := "PUT"
			if i%2 == 1 {
				method = "DELETE"
			}
			e.expect(t, e.do(ana, method, path, nil), http.StatusNoContent, "")
		}
		expectLimitedJSON(t, e, e.do(ana, "PUT", path, nil))
		// Ben shares Ana's IP but not her bucket.
		e.expect(t, e.do(ben, "PUT", path, nil), http.StatusNoContent, "")
		e.clock.advance(time.Second)
		e.expect(t, e.do(ana, "PUT", path, nil), http.StatusNoContent, "")
		expectLimitedJSON(t, e, e.do(ana, "DELETE", path, nil))
	})

	t.Run("sign-in", func(t *testing.T) {
		e := newEnv(t)
		for _, path := range []string{"/auth/google", "/auth/google/callback?state=x"} {
			want := http.StatusFound
			if strings.Contains(path, "callback") {
				want = http.StatusBadRequest // no state cookie
			}
			for i := 0; i < 10; i++ {
				if rec := e.do(nil, "GET", path, nil); rec.Code != want {
					t.Fatalf("%s %d: status %d, want %d", path, i+1, rec.Code, want)
				}
			}
			expectLimitedPage(t, e.do(nil, "GET", path, nil))
			if rec := e.do(nil, "GET", path, nil, otherIP, "198.51.100.7:4000"); rec.Code != want {
				t.Fatalf("%s from another IP: status %d", path, rec.Code)
			}
		}
		e.clock.advance(5 * time.Second)
		expectLimitedPage(t, e.do(nil, "GET", "/auth/google", nil))
		e.clock.advance(time.Second)
		if rec := e.do(nil, "GET", "/auth/google", nil); rec.Code != http.StatusFound {
			t.Fatalf("after 6s: status %d", rec.Code)
		}
	})
}

// A wedding's guests share the venue's one IP; each heart toggle is counted
// against the guest, not the IP.
func TestFavoritesBehindOneNAT(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.openGallery(t)
	guests := make([]*http.Cookie, 10)
	for i := range guests {
		guests[i] = e.joined(t, slug, gid, "guest"+strconv.Itoa(i)+"@example.com")
	}
	toggle := func(i, n int) *httptest.ResponseRecorder {
		method := "PUT"
		if n%2 == 1 {
			method = "DELETE"
		}
		return e.do(guests[i], method, "/g/"+slug+"/favorites/"+photos[n%2], nil)
	}
	for i := range guests {
		for n := 0; n < 60; n++ {
			if rec := toggle(i, n); rec.Code != http.StatusNoContent {
				t.Fatalf("guest %d toggle %d: %d %s", i+1, n+1, rec.Code, rec.Body)
			}
		}
		if i == 0 {
			expectLimitedJSON(t, e, toggle(0, 60))
		}
	}
	// The first guest's refusal left the second guest's bucket alone.
	e.clock.advance(time.Second)
	e.expect(t, toggle(1, 60), http.StatusNoContent, "")
	e.expect(t, toggle(0, 60), http.StatusNoContent, "")
	expectLimitedJSON(t, e, toggle(0, 61))
}

// Minting visitors doesn't get around the favorites limit: the IP has a
// ceiling of its own.
func TestFavoritesIPCeiling(t *testing.T) {
	e := newEnv(t)
	gid, slug, photos := e.openGallery(t)
	toggle := func(c *http.Cookie, n int, hdr ...string) *httptest.ResponseRecorder {
		method := "PUT"
		if n%2 == 1 {
			method = "DELETE"
		}
		return e.do(c, method, "/g/"+slug+"/favorites/"+photos[0], nil, hdr...)
	}
	// 20 fresh visitors, 30 toggles each: 600 in all, within every
	// visitor's own bucket.
	total := 0
	for v := 0; v < 20; v++ {
		c := e.joined(t, slug, gid, "guest"+strconv.Itoa(v)+"@example.com")
		for n := 0; n < 30; n++ {
			if rec := toggle(c, n); rec.Code != http.StatusNoContent {
				t.Fatalf("toggle %d: %d %s", total+1, rec.Code, rec.Body)
			}
			total++
		}
	}
	fresh := e.joined(t, slug, gid, "fresh@example.com")
	expectLimitedJSON(t, e, toggle(fresh, 0))

	// Another IP has its own ceiling.
	const away = "198.51.100.7:4000"
	rec := e.do(nil, "POST", "/g/"+slug+"/visitor", []byte(`{"email":"away@example.com"}`), "RemoteAddr", away)
	e.expect(t, rec, http.StatusOK, "")
	e.expect(t, toggle(visitorCookie(t, rec, gid), 0, "RemoteAddr", away), http.StatusNoContent, "")

	// The ceiling refills at ten a second.
	e.clock.advance(time.Second)
	for n := 0; n < 10; n++ {
		e.expect(t, toggle(fresh, n), http.StatusNoContent, "")
	}
	expectLimitedJSON(t, e, toggle(fresh, 10))
}

// gatedDrive holds each download until the test lets it go: true makes it a
// body that fails partway, as when Drive drops the connection.
type gatedDrive struct {
	gallery.Drive
	started chan struct{}
	proceed chan bool
}

func (g gatedDrive) Download(ctx context.Context, accessToken, id string) (io.ReadCloser, int64, error) {
	select {
	case g.started <- struct{}{}:
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
	select {
	case broken := <-g.proceed:
		if broken {
			body := io.MultiReader(bytes.NewReader(bytes.Repeat([]byte("x"), 256<<10)), iotest.ErrReader(errors.New("drive went away")))
			return io.NopCloser(body), -1, nil
		}
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
	return g.Drive.Download(ctx, accessToken, id)
}

func TestZipGateReleases(t *testing.T) {
	quietLogs(t)
	e := newEnv(t)
	gid, photo := e.readyPhoto(t)
	e.setGallery(t, gid, "downloads = true")
	e.stock(e.drivePhotoFile(t, photo), []byte("original"))
	var g struct {
		Gallery gotGallery `json:"gallery"`
	}
	decode(t, e.do(e.owner, "GET", "/api/galleries/"+gid, nil), &g)
	drive := gatedDrive{Drive: e.svc.Drive, started: make(chan struct{}), proceed: make(chan bool)}
	e.svc.Drive = drive

	srv := httptest.NewServer(e.h)
	defer srv.Close()
	// Cancelled before Close (defers run last first): a failed assertion
	// ends the zips still parked in Drive instead of leaving Close waiting.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url := srv.URL + "/dl/gallery/" + g.Gallery.Slug + ".zip"
	get := func(ctx context.Context) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			return nil, err
		}
		return srv.Client().Do(req)
	}
	type result struct {
		status int
		err    error // reading the body
	}
	// start begins a zip and waits until it is streaming from Drive.
	start := func() chan result {
		t.Helper()
		done := make(chan result, 1)
		go func() {
			resp, err := get(ctx)
			if err != nil {
				done <- result{err: err}
				return
			}
			defer resp.Body.Close()
			_, err = io.ReadAll(resp.Body)
			done <- result{status: resp.StatusCode, err: err}
		}()
		select {
		case <-drive.started:
		case r := <-done:
			t.Fatalf("zip ended before streaming: %+v", r)
		case <-time.After(5 * time.Second):
			t.Fatal("zip never reached Drive")
		}
		return done
	}
	// third asks for one more zip; one wrongly admitted would park in
	// Drive, so it gives up after a few seconds.
	third := func() *http.Response {
		t.Helper()
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		resp, err := get(ctx)
		if err != nil {
			t.Fatalf("third zip: %v", err)
		}
		resp.Body.Close()
		return resp
	}

	a := start()
	b := start()
	if resp := third(); resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("third zip at once: %d Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}

	// A finished zip frees its place.
	drive.proceed <- false
	if r := <-a; r.status != http.StatusOK || r.err != nil {
		t.Fatalf("first zip: %+v", r)
	}
	c := start()

	// So does one that fails mid-stream.
	drive.proceed <- true
	if r := <-b; r.err == nil {
		t.Fatalf("broken zip ended cleanly: %+v", r)
	}
	d := start()
	if resp := third(); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("third zip at once after releases: %d", resp.StatusCode)
	}
	drive.proceed <- false
	drive.proceed <- false
	for _, done := range []chan result{c, d} {
		if r := <-done; r.status != http.StatusOK || r.err != nil {
			t.Fatalf("zip: %+v", r)
		}
	}
	srv.Close() // wait for the handlers before the test's transaction is touched again
}

func TestUnlockBusy(t *testing.T) {
	e := newEnv(t)
	_, slug, _ := e.passwordGallery(t)
	slots := make(chan struct{}, 1)
	e.svc.PasswordSlots = slots
	e.svc.PasswordWait = 20 * time.Millisecond

	slots <- struct{}{}
	rec := e.unlock(nil, slug, galleryPassword)
	expectPage(t, rec, http.StatusTooManyRequests, lockedText, limitedText)
	if got := rec.Header().Get("Retry-After"); got != "5" {
		t.Errorf("Retry-After = %q, want 5", got)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Errorf("busy refusal set cookies %v", rec.Header()["Set-Cookie"])
	}
	// Wrong passwords refused as busy aren't charged either.
	for i := 0; i < 5; i++ {
		expectPage(t, e.unlock(nil, slug, "wrong-password"), http.StatusTooManyRequests, limitedText)
	}
	<-slots

	// The whole burst of five wrong guesses is still there.
	for i := 0; i < 5; i++ {
		expectPage(t, e.unlock(nil, slug, "wrong-password"), http.StatusUnauthorized, wrongText)
	}
	expectPage(t, e.unlock(nil, slug, "wrong-password"), http.StatusTooManyRequests, limitedText)
}
