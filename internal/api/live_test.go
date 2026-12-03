// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/diagnostics"
)

// A change reaches the pages that show it, and only those: tokens the
// owner's other tabs and the admins, people the admins only, a topic's
// access the streams that may read it, templates everyone.
func TestChangesReachTheirAudience(t *testing.T) {
	hs := newHarness(t, withKeepalive(time.Hour))
	srv := hs.serve()
	_, annTok := hs.member("ann", auth.NewUser{})
	hs.member("bob", auth.NewUser{})
	hs.publish("ann-only", "x", bearer(annTok))
	annSess, bobSess, adminSess := hs.session("ann"), hs.session("bob"), hs.adminSession()
	ann, bob, admin := hs.openEvents(srv, annSess), hs.openEvents(srv, bobSess), hs.openEvents(srv, adminSess)
	for _, s := range []*sse{ann, bob, admin} {
		s.expect("hello", "{}")
	}

	// Ann makes a token: her other tab and the admins hear of it, Bob not.
	if rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"ci","can_publish":true}`, annSess); rec.Code != 201 {
		t.Fatalf("token: %d %s", rec.Code, rec.Body)
	}
	ann.expectChange("tokens")
	admin.expectChange("tokens")
	bob.noChange("tokens", 300*time.Millisecond)

	// An admin adds a person: admins only.
	if rec := hs.api(http.MethodPost, "/api/v1/users", `{"username":"cy","password":"cy-password-long"}`, adminSess); rec.Code != 201 {
		t.Fatalf("person: %d %s", rec.Code, rec.Body)
	}
	admin.expectChange("people")
	ann.noChange("people", 300*time.Millisecond)

	// Access to Ann's private topic: the streams that may read it.
	if rec := hs.api(http.MethodPut, "/api/v1/topics/ann-only/access/bob", `{"can_read":false,"can_publish":true}`, adminSess); rec.Code != 200 {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}
	if r := ann.expectChange("access"); !strings.Contains(r.data, `"topic":"ann-only"`) {
		t.Fatalf("access event %s", r.data)
	}
	admin.expectChange("access")
	bob.noChange("access", 300*time.Millisecond)

	// A template: everyone (the Send tab offers the names).
	if rec := hs.api(http.MethodPut, "/api/v1/admin/templates/mine", `{"title":"{{.title}}","message":"{{.text}}"}`, adminSess); rec.Code != 201 {
		t.Fatalf("template: %d %s", rec.Code, rec.Body)
	}
	for _, s := range []*sse{ann, bob, admin} {
		s.expectChange("templates")
	}

	// A refused change says nothing.
	if rec := hs.api(http.MethodPost, "/api/v1/users", `{"username":"cy","password":"cy-password-long"}`, adminSess); rec.Code == 201 {
		t.Fatal("the same person twice")
	}
	admin.noChange("people", 300*time.Millisecond)

	// A message tells the admins (Overview's counts), not the members.
	hs.publish("ann-only", "y", bearer(annTok))
	admin.expectChange("messages")
	ann.noChange("messages", 300*time.Millisecond)
}

// Many changes at once are announced at once, then once more.
func TestChangesAreCoalesced(t *testing.T) {
	hs := newHarness(t, withKeepalive(time.Hour))
	srv := hs.serve()
	admin := hs.openEvents(srv, hs.adminSession())
	admin.expect("hello", "{}")
	for range 20 {
		hs.publish("busy", "x", nil)
	}
	admin.expectChange("messages")
	n := 1
	deadline := time.After(liveWindow + 500*time.Millisecond)
	for done := false; !done; {
		select {
		case r := <-admin.changes:
			if strings.Contains(r.data, `"messages"`) {
				n++
			}
		case <-deadline:
			done = true
		}
	}
	if n != 2 {
		t.Fatalf("%d messages events for 20 messages, want 2 (the first at once, one at the end of the window)", n)
	}
}

// docs/specs/T1a.md, section 2: a server check that failed and then
// passes is gone from what Overview reads, without anyone running the
// checks: a page that finds the result old starts a run, and its end is
// announced to the admins' streams. That is for the checks a run keeps
// (the database's, here its folder open to others, and push-reach); a
// check on Skirl's own data, such as the push keys, says how it is now in
// every answer (RC1, diagnostics.Runner.Current).
func TestAFailingCheckThatPassesLaterClearsByItself(t *testing.T) {
	now := atomic.Int64{}
	now.Store(testNow.Unix())
	var keysBroken, folderOpen atomic.Bool
	keysBroken.Store(true)
	folderOpen.Store(true)
	hs := newHarness(t, withKeepalive(time.Hour), withNow(func() time.Time { return time.Unix(now.Load(), 0) }),
		withDiagnostics(func(c *diagnostics.Config) {
			c.CheckKeys = func(context.Context) error {
				if keysBroken.Load() {
					return errors.New("the push key pair is missing")
				}
				return nil
			}
			c.Private = func() string {
				if folderOpen.Load() {
					return "In /data, readable by other users: . is drwxr-xr-x."
				}
				return ""
			}
		}))
	srv := hs.serve()
	adminSess := hs.adminSession()
	admin := hs.openEvents(srv, adminSess)
	admin.expect("hello", "{}")
	read := func() diagnosticsJSON {
		t.Helper()
		var out diagnosticsJSON
		rec := hs.api(http.MethodGet, "/api/v1/admin/diagnostics", "", adminSess)
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
			t.Fatalf("diagnostics: %d %s", rec.Code, rec.Body)
		}
		return out
	}
	status := func(d diagnosticsJSON, id string) string {
		for _, c := range d.Last.Checks {
			if c.ID == id {
				return c.Status
			}
		}
		return ""
	}

	// Nothing stored yet: reading starts the first run.
	if d := read(); d.Last != nil || !d.Running {
		t.Fatalf("first read: %+v", d)
	}
	admin.expectChange("diagnostics")
	d := read()
	if d.Running || status(d, "push-keys") != diagnostics.Fail || status(d, "database") != diagnostics.Warn {
		t.Fatalf("after the first run: running %v, push-keys %q, database %q", d.Running, status(d, "push-keys"), status(d, "database"))
	}

	// The keys are fixed: the next answer says so, with no run.
	keysBroken.Store(false)
	if d := read(); d.Running || status(d, "push-keys") != diagnostics.Pass {
		t.Fatalf("fixed keys: running %v, push-keys %q", d.Running, status(d, "push-keys"))
	}
	// The folder is fixed. Within five minutes the run's result stands...
	folderOpen.Store(false)
	now.Add(int64(diagnostics.StaleAfter/time.Second) - 1)
	if d := read(); d.Running || status(d, "database") != diagnostics.Warn {
		t.Fatalf("a fresh result was checked again: %+v", d)
	}
	// ...after them, reading checks again, and the warning is gone.
	now.Add(2)
	if d := read(); !d.Running || status(d, "database") != diagnostics.Warn {
		t.Fatalf("an old result: running %v, database %q (the old one is shown until the run ends)", d.Running, status(d, "database"))
	}
	admin.expectChange("diagnostics")
	if d := read(); d.Running || status(d, "database") != diagnostics.Pass || d.Last.At != now.Load() {
		t.Fatalf("after the new run: %+v", d)
	}
}

// A member's stream never hears of the server checks.
func TestDiagnosticsAreForAdminsOnly(t *testing.T) {
	hs := newHarness(t, withKeepalive(time.Hour))
	srv := hs.serve()
	hs.member("ann", auth.NewUser{})
	ann := hs.openEvents(srv, hs.session("ann"))
	ann.expect("hello", "{}")
	if rec := hs.api(http.MethodPost, "/api/v1/admin/diagnostics/run", "", hs.adminSession()); rec.Code != 200 {
		t.Fatalf("run: %d", rec.Code)
	}
	ann.noChange("diagnostics", 300*time.Millisecond)
}

// Changing the public address runs the checks again.
func TestAnAddressChangeRunsTheChecks(t *testing.T) {
	hs := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go hs.h.diagnostics.Schedule(ctx, time.Hour, time.Hour)
	if rec := hs.api(http.MethodPut, "/api/v1/setup/address", `{"base_url":"https://notify.example.com"}`, hs.adminSession()); rec.Code != 200 {
		t.Fatalf("address: %d %s", rec.Code, rec.Body)
	}
	for range 100 {
		if last, _ := hs.h.diagnostics.Last(ctx); last != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no run after the address changed")
}

// RC6: a change announced to its person and to the admins (deliveries,
// devices, tokens, sessions) reaches an admin's streams once, as an
// admin's, not a second time as the person's; a member hears their own as
// before, and a change for the person alone still reaches an admin.
func TestAnAdminHearsEachChangeOnce(t *testing.T) {
	clock := newSimClock(testNow)
	hs := newHarness(t, withKeepalive(time.Hour))
	hs.h.live.after = clock.after
	srv := hs.serve()
	ann, _ := hs.member("ann", auth.NewUser{})
	admin, member := listen(t, srv, hs.adminSession(), clock), listen(t, srv, hs.session("ann"), clock)
	round := 0
	step := func(change func()) {
		t.Helper()
		change()
		clock.advance(2 * liveWindow)
		hearAll(t, hs, &round, admin, member)
	}

	step(func() { hs.h.DeliveriesChanged(hs.admin.ID) }) // the admin's own device confirmed
	if a, m := admin.total("changed:deliveries"), member.total("changed:deliveries"); a != 1 || m != 0 {
		t.Fatalf("the admin's own deliveries: the admin heard %d, Ann %d; want 1 and 0", a, m)
	}
	step(func() { hs.h.DeliveriesChanged(ann.ID) })
	if a, m := admin.total("changed:deliveries"), member.total("changed:deliveries"); a != 2 || m != 1 {
		t.Fatalf("Ann's deliveries: the admin heard %d in all, Ann %d; want 2 and 1", a, m)
	}
	step(func() { hs.h.changed("quiet", toCaller, hs.admin.ID, "") }) // the admin's own quiet hours
	if a, m := admin.total("changed:quiet"), member.total("changed:quiet"); a != 1 || m != 0 {
		t.Fatalf("quiet hours: the admin heard %d, Ann %d; want 1 and 0", a, m)
	}
}
