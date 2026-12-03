// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/ratelimit"
)

// RC6: Admin → Diagnostics says what the request limit refused in the last
// hour and whose it mostly was, from the refusals themselves: Skirl's pages
// reading, the changes made in them, a token, a password, an address.
func TestDiagnosticsSaysWhoseRequestsWereRefused(t *testing.T) {
	clock := newSimClock(testNow)
	hs := newHarness(t, withNow(clock.Now), func(c *harnessConfig) { c.Limits = ratelimit.New(ratelimit.DefaultConfig(), clock.Now) })
	sess := hs.adminSession() // the address's first request
	refuse := func(n int, method, path, body string, header map[string]string) {
		t.Helper()
		for range n {
			hs.do(method, path, body, header)
		}
		if rec := hs.do(method, path, body, header); rec.Code != 429 {
			t.Fatalf("%s %s after %d: %d, want 429", method, path, n, rec.Code)
		}
	}
	session := map[string]string{"Authorization": "", "Cookie": sess["Cookie"], "Content-Type": "application/json"}
	refuse(600, http.MethodPost, "/alerts", "x", nil)          // the token: 1 refused
	hs.do(http.MethodPost, "/alerts", "x", nil)                // 2
	refuse(600, http.MethodGet, "/api/v1/topics", "", session) // the pages reading: 1
	for range 9 {
		hs.do(http.MethodGet, "/api/v1/topics", "", session) // 10
	}
	for range 3 {
		hs.do(http.MethodPost, "/api/v1/messages/read-all", `{"through":1}`, session) // changes: 3
	}
	hs.do(http.MethodGet, "/alerts/json?poll=1", "", basicAuth("admin", "admin-password")) // a password: 1
	refuse(59, http.MethodGet, "/api/v1/setup/state", "", noAuth)                          // signed out: 1
	for range 4 {
		hs.do(http.MethodGet, "/api/v1/setup/state", "", noAuth) // 5
	}

	requests := func() diagnostics.Check {
		t.Helper()
		run, err := hs.h.diagnostics.Current(context.Background())
		if err != nil || run == nil {
			t.Fatalf("current: %v %v", run, err)
		}
		for _, c := range run.Checks {
			if c.ID == "requests" {
				return c
			}
		}
		t.Fatal("no requests check")
		return diagnostics.Check{}
	}
	if _, err := hs.h.diagnostics.Run(context.Background(), diagnostics.Asked); err != nil {
		t.Fatal(err)
	}
	c := requests()
	want := `Requests refused: 21 in the last hour, mostly from Skirl's own pages reading (10, the most admin's pages). ` +
		`Also changes made in Skirl's pages (3, the most admin's pages); with tokens (2, the most admin's token "tests"); ` +
		`with passwords (1, the most admin's password); from visitors not signed in (5, the most from 192.0.2.1).`
	if c.Status != diagnostics.Warn || !strings.HasPrefix(c.Found, want) {
		t.Fatalf("after the refusals:\n got %s %q\nwant %q", c.Status, c.Found, want)
	}
	// The page reads it as every other check (the reads came back meanwhile).
	clock.advance(30 * time.Second)
	if rec := hs.api(http.MethodGet, "/api/v1/admin/diagnostics", "", sess); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"requests","status":"warn"`) {
		t.Fatalf("diagnostics: %d %.300s", rec.Code, rec.Body)
	}
	// An hour on, it has forgotten them.
	clock.advance(time.Hour)
	if c := requests(); c.Status != diagnostics.Pass || !strings.HasPrefix(c.Found, "No request was refused in the last hour.") {
		t.Fatalf("an hour later: %+v", c)
	}
}

// What is kept is bounded: a flood from many addresses keeps no more than
// refusedSources of them, and still counts every refusal.
func TestRefusedRequestsAreBounded(t *testing.T) {
	tally := newRefusedRequests()
	for i := range 1000 {
		a := netip.MustParseAddr(fmt.Sprintf("2001:db8:%x::1", i))
		tally.add(refusedSource(nil, auth.Identity{}, a), testNow)
	}
	got := tally.last(testNow)
	if got.Kinds[diagnostics.RefusedAddress] != 1000 || len(got.Sources) != refusedSources || len(tally.sources) != refusedSources {
		t.Fatalf("%d counted, %d sources kept (%d held), want 1000 and %d", got.Kinds[diagnostics.RefusedAddress], len(got.Sources), len(tally.sources), refusedSources)
	}
	if !strings.HasPrefix(got.Sources[0].Addr, "2001:db8:") || !strings.HasSuffix(got.Sources[0].Addr, "::/64") {
		t.Fatalf("an IPv6 address is its /64: %q", got.Sources[0].Addr)
	}
	// An hour later the old ones make room.
	later := testNow.Add(time.Hour + time.Minute)
	tally.add(diagnostics.RefusedSource{Kind: diagnostics.RefusedAddress, Addr: "203.0.113.9"}, later)
	if got := tally.last(later); got.Kinds[diagnostics.RefusedAddress] != 1 || len(got.Sources) != 1 || got.Sources[0].Addr != "203.0.113.9" || len(tally.sources) != 1 {
		t.Fatalf("an hour later: %+v, %d held", got, len(tally.sources))
	}
}
