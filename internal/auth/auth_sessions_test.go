// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// AUTH5 (SEC1 review, low; fixed in SEC2). Attacker 8 (someone who copied
// a session cookie: a shared computer, a browser profile, a plain-HTTP
// network path). A session used to expire 30 days after it was last
// extended, and any use more than a day after the last extension moved the
// expiry 30 days on, so a copied cookie used now and then stayed valid for
// ever (OWASP Session Management: absolute timeout; ASVS 5.0 V7.3.2).
// Since SEC2 a browser session ends BrowserLifetime after sign-in however
// much it is used (sessions.go); only the installed app's session has no
// end of its own (TestInstalledSessionNeverLocksOrEnds).
// Passing means: a session used every 29 days still ends at some absolute
// age (this test allows it a year).
func TestSEC1_AUTH5_SessionHasNoAbsoluteLifetime(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	started := e.now
	sid, err := e.svc.StartSession(ctx, e.member, "test", addr.String())
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	for e.now.Sub(started) < 3*365*24*time.Hour {
		e.now = e.now.Add(29 * 24 * time.Hour)
		id, _, err := e.svc.Native(ctx, r, sid, addr)
		if err != nil {
			t.Fatal(err)
		}
		if id.Anonymous() {
			if age := e.now.Sub(started); age > 365*24*time.Hour {
				t.Fatalf("session ended only at %v", age)
			}
			return
		}
	}
	t.Fatalf("a session started %v ago and used every 29 days is still valid", e.now.Sub(started).Round(24*time.Hour))
}
