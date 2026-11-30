// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
)

// signInPaths are every way a user name and password are presented:
// the app's sign-in, and Basic auth and ?auth= on the ntfy routes, read
// and publish. (Unlock takes no user name: the session's. Setup makes the
// first admin and looks no name up.)
func signInPaths(hs *harness) map[string]func(user, pass string) *httptest.ResponseRecorder {
	basic := func(user, pass string) string {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
	}
	return map[string]func(user, pass string) *httptest.ResponseRecorder{
		"POST /api/v1/auth/login": func(user, pass string) *httptest.ResponseRecorder {
			return hs.api(http.MethodPost, "/api/v1/auth/login", fmt.Sprintf(`{"username":%q,"password":%q}`, user, pass), map[string]string{"Authorization": ""})
		},
		"Basic, GET /v1/account": func(user, pass string) *httptest.ResponseRecorder {
			return hs.do(http.MethodGet, "/v1/account", "", map[string]string{"Authorization": basic(user, pass)})
		},
		"Basic, publishing": func(user, pass string) *httptest.ResponseRecorder {
			return hs.do(http.MethodPost, "/ann-topic", "hello", map[string]string{"Authorization": basic(user, pass)})
		},
		"?auth=, reading": func(user, pass string) *httptest.ResponseRecorder {
			q := base64.RawURLEncoding.EncodeToString([]byte(basic(user, pass)))
			return hs.do(http.MethodGet, "/ann-topic/json?poll=1&auth="+url.QueryEscape(q), "", map[string]string{"Authorization": ""})
		},
	}
}

// SEC3 C: sign-in gives the same answer for a name that exists and one
// that does not, on every way of signing in: and for a disabled person
// (even with their right password), a name in other letter case and one
// no account can have.
func TestSignInSameAnswerForEveryName(t *testing.T) {
	hs := newHarness(t, withLimits(noLimits()))
	hs.member("ann", auth.NewUser{})
	dora, _ := hs.member("dora", auth.NewUser{})
	if rec := hs.api(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", dora.ID), `{"disabled":true}`, hs.adminSession()); rec.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
	tries := []struct{ what, user, pass string }{
		{"a name that exists, wrong password", "ann", "not-her-password"},
		{"a name nobody has", "nobody-here", "not-her-password"},
		{"a name that exists in other letters", "ANN", "not-her-password"},
		{"a disabled person, their right password", "dora", "dora-password"},
		{"a disabled person, a wrong one", "dora", "not-her-password"},
		{"a name no account can have", "not a name!", "not-her-password"},
		{"a password too long to check", "ann", strings.Repeat("x", 2000)},
	}
	for path, try := range signInPaths(hs) {
		var want string
		for i, c := range tries {
			rec := try(c.user, c.pass)
			got := fmt.Sprintf("%d %s %s %q", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("WWW-Authenticate"), strings.TrimSpace(rec.Body.String()))
			if i == 0 {
				want = got
				if rec.Code != http.StatusUnauthorized {
					t.Errorf("%s, %s: %s", path, c.what, got)
				}
				continue
			}
			if got != want {
				t.Errorf("%s, %s: %s; a wrong password for a name that exists: %s", path, c.what, got, want)
			}
		}
	}
}

// SEC3 C: and takes the same time. Robust under load: the tries for a
// name that exists and for one that does not alternate, so a busy machine
// slows both alike, and the test only asks that the unknown name's median
// is of the same order as the known one's. Were the hash skipped for an
// unknown name (what makes the difference measurable), it would be a
// hundred times shorter, not half.
func TestSignInSameTimeForEveryName(t *testing.T) {
	hs := newHarness(t, withLimits(noLimits()), withParams(auth.Params{Memory: 4096, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}))
	hs.member("ann", auth.NewUser{})
	const n = 41
	for path, try := range signInPaths(hs) {
		if strings.HasPrefix(path, "Basic, publishing") || strings.HasPrefix(path, "?auth=") {
			continue // the same check as GET /v1/account
		}
		known, unknown := make([]time.Duration, 0, n), make([]time.Duration, 0, n)
		for range n {
			start := time.Now()
			try("ann", "not-her-password")
			known = append(known, time.Since(start))
			start = time.Now()
			try("nobody-here", "not-her-password")
			unknown = append(unknown, time.Since(start))
		}
		slices.Sort(known)
		slices.Sort(unknown)
		k, u := known[n/2], unknown[n/2]
		t.Logf("%s: median %v for a name that exists, %v for one that does not", path, k, u)
		if u < k/3 || u > 3*k {
			t.Errorf("%s: an unknown name takes %v, a known one %v: the time tells them apart", path, u, k)
		}
	}
}

// The measurement SEC3 C asked for, with the real hash parameters and 200
// tries of each, alternating: SKIRL_MEASURE_SIGNIN=1 go test ./internal/api
// -run TestSignInTimingMeasured -v. Skipped otherwise (it takes a minute).
func TestSignInTimingMeasured(t *testing.T) {
	if os.Getenv("SKIRL_MEASURE_SIGNIN") == "" {
		t.Skip("set SKIRL_MEASURE_SIGNIN=1 to measure")
	}
	hs := newHarness(t, withLimits(noLimits()), withParams(auth.DefaultParams))
	hs.member("ann", auth.NewUser{})
	dora, _ := hs.member("dora", auth.NewUser{})
	hs.api(http.MethodPatch, fmt.Sprintf("/api/v1/users/%d", dora.ID), `{"disabled":true}`, hs.adminSession())
	const n = 200
	for _, path := range []string{"POST /api/v1/auth/login", "Basic, GET /v1/account", "?auth=, reading"} {
		try := signInPaths(hs)[path]
		cases := []struct{ what, user, pass string }{
			{"exists", "ann", "not-her-password"}, {"unknown", "nobody-here", "not-her-password"},
			{"disabled", "dora", "dora-password"}, {"other case", "ANN", "not-her-password"},
		}
		times := make([][]time.Duration, len(cases))
		for range n {
			for i, c := range cases {
				start := time.Now()
				try(c.user, c.pass)
				times[i] = append(times[i], time.Since(start))
			}
		}
		for i, c := range cases {
			slices.Sort(times[i])
			t.Logf("%s, %s: median %v (p10 %v, p90 %v)", path, c.what, times[i][n/2], times[i][n/10], times[i][n*9/10])
		}
	}
}
