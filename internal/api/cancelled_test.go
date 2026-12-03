// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/ratelimit"
)

// RC6: a request its browser cancels while its credentials are being read
// (the app cancels a refetch under way when the list changes again) is no
// failed credential. It used to take one from the address's allowance, the
// one the sign-in page and every phone's receipts share, and answer 500 or,
// once that was used up, 429. Now it costs nothing and is logged as a
// client that went away (499). Wrong credentials are charged as before.
func TestACancelledRequestIsNoFailedCredential(t *testing.T) {
	cfg := ratelimit.DefaultConfig()
	cfg.Anonymous.RequestBurst, cfg.Anonymous.RequestEvery = 5, time.Hour
	hs := newHarness(t, withLimits(cfg))
	sess := hs.adminSession() // the address's first request
	hs.publish("alerts", "the topic", nil)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := func(method, path string, header map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader("x")).WithContext(gone)
		for k, v := range header {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		hs.srv.ServeHTTP(rec, req)
		return rec
	}
	for _, c := range []struct {
		name, method, path string
		header             map[string]string
	}{
		{"the app's session", http.MethodGet, "/api/v1/topics", sess},
		{"the app's session, a change", http.MethodPost, "/api/v1/messages/read-all", sess},
		{"a token on /api/v1", http.MethodGet, "/api/v1/topics", bearer(hs.adminToken)},
		{"a token on the ntfy routes", http.MethodPost, "/alerts", bearer(hs.adminToken)},
		{"a password on the ntfy routes", http.MethodGet, "/alerts/json?poll=1", basicAuth("admin", "admin-password")},
	} {
		for range 12 {
			if rec := cancelled(c.method, c.path, c.header); rec.Code != statusClientGone || rec.Body.Len() != 0 {
				t.Fatalf("%s, cancelled: %d %q, want %d and nothing", c.name, rec.Code, rec.Body, statusClientGone)
			}
		}
	}
	// None of it was a failed sign-in: the token is not refused for bad
	// tokens from this address (10 would refuse every token here).
	if rec := hs.do(http.MethodPost, "/alerts", "x", nil); rec.Code != 200 {
		t.Fatalf("the token after its cancelled requests: %d %s", rec.Code, rec.Body)
	}
	// Wrong credentials are charged to the address as before (SEC2,
	// AUTH1): two of the four left.
	for range 2 {
		assertError(t, hs.do(http.MethodGet, "/api/v1/topics", "", bearer("tk_wrongwrongwrongwrongwrongwrong")), 401, 40101)
	}
	for i := range 2 {
		if rec := hs.api(http.MethodGet, "/api/v1/setup/state", "", nil); rec.Code != 200 {
			t.Fatalf("signed-out request %d after 60 cancelled requests and 2 wrong tokens: %d, want 200", i+1, rec.Code)
		}
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/setup/state", "", nil), 429, 42901)
}
