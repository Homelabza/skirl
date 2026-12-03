// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"strings"
	"testing"
)

// RC6: the requests check says how many requests the request limit refused
// in the last hour, whose they mostly were and what to do; it warns for a
// signed-in person's, and only says so for visitors not signed in.
func TestRequestsCheckNamesWhoWasRefused(t *testing.T) {
	f := newFixture(t)
	check := func(rr RequestRefusals) Check {
		t.Helper()
		f.requests = rr
		return f.runner().requests(context.Background())
	}
	const note = " Counted since Skirl started, at most the last hour. Only the request limit is counted (error 42901): failed sign-ins, new topics and open subscriptions have limits of their own and answer 429 too."

	if c := check(RequestRefusals{}); c.Status != Pass || c.Found != "No request was refused in the last hour."+note || c.Means != "" {
		t.Fatalf("nothing refused: %+v", c)
	}

	// Visitors not signed in only: said, no warning.
	c := check(RequestRefusals{Kinds: map[string]int{RefusedAddress: 25},
		Sources: []RefusedSource{{Kind: RefusedAddress, Addr: "203.0.113.9", Count: 20}, {Kind: RefusedAddress, Addr: "2001:db8:1:2::/64", Count: 5}}})
	if c.Status != Pass || c.Found != "No signed-in person's request was refused in the last hour. 25 requests were refused from visitors not signed in (25, the most from 203.0.113.9), whom the limit holds back."+note {
		t.Fatalf("visitors only: %+v", c)
	}

	// The incident: the app's own reads, mostly.
	c = check(RequestRefusals{Kinds: map[string]int{RefusedReads: 118, RefusedToken: 2, RefusedAddress: 3},
		Sources: []RefusedSource{
			{Kind: RefusedReads, Person: "ann", Count: 118},
			{Kind: RefusedAddress, Addr: "203.0.113.9", Count: 3},
			{Kind: RefusedToken, Person: "ann", Token: "wazuh", Count: 2},
		}})
	want := `Requests refused: 123 in the last hour, mostly from Skirl's own pages reading (118, the most ann's pages). Also with tokens (2, the most ann's token "wazuh"); from visitors not signed in (3, the most from 203.0.113.9).` + note
	if c.Status != Warn || c.Found != want || !strings.Contains(c.Means, "Skirl's own pages") || !strings.Contains(c.Fix, "Reload Skirl") {
		t.Fatalf("the app's reads:\n got %+v\nwant %s", c, want)
	}
	if c.Counts[RefusedReads] != 118 || c.Counts[RefusedToken] != 2 || c.Counts[RefusedAddress] != 3 || len(c.Counts) != 3 {
		t.Fatalf("counts %v", c.Counts)
	}

	// A script with the person's token, mostly: the token is named.
	c = check(RequestRefusals{Kinds: map[string]int{RefusedToken: 40, RefusedWrites: 3},
		Sources: []RefusedSource{{Kind: RefusedToken, Person: "ann", Token: "backup script", Count: 40}, {Kind: RefusedWrites, Person: "ann", Count: 3}}})
	if c.Status != Warn || !strings.HasPrefix(c.Found, `Requests refused: 43 in the last hour, mostly with tokens (40, the most ann's token "backup script"). Also changes made in Skirl's pages (3, the most ann's pages).`) ||
		!strings.Contains(c.Fix, "Admin → Tokens") {
		t.Fatalf("a token: %+v", c)
	}
	// A password, and the changes made in Skirl's pages.
	if c = check(RequestRefusals{Kinds: map[string]int{RefusedPassword: 7}, Sources: []RefusedSource{{Kind: RefusedPassword, Person: "bob", Count: 7}}}); c.Status != Warn ||
		!strings.HasPrefix(c.Found, "Requests refused: 7 in the last hour, mostly with passwords (7, the most bob's password).") || !strings.Contains(c.Fix, "give it a token") {
		t.Fatalf("a password: %+v", c)
	}
	if c = check(RequestRefusals{Kinds: map[string]int{RefusedWrites: 2}}); c.Status != Warn ||
		!strings.HasPrefix(c.Found, "Requests refused: 2 in the last hour, mostly changes made in Skirl's pages (2).") {
		t.Fatalf("changes, no source kept: %+v", c)
	}

	f.requests = RequestRefusals{}
	r := f.runner()
	r.cfg.Requests = nil
	if c := r.requests(context.Background()); c.Status != Skipped {
		t.Fatalf("nothing to read: %+v", c)
	}
}
