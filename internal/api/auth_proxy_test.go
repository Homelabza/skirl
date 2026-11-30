// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/homelabza/skirl/internal/ratelimit"
)

// tokenFrom is a request with a bearer token from a connection at remote
// with the given X-Forwarded-For.
func tokenFrom(hs *harness, remote, xff, token string) int {
	req := httptest.NewRequest(http.MethodGet, "/v1/account", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = remote
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	hs.mux.ServeHTTP(rec, req)
	return rec.Code
}

// AUTH8. Attacker 1 (anyone who can reach the proxy). With proxy mode off,
// the default until the wizard's proxy step, or with the proxy not on the
// trusted list (since SEC2 that is only this machine), everyone behind the
// proxy seems to come from the proxy's address. A stranger's 10 bad tokens
// then refused every token for everyone for 10 minutes, and 10 wrong admin
// passwords refused the admin's right one, repeatably. Passing means: in
// that state, failures that cannot be attributed lock out only whoever
// caused them and, at worst, people who never signed in from where they
// are; the admin's right password and everyone's right tokens still work.
func TestSEC1_AUTH8_StrangerBehindUntrustedProxyLocksEveryoneOut(t *testing.T) {
	limit := ratelimit.DefaultConfig().FailedLogins
	const nginx = "172.18.0.2:40000" // the proxy, which Skirl does not believe
	const stranger = "203.0.113.66"
	bad := "tk_" + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, c := range []struct {
		name  string
		proxy ratelimit.Proxy
	}{
		{"proxy mode off", ratelimit.Proxy{}},
		{"the proxy not trusted", ratelimit.Proxy{Enabled: true, Trusted: ratelimit.DefaultTrusted()}},
	} {
		t.Run(c.name, func(t *testing.T) {
			hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
			hs.setProxy(c.proxy)
			// The admin signed in from her laptop before; her phone's app uses its token.
			if code := loginFrom(hs, nginx, "198.51.100.7", "admin-password"); code != http.StatusOK {
				t.Fatalf("the admin, before: %d", code)
			}
			if code := tokenFrom(hs, nginx, "198.51.100.8", hs.adminToken); code != http.StatusOK {
				t.Fatalf("the phone's token, before: %d", code)
			}
			// A stranger behind the same proxy: as many bad tokens and
			// wrong admin passwords as the limit. (Their requests share the
			// proxy's request allowance with everyone signed out, 60 at
			// once: rate-limits.md says what that allows.)
			for range limit {
				tokenFrom(hs, nginx, stranger, bad)
				loginFrom(hs, nginx, stranger, "guess")
			}
			if code := tokenFrom(hs, nginx, stranger, hs.adminToken); code != http.StatusTooManyRequests {
				t.Errorf("the stranger's own tokens: %d, want 429", code)
			}
			if code := loginFrom(hs, nginx, stranger, "admin-password"); code != http.StatusTooManyRequests {
				t.Errorf("the stranger's own passwords: %d, want 429", code)
			}
			// Nobody else is refused for it.
			if code := loginFrom(hs, nginx, "198.51.100.7", "admin-password"); code != http.StatusOK {
				t.Errorf("the admin's right password from her laptop after a stranger's failures: %d", code)
			}
			if code := tokenFrom(hs, nginx, "198.51.100.8", hs.adminToken); code != http.StatusOK {
				t.Errorf("the phone's right token after a stranger's bad ones: %d", code)
			}
			if code := tokenFrom(hs, nginx, "192.0.2.44", hs.adminToken); code != http.StatusOK {
				t.Errorf("a right token from a visitor never seen before: %d", code)
			}
		})
	}

	// The other side: a client that writes the header itself, a new
	// address each time, gets no more password checks than one address.
	t.Run("a new X-Forwarded-For each time", func(t *testing.T) {
		hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
		checked := 0
		for i := range 3 * limit {
			if loginFrom(hs, "203.0.113.9:40000", fmt.Sprintf("198.51.100.%d", i+1), "guess") == http.StatusUnauthorized {
				checked++
			}
		}
		if checked > limit {
			t.Errorf("%d wrong passwords for admin checked from one address, limit %d", checked, limit)
		}
	})
	// And without the header nothing changed: one address, its own counts.
	t.Run("no X-Forwarded-For", func(t *testing.T) {
		hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
		for range limit {
			tokenFrom(hs, "203.0.113.10:40000", "", bad)
		}
		if code := tokenFrom(hs, "203.0.113.10:40000", "", hs.adminToken); code != http.StatusTooManyRequests {
			t.Errorf("a right token after 10 bad ones from the same address: %d, want 429 (as ntfy)", code)
		}
	})
}
