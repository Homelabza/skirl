// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/ratelimit"
)

// RC6: the app's own reads (a request that only reads, made with the
// person's browser session) have an allowance of their own, with the
// signed-in numbers. Everything else a person does (sending, every write,
// tokens, passwords, the ntfy routes) still takes from the one allowance
// it always did. So a script with the person's own token cannot make the
// app refuse its person, and the app's background reads cannot refuse
// the person's scripts; nothing else got more room.

// sessionReads are requests the app makes on its own, every one a read.
var sessionReads = []string{"/api/v1/topics", "/api/v1/topics/alerts", "/api/v1/messages?topic=alerts",
	"/api/v1/devices", "/api/v1/admin/devices", "/api/v1/admin/overview", "/api/v1/admin/deliveries/recent"}

func TestATokenFloodLeavesTheAppsReadsAlone(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig())) // the clock stands still: nothing comes back
	sess := hs.adminSession()
	// The person's own script, with the person's own token, until refused.
	sent := 0
	for ; sent < 1000; sent++ {
		if rec := hs.do(http.MethodPost, "/alerts", "x", nil); rec.Code != 200 {
			assertError(t, rec, 429, 42901)
			break
		}
	}
	if sent != 600 {
		t.Fatalf("the token sent %d before it was refused, want the signed-in burst, 600", sent)
	}
	// The app's pages still load.
	for _, path := range sessionReads {
		if rec := hs.api(http.MethodGet, path, "", sess); rec.Code != 200 {
			t.Fatalf("GET %s with the session after the token's flood: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec := hs.api(http.MethodHead, "/api/v1/topics", "", sess); rec.Code != 200 {
		t.Fatalf("HEAD with the session: %d", rec.Code)
	}
	// Nothing else got more room: the person's allowance is empty for all of it.
	for _, c := range []struct {
		name, method, path, body string
		header                   map[string]string
	}{
		{"the token sending", http.MethodPost, "/alerts", "x", nil},
		{"the token reading the ntfy routes", http.MethodGet, "/alerts/json?poll=1", "", nil},
		{"the token reading /api/v1", http.MethodGet, "/api/v1/topics", "", bearer(hs.adminToken)},
		{"the token and the session together", http.MethodGet, "/api/v1/topics", "", map[string]string{"Authorization": "Bearer " + hs.adminToken, "Cookie": sess["Cookie"]}},
		{"a password", http.MethodGet, "/alerts/json?poll=1", "", basicAuth("admin", "admin-password")},
		{"the app sending", http.MethodPost, "/api/v1/messages", `{"topic":"alerts","message":"x"}`, sess},
		{"the app marking read", http.MethodPost, "/api/v1/messages/read-all", `{"through":1}`, sess},
		{"the app making a token", http.MethodPost, "/api/v1/tokens", `{"name":"ci","can_publish":true}`, sess},
		{"the app's report of use", http.MethodPost, "/api/v1/auth/activity", "", sess},
	} {
		var h map[string]string // nil: the harness's token
		if c.header != nil {
			h = map[string]string{"Authorization": ""}
			for k, v := range c.header {
				h[k] = v
			}
			if c.body != "" && strings.HasPrefix(c.path, "/api/") {
				h["Content-Type"] = "application/json"
			}
		}
		rec := hs.do(c.method, c.path, c.body, h)
		if rec.Code != 429 {
			t.Fatalf("%s after the flood: %d %s, want 429", c.name, rec.Code, rec.Body)
		}
		assertError(t, rec, 429, 42901)
	}
}

// The other way round: the app's reads use up their own allowance, the
// same size as the person's, and the person's scripts still send. Every
// browser and tab of the person shares it: a second sign-in brings no
// more.
func TestTheAppsReadsHaveTheSignedInNumbersOnce(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	hs.publish("alerts", "first", nil)
	one, two := hs.adminSession(), hs.adminSession()
	read := 0
	for ; read < 1000; read++ {
		sess := one
		if read%2 == 1 {
			sess = two
		}
		if rec := hs.api(http.MethodGet, "/api/v1/topics", "", sess); rec.Code != 200 {
			assertError(t, rec, 429, 42901)
			break
		}
	}
	if read != 600 {
		t.Fatalf("the sessions read %d before they were refused, want the signed-in burst, 600, for both together", read)
	}
	if rec := hs.api(http.MethodGet, "/api/v1/events", "", one); rec.Code != 429 {
		t.Fatalf("the event stream with the reads used up: %d, want 429", rec.Code)
	}
	// The person's other allowance is untouched by the app's reads (the
	// first publish took one).
	for i := range 599 {
		if rec := hs.do(http.MethodPost, "/alerts", "x", nil); rec.Code != 200 {
			t.Fatalf("the token's send %d after the app's reads: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	// The app's writes are the person's: they work while that is not empty.
	assertError(t, hs.do(http.MethodPost, "/alerts", "x", nil), 429, 42901)
	if rec := hs.api(http.MethodPost, "/api/v1/messages/read-all", `{"through":1}`, one); rec.Code != 429 {
		t.Fatalf("the app's write with the person's allowance empty: %d, want 429", rec.Code)
	}
	// Signed out, nothing changed: an address's 60, of which the two
	// sign-ins above took two.
	anon := 0
	for ; anon < 100; anon++ {
		if rec := hs.api(http.MethodGet, "/api/v1/setup/state", "", nil); rec.Code != 200 {
			assertError(t, rec, 429, 42901)
			break
		}
	}
	if anon != 58 {
		t.Fatalf("signed out: %d requests before the refusal, want 58 (60 less the two sign-ins)", anon)
	}
}
