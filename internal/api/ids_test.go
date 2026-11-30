// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// An id is never used twice, and a delete ends what it held (docs/specs/T4.md, item 1).

// openRaw opens an ntfy-compatible stream with header, reads its first
// line (the open event) and collects the rest until it ends.
func openRaw(t *testing.T, srv *httptest.Server, path string, header map[string]string) <-chan string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d", path, resp.StatusCode)
	}
	r := bufio.NewReader(resp.Body)
	if _, err := r.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	rest := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		rest <- string(b)
	}()
	return rest
}

// openWS opens a WebSocket subscription, reads the open event and collects
// what follows until it closes.
func openWS(t *testing.T, srv *httptest.Server, path string, header map[string]string) <-chan string {
	t.Helper()
	h := http.Header{}
	for k, v := range header {
		h.Set(k, v)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+path, &websocket.DialOptions{HTTPHeader: h})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	rest := make(chan string, 1)
	go func() {
		var b strings.Builder
		for {
			_, m, err := conn.Read(ctx)
			if err != nil {
				rest <- b.String()
				return
			}
			b.Write(m)
		}
	}()
	return rest
}

// Deleting a person ends every stream they have open at once (the
// keepalive, when access is checked again, is 45 seconds away here), and
// nothing sent after the delete reaches them.
func TestDeletingAPersonEndsTheirStreamsAtOnce(t *testing.T) {
	hs := newHarness(t)
	srv := hs.serve()
	ctx := context.Background()
	ben, tok := hs.member("ben", auth.NewUser{})
	hs.publish("ids", "before", nil)
	if err := hs.store.SetGrant(ctx, mustTopic(t, hs, "ids").ID, ben.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	streams := map[string]<-chan string{
		"json with his token":    openRaw(t, srv, "/ids/json", bearer(tok)),
		"sse with his password":  openRaw(t, srv, "/ids/sse", basicAuth("ben", "ben-password")),
		"websocket with a token": openWS(t, srv, "/ids/ws", bearer(tok)),
	}
	app := hs.openEvents(srv, hs.session("ben"))
	app.expect(eventHello, "")

	if rec := hs.api(http.MethodDelete, "/api/v1/users/"+itoa(ben.ID), "", hs.adminSession()); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	hs.publish("ids", "after the delete", nil)
	for name, rest := range streams {
		select {
		case got := <-rest:
			if strings.Contains(got, "after the delete") {
				t.Errorf("%s received a message sent after the delete: %s", name, got)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("%s still open after the delete", name)
		}
	}
	deadline := time.After(2 * time.Second)
	for ended := false; !ended; {
		select {
		case r := <-app.ch:
			if r.err != nil {
				ended = true
			} else if strings.Contains(r.data, "after the delete") {
				t.Errorf("the app's stream received a message sent after the delete: %s %s", r.event, r.data)
			}
		case <-deadline:
			t.Fatal("the app's event stream still open after the delete")
		}
	}
}

// A person added after another was deleted gets a new id, and nothing of
// the deleted person's: a tab still showing them acts on nobody, and their
// grants, sessions, tokens, devices and rate-limit state stay gone.
func TestAPersonAddedAfterADeleteGetsANewID(t *testing.T) {
	lim := ratelimit.DefaultConfig()
	lim.Authenticated.TopicBurst, lim.Authenticated.TopicEvery = 1, time.Hour
	hs := newHarness(t, withLimits(lim))
	ctx := context.Background()
	admin := hs.adminSession()
	ben, benTok := hs.member("ben", auth.NewUser{})
	benSession := hs.session("ben")
	hs.publish("bens", "his one new topic this hour", bearer(benTok))
	hs.publish("alerts", "x", nil)
	alerts := mustTopic(t, hs, "alerts")
	if err := hs.store.SetGrant(ctx, alerts.ID, ben.ID, store.Grant{CanRead: true, CanPublish: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := hs.store.RegisterDevice(ctx, &store.Device{WorkspaceID: hs.ws, UserID: ben.ID, Origin: "https://notify.example.com",
		Endpoint: "https://push.example.invalid/ben", P256dh: "p", Auth: "a", CreatedAt: 1, LastSeenAt: 1}, 0); err != nil {
		t.Fatal(err)
	}
	if rec := hs.api(http.MethodDelete, "/api/v1/users/"+itoa(ben.ID), "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}

	cy, cyTok := hs.member("cy", auth.NewUser{})
	if cy.ID <= ben.ID {
		t.Errorf("cy got id %d; ben, deleted, had %d", cy.ID, ben.ID)
	}
	// Ben's limit on new topics was spent; cy's is cy's own.
	if rec := hs.do(http.MethodPost, "/cys", "first", bearer(cyTok)); rec.Code != http.StatusOK {
		t.Errorf("cy's first new topic: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.do(http.MethodGet, "/alerts/json?poll=1", "", bearer(cyTok)), 403, 40301)
	tokens, _ := hs.store.ListTokens(ctx, hs.ws, cy.ID)
	devices, _ := hs.store.ListDevices(ctx, hs.ws, cy.ID)
	subs, _ := hs.store.Subscriptions(ctx, hs.ws, cy.ID)
	if len(tokens) != 1 || len(devices) != 0 || len(subs) != 1 || subs[0].Name != "cys" {
		t.Errorf("cy has %d tokens, %d devices, subscriptions %+v; want their own token and topic only", len(tokens), len(devices), subs)
	}
	// What ben held signs in as nobody.
	assertError(t, hs.do(http.MethodGet, "/alerts/json?poll=1", "", bearer(benTok)), 401, 40101)
	if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", benSession); rec.Code != http.StatusUnauthorized {
		t.Errorf("ben's session: %d", rec.Code)
	}
	// A tab still showing ben acts on nobody.
	old := "/api/v1/users/" + itoa(ben.ID)
	for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
		body := ""
		if method == http.MethodPatch {
			body = `{"display_name":"Ben"}`
		}
		if rec := hs.api(method, old, body, admin); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s (a tab still showing ben): %d %s", method, old, rec.Code, rec.Body)
		}
	}
	if u, err := hs.store.UserByID(ctx, hs.ws, cy.ID); err != nil || u.DisplayName != "" || u.Username != "cy" {
		t.Errorf("cy after the stale tab: %+v %v", u, err)
	}
}

// A topic deleted and made again, under its name or another, inherits
// nothing: grants, mutes, read state, captures, sequences, scheduled
// messages, scoped tokens or delivery rows.
func TestATopicMadeAgainInheritsNothing(t *testing.T) {
	hs := newHarness(t)
	ctx := context.Background()
	admin := hs.adminSession()
	ben, _ := hs.member("ben", auth.NewUser{})
	hs.publish("reborn", "one", nil)
	hs.publish("reborn/deploy-1", "deploying", nil)
	hs.publish("reborn", "later", map[string]string{"X-Delay": "1h"})
	old := mustTopic(t, hs, "reborn")
	if err := hs.store.SetGrant(ctx, old.ID, ben.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	if err := hs.store.SetSubscriptionPush(ctx, ben.ID, old.ID, store.MutedForever, 4); err != nil {
		t.Fatal(err)
	}
	scoped, _, err := hs.h.auth.CreateToken(ctx, auth.NewToken{UserID: ben.ID, Name: "reborn only", Topic: "reborn", Read: true})
	if err != nil {
		t.Fatal(err)
	}
	if rec := hs.api(http.MethodPost, "/api/v1/topics/reborn/capture", "", admin); rec.Code != http.StatusOK {
		t.Fatalf("capture: %d %s", rec.Code, rec.Body)
	}
	hs.publish("reborn", `{"job":"nightly"}`, nil)
	now := testNow.Unix()
	// All of it is there before the delete.
	_, caught, _ := hs.store.Capture(ctx, old.ID)
	waiting, _ := hs.store.ScheduledInTopic(ctx, hs.ws, old.ID)
	versions, _ := hs.store.SequenceVersions(ctx, old.ID, "deploy-1", now)
	subs, _ := hs.store.Subscriptions(ctx, hs.ws, ben.ID)
	if len(caught) != 1 || !hs.h.isListening(ctx, old.ID, now) || len(waiting) != 1 || len(versions) != 1 || len(subs) != 1 {
		t.Fatalf("before: %d caught, %d waiting, %d versions, subscriptions %+v", len(caught), len(waiting), len(versions), subs)
	}
	if rec := hs.api(http.MethodDelete, "/api/v1/topics/reborn", "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}

	hs.publish("another", "new", nil) // a topic made next, under another name
	hs.publish("reborn", "new", nil)  // and the same name again
	for _, name := range []string{"another", "reborn"} {
		tp := mustTopic(t, hs, name)
		if tp.ID <= old.ID {
			t.Errorf("%s got id %d; the deleted topic had %d", name, tp.ID, old.ID)
		}
		if _, g, err := hs.store.TopicForUser(ctx, hs.ws, name, ben.ID); err != nil || g.CanRead {
			t.Errorf("%s: ben's grant %+v %v", name, g, err)
		}
		if hs.h.isListening(ctx, tp.ID, now) {
			t.Errorf("%s listens for webhook bodies", name)
		}
		until, bodies, err := hs.store.Capture(ctx, tp.ID)
		if err != nil || until != 0 || len(bodies) != 0 {
			t.Errorf("%s: capture until %d with %d bodies (%v)", name, until, len(bodies), err)
		}
		if ms, _ := hs.store.ScheduledInTopic(ctx, hs.ws, tp.ID); len(ms) != 0 {
			t.Errorf("%s: %d scheduled messages", name, len(ms))
		}
		if vs, _ := hs.store.SequenceVersions(ctx, tp.ID, "deploy-1", now); len(vs) != 0 {
			t.Errorf("%s: %d versions of deploy-1", name, len(vs))
		}
		if n, _ := hs.store.CountMessages(ctx, tp.ID); n != 1 {
			t.Errorf("%s: %d messages, want its own one", name, n)
		}
	}
	if subs, _ := hs.store.Subscriptions(ctx, hs.ws, ben.ID); len(subs) != 0 {
		t.Errorf("ben's subscriptions (mute, read state): %+v", subs)
	}
	if n := hs.rows("deliveries"); n != 0 {
		t.Errorf("%d delivery rows", n)
	}
	assertError(t, hs.do(http.MethodGet, "/reborn/json?poll=1", "", bearer(scoped)), 401, 40101)
}

// Deleting the newest message stores a message_delete event, as ntfy does.
// Before T4 the event got the deleted message's seq back, and a stream that
// had asked for what it missed (ntfy's apps reconnect with since=<the last
// id they saw>) took it for one its replay covered: the app was never told.
func TestDeletingTheNewestMessageReachesStreamsThatAskedForHistory(t *testing.T) {
	hs := newHarness(t)
	srv := hs.serve()
	hs.publish("gone", "first", nil)
	id := hs.publish("gone", "to be deleted", nil)["id"].(string)
	s := hs.openStream(srv, "/gone/json?since="+id)
	if s.json()["event"] != "open" {
		t.Fatal("no open")
	}
	if rec := hs.do(http.MethodDelete, "/gone/"+id, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if got := s.json(); got["event"] != store.EventDelete || got["sequence_id"] != id {
		t.Fatalf("stream got %v", got)
	}
}

// A stream that asks for what it missed (since=all, or since the last
// message it saw, as ntfy's apps reconnect) and opened while a message was
// scheduled receives it when it comes due. Before T4 the message, the
// newest row, got its own seq back and the stream took it for one the
// replay had covered.
func TestAStreamOpenedWhileAMessageWaitsReceivesItWhenDue(t *testing.T) {
	clk := &clock{t: testNow}
	hs := newHarness(t, withNow(clk.now))
	srv := hs.serve()
	id := hs.publish("later", "in an hour", map[string]string{"X-Delay": "1h"})["id"].(string)
	s := hs.openStream(srv, "/later/json?since=all")
	if s.json()["event"] != "open" {
		t.Fatal("no open")
	}
	clk.add(time.Hour)
	if n := hs.h.DeliverDue(t.Context()); n != 1 {
		t.Fatalf("delivered %d", n)
	}
	if got := s.json(); got["id"] != id {
		t.Fatalf("stream got %v", got)
	}
}
