// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// gateStore holds every UserByName call (the first step of a password
// check, after the failed-login limit was consulted) until want callers are
// inside it, or two seconds pass. It makes the race in AUTH1 deterministic:
// it only shows how many requests got past the limit check before any
// failure was counted.
type gateStore struct {
	store.Store
	armed   atomic.Bool
	arrived atomic.Int32
	want    int32
	open    chan struct{}
	once    sync.Once
}

func (g *gateStore) UserByName(ctx context.Context, ws int64, name string) (store.User, error) {
	g.wait()
	return g.Store.UserByName(ctx, ws, name)
}

// TokenByHash is gated the same way: the first step of a token check.
func (g *gateStore) TokenByHash(ctx context.Context, hash string) (store.Token, store.User, error) {
	g.wait()
	return g.Store.TokenByHash(ctx, hash)
}

func (g *gateStore) wait() {
	if g.armed.Load() {
		if g.arrived.Add(1) >= g.want {
			g.once.Do(func() { close(g.open) })
		}
		select {
		case <-g.open:
		case <-time.After(2 * time.Second):
		}
	}
}

func newGatedHarness(t *testing.T, want int) (*harness, *gateStore) {
	t.Helper()
	g := &gateStore{want: int32(want), open: make(chan struct{})}
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()), withStoreWrapper(func(s store.Store) store.Store {
		g.Store = s
		return g
	}))
	return hs, g
}

// fire sends reqs concurrently through the mux and returns the status codes.
func fire(hs *harness, reqs []*http.Request) []int {
	codes := make([]int, len(reqs))
	var wg sync.WaitGroup
	for i, req := range reqs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			hs.mux.ServeHTTP(rec, req)
			codes[i] = rec.Code
		}()
	}
	wg.Wait()
	return codes
}

// evaluated counts the answers that mean the password was actually checked
// (401 wrong, 200 right), as opposed to refused by the limit (429).
func evaluated(codes []int) (n int, ok int) {
	for _, c := range codes {
		if c == http.StatusUnauthorized || c == http.StatusOK {
			n++
		}
		if c == http.StatusOK {
			ok++
		}
	}
	return n, ok
}

// AUTH1. Attacker 1 (anyone on the internet, no account). The failed-login
// limit (10 wrong passwords per user name and address per 10 minutes,
// docs/help/rate-limits.md) is checked before the password hash and
// counted after it, with nothing reserved in between, so every request
// already in flight passes the check. On the ntfy routes the request limit
// comes after authentication, so failed guesses are not rate limited at all.
// Against the release build 999 wrong passwords and then the right one were
// all checked in one 7-second burst from one address.
// Passing means: however many guesses arrive at once, at most FailedLogins
// of them are checked for one user name from one address in one window.
func TestSEC1_AUTH1_ConcurrentGuessesPassTheLimit(t *testing.T) {
	const n = 40
	limit := ratelimit.DefaultConfig().FailedLogins
	t.Run("ntfy Basic auth", func(t *testing.T) {
		hs, g := newGatedHarness(t, n)
		g.armed.Store(true)
		reqs := make([]*http.Request, n)
		for i := range reqs {
			pw := fmt.Sprintf("guess-%d", i)
			if i == n-1 {
				pw = "admin-password" // the right one, after 39 wrong ones
			}
			reqs[i] = httptest.NewRequest(http.MethodGet, "/v1/account", nil)
			reqs[i].Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("admin:"+pw)))
		}
		got, ok := evaluated(fire(hs, reqs))
		if got > limit {
			t.Fatalf("%d of %d concurrent passwords for one user from one address were checked (limit %d); right one accepted: %v",
				got, n, limit, ok == 1)
		}
	})
	t.Run("api/v1 sign-in", func(t *testing.T) {
		hs, g := newGatedHarness(t, n)
		g.armed.Store(true)
		reqs := make([]*http.Request, n)
		for i := range reqs {
			pw := fmt.Sprintf("guess-%d", i)
			if i == n-1 {
				pw = "admin-password"
			}
			reqs[i] = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
				strings.NewReader(`{"username":"admin","password":"`+pw+`"}`))
			reqs[i].Header.Set("Content-Type", "application/json")
		}
		got, ok := evaluated(fire(hs, reqs))
		if got > limit {
			t.Fatalf("%d of %d concurrent sign-ins for one user from one address were checked (limit %d); right one accepted: %v",
				got, n, limit, ok == 1)
		}
	})
	// SEC2: the same for tokens, which count per address.
	t.Run("bad tokens", func(t *testing.T) {
		hs, g := newGatedHarness(t, n)
		g.armed.Store(true)
		reqs := make([]*http.Request, n)
		for i := range reqs {
			reqs[i] = httptest.NewRequest(http.MethodGet, "/v1/account", nil)
			reqs[i].Header.Set("Authorization", fmt.Sprintf("Bearer tk_%029d", i))
		}
		got := 0
		for _, c := range fire(hs, reqs) {
			if c == http.StatusUnauthorized {
				got++
			}
		}
		if got > limit {
			t.Fatalf("%d of %d concurrent bad tokens from one address were checked (limit %d)", got, n, limit)
		}
	})
	// SEC2: failed credentials on the ntfy routes use up the address's
	// request allowance (before, the request limit applied only once
	// authentication had succeeded). One wrong password for each of 80 names,
	// under the spray limit of 100: the anonymous burst of 60 runs out first.
	t.Run("failed credentials use up the request allowance", func(t *testing.T) {
		hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
		burst := ratelimit.DefaultConfig().Anonymous.RequestBurst
		answered := 0
		var last *httptest.ResponseRecorder
		for i := range 80 {
			req := httptest.NewRequest(http.MethodGet, "/v1/account", nil)
			req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("user%d:guess", i))))
			last = httptest.NewRecorder()
			hs.mux.ServeHTTP(last, req)
			if last.Code == http.StatusUnauthorized {
				answered++
			}
		}
		if answered > burst {
			t.Fatalf("%d failed sign-ins answered 401 from one address; the request allowance is %d", answered, burst)
		}
		assertError(t, last, 429, 42901)
	})
}

// loginFrom is a sign-in as admin from a connection at remote with the
// given X-Forwarded-For.
func loginFrom(hs *harness, remote, xff, password string) int {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
		strings.NewReader(`{"username":"admin","password":"`+password+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = remote
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	hs.mux.ServeHTTP(rec, req)
	return rec.Code
}

// AUTH2. Attacker 6 (someone on the same network, or another container on
// the proxy's Docker network). With proxy mode on and the trusted list the
// wizard keeps (every private range: defaultTrustedProxies), any client
// whose own address is private is taken for a proxy, so the address Skirl
// counts is whatever it writes in X-Forwarded-For; through the shipped
// nginx config ($proxy_add_x_forwarded_for) a LAN visitor's own private
// address is skipped and the value it wrote is used. It can try passwords
// without limit (a new address per request) and lock out anyone whose
// address it knows. Passing means: a client that is not the proxy cannot
// choose the address its failures count against.
func TestSEC1_AUTH2_PrivateClientChoosesItsAddress(t *testing.T) {
	limit := ratelimit.DefaultConfig().FailedLogins
	t.Run("unlimited guesses from the LAN", func(t *testing.T) {
		hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
		hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: ratelimit.DefaultTrusted()})
		checked := 0
		for i := range 3 * limit {
			// A LAN machine talking to Skirl's port directly.
			if loginFrom(hs, "192.168.1.50:40000", fmt.Sprintf("203.0.113.%d", i+1), "guess") == http.StatusUnauthorized {
				checked++
			}
		}
		if checked > limit {
			t.Errorf("direct LAN client: %d wrong passwords for admin checked, limit %d", checked, limit)
		}
	})
	t.Run("unlimited guesses through the proxy", func(t *testing.T) {
		hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
		hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: ratelimit.DefaultTrusted()})
		checked := 0
		for i := range 3 * limit {
			// nginx (172.18.0.2) appended the LAN visitor's real address.
			xff := fmt.Sprintf("203.0.113.%d, 192.168.1.50", i+1)
			if loginFrom(hs, "172.18.0.2:40000", xff, "guess") == http.StatusUnauthorized {
				checked++
			}
		}
		if checked > limit {
			t.Errorf("LAN visitor through nginx: %d wrong passwords for admin checked, limit %d", checked, limit)
		}
	})
	t.Run("lock out the admin's address", func(t *testing.T) {
		hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
		hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: ratelimit.DefaultTrusted()})
		const victim = "198.51.100.7" // the admin's phone, seen through the proxy
		for range limit {
			loginFrom(hs, "192.168.1.50:40000", victim, "guess")
		}
		if code := loginFrom(hs, "172.18.0.2:40000", victim, "admin-password"); code != http.StatusOK {
			t.Errorf("the admin's right password from their own address: %d after a LAN client failed in their name", code)
		}
	})
	// SEC2: the same with the list "Trust this proxy" records for the proxy
	// it saw (nginx at 172.18.0.2), so the proxy's own forwarded addresses
	// are believed and nobody else's are.
	wizard := append(ratelimit.DefaultTrusted(), netip.MustParsePrefix("172.18.0.2/32"))
	t.Run("the proxy the wizard saw: no free guesses from the LAN", func(t *testing.T) {
		hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
		hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: wizard})
		checked := 0
		for i := range 3 * limit {
			if loginFrom(hs, "192.168.1.50:40000", fmt.Sprintf("203.0.113.%d", i+1), "guess") == http.StatusUnauthorized {
				checked++
			}
			// Through the proxy, with a header of its own: nginx appends its address.
			if loginFrom(hs, "172.18.0.2:40000", fmt.Sprintf("203.0.113.%d, 192.168.1.60", i+1), "guess") == http.StatusUnauthorized {
				checked++
			}
		}
		if checked > 2*limit {
			t.Errorf("two LAN clients, direct and through the proxy: %d wrong passwords for admin checked, limit %d each", checked, limit)
		}
	})
	t.Run("the proxy the wizard saw: the admin's address cannot be locked", func(t *testing.T) {
		hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
		hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: wizard})
		const victim = "198.51.100.7"
		for range 3 * limit {
			loginFrom(hs, "192.168.1.50:40000", victim, "guess")
		}
		if code := loginFrom(hs, "172.18.0.2:40000", victim, "admin-password"); code != http.StatusOK {
			t.Errorf("the admin's right password through the proxy: %d after a LAN client failed in their name", code)
		}
	})
}

// AUTH3. Attacker 1 with many addresses (an IPv6 /48 holds 65,536 /64s;
// tunnel brokers and many hosts hand them out). Wrong passwords are only
// ever counted per address (/64) and user name, and per address; nothing
// counts them per account. Passing means: wrong passwords for one account
// coming from many /64s of one /48 are refused at some point in a window.
func TestSEC1_AUTH3_NoLimitAcrossAddresses(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	const n = 200
	checked := 0
	for i := range n {
		req := httptest.NewRequest(http.MethodGet, "/v1/account", nil)
		req.RemoteAddr = fmt.Sprintf("[2001:db8:77:%x::1]:40000", i)
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("admin:guess")))
		rec := httptest.NewRecorder()
		hs.mux.ServeHTTP(rec, req)
		if rec.Code == http.StatusUnauthorized {
			checked++
		}
	}
	if checked == n {
		t.Fatalf("all %d wrong passwords for admin from %d /64s of one /48 were checked; none refused", n, n)
	}
	// SEC2: bounded, not merely refused at some point: the account's
	// allowance, twice what one address may try (the clock stands still
	// here, so none comes back).
	if free := ratelimit.AccountFactor * ratelimit.DefaultConfig().FailedLogins; checked > free {
		t.Errorf("%d wrong passwords for admin were checked at once from many addresses, want at most %d", checked, free)
	}
}

// SEC2, AUTH3: the per-account limit slows a stranger down without locking
// the owner out. The admin signs in from home; a stranger with many
// addresses guesses until the account is slowed. A new place then waits
// (429, with Retry-After); the admin at home still signs in at once, over
// the ntfy routes and /api/v1 alike.
func TestAccountSlowdownDoesNotLockTheOwnerOut(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	const home = "198.51.100.7:40000"
	basicFrom := func(remote, password string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/account", nil)
		req.RemoteAddr = remote
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("admin:"+password)))
		rec := httptest.NewRecorder()
		hs.mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := basicFrom(home, "admin-password"); rec.Code != http.StatusOK {
		t.Fatalf("the admin at home: %d", rec.Code)
	}
	refused := false
	for i := range 500 {
		if basicFrom(fmt.Sprintf("[2001:db8:77:%x::1]:40000", i), "guess").Code == http.StatusTooManyRequests {
			refused = true
			break
		}
	}
	if !refused {
		t.Fatal("500 wrong passwords for admin from 500 /64s: the account was never slowed")
	}
	rec := basicFrom("[2001:db8:99::1]:40000", "admin-password")
	assertError(t, rec, 429, 42909)
	if rec.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After for a slowed account")
	}
	// The sign-in page says why: the account, not this address.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"admin-password"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "[2001:db8:99::1]:40000"
	rec = httptest.NewRecorder()
	hs.mux.ServeHTTP(rec, req)
	assertError(t, rec, 429, 42980)
	if rec := basicFrom(home, "admin-password"); rec.Code != http.StatusOK {
		t.Errorf("the admin at home while a stranger guesses: %d, want 200", rec.Code)
	}
	if code := loginFrom(hs, home, "", "admin-password"); code != http.StatusOK {
		t.Errorf("the admin's sign-in at home while a stranger guesses: %d, want 200", code)
	}
}
