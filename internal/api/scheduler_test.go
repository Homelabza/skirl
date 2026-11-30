// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
)

// clock is a time tests move by hand.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestScheduledDelivery(t *testing.T) {
	clk := &clock{t: testNow}
	hs := newHarness(t, withNow(clk.now))
	srv := hs.serve()
	hs.publish("later", "now", nil)
	admin := hs.adminSession()
	s := hs.openStream(srv, "/later/json")
	if s.json()["event"] != "open" {
		t.Fatal("no open")
	}

	m := hs.publish("later", "in half an hour", map[string]string{"X-Delay": "30m"})
	if m["time"] != float64(testNow.Add(30*time.Minute).Unix()) || m["expires"] != float64(testNow.Add(30*time.Minute+30*24*time.Hour).Unix()) {
		t.Fatalf("answer %v", m)
	}
	id := m["id"].(string)
	// Until due: no poll shows it, unless asked with scheduled=1 / sched=1.
	poll := func(q string) string { return hs.do(http.MethodGet, "/later/json?poll=1"+q, "", nil).Body.String() }
	if strings.Contains(poll(""), id) || !strings.Contains(poll("&scheduled=1"), id) || !strings.Contains(poll("&sched=1"), id) {
		t.Fatal("scheduled visibility in polls")
	}
	if r := hs.do(http.MethodGet, "/later/json?poll=1", "", map[string]string{"X-Scheduled": "1"}); !strings.Contains(r.Body.String(), id) {
		t.Fatal("X-Scheduled header")
	}
	// Nor the inbox, its counts, or the message itself.
	if strings.Contains(hs.api(http.MethodGet, "/api/v1/messages", "", admin).Body.String(), id) {
		t.Fatal("in the inbox before due")
	}
	if topic := decode(t, hs.api(http.MethodGet, "/api/v1/topics/later", "", admin).Body.Bytes()); topic["unread"] != float64(1) {
		t.Fatalf("unread before due %v", topic["unread"])
	}
	if r := hs.api(http.MethodGet, "/api/v1/messages/"+id, "", admin); r.Code == 200 {
		t.Fatal("readable before due")
	}
	if n := hs.h.DeliverDue(t.Context()); n != 0 {
		t.Fatalf("delivered %d early", n)
	}

	// Due: delivered, once, to the open stream and the inbox, unread.
	clk.add(30 * time.Minute)
	if n := hs.h.DeliverDue(t.Context()); n != 1 {
		t.Fatalf("delivered %d", n)
	}
	if got := s.json(); got["id"] != id || got["time"] != float64(clk.now().Unix()) {
		t.Fatalf("stream %v", got)
	}
	if n := hs.h.DeliverDue(t.Context()); n != 0 {
		t.Fatal("delivered twice")
	}
	if !strings.Contains(poll(""), id) {
		t.Fatal("not in a poll once due")
	}
	if topic := decode(t, hs.api(http.MethodGet, "/api/v1/topics/later", "", admin).Body.Bytes()); topic["unread"] != float64(2) {
		t.Fatalf("unread after delivery %v", topic["unread"])
	}
}

// Read before delivery does not make it read: it arrives as new.
func TestScheduledArrivesUnreadAfterMarkAll(t *testing.T) {
	clk := &clock{t: testNow}
	hs := newHarness(t, withNow(clk.now))
	admin := hs.adminSession()
	hs.publish("t", "first", nil)
	hs.publish("t", "later", map[string]string{"In": "1h"})
	last := hs.publish("t", "second", nil)
	body := decode(t, hs.api(http.MethodGet, "/api/v1/messages?topic=t", "", admin).Body.Bytes())
	seq := body["messages"].([]any)[0].(map[string]any)["seq"].(float64)
	if r := hs.api(http.MethodPost, "/api/v1/messages/read-all", `{"topic":"t","through":`+num(int64(seq))+`}`, admin); r.Code != 204 {
		t.Fatalf("read all: %d", r.Code)
	}
	_ = last
	clk.add(time.Hour)
	hs.h.DeliverDue(t.Context())
	if topic := decode(t, hs.api(http.MethodGet, "/api/v1/topics/t", "", admin).Body.Bytes()); topic["unread"] != float64(1) {
		t.Fatalf("unread %v", topic["unread"])
	}
}

// A message scheduled before a restart goes out after it, once: another
// handler on the same database (a restarted server) delivers it, and the
// first finds nothing left.
func TestScheduledSurvivesRestart(t *testing.T) {
	clk := &clock{t: testNow}
	hs := newHarness(t, withNow(clk.now))
	m := hs.publish("t", "across a restart", map[string]string{"X-Delay": "1h"})
	clk.add(2 * time.Hour) // down while it came due
	restarted := New(Config{Store: hs.store, Hub: hub.New(0), WorkspaceID: hs.ws, Now: clk.now, Log: hs.h.log, Web: http.NotFoundHandler()})
	if n := restarted.DeliverDue(t.Context()); n != 1 {
		t.Fatalf("after the restart: %d", n)
	}
	if n := hs.h.DeliverDue(t.Context()); n != 0 {
		t.Fatalf("delivered twice: %d", n)
	}
	r := hs.do(http.MethodGet, "/t/json?poll=1", "", nil)
	if strings.Count(r.Body.String(), m["id"].(string)) != 1 {
		t.Fatalf("poll %s", r.Body)
	}
}

func TestDelayErrors(t *testing.T) {
	hs := newHarness(t)
	for _, c := range []struct {
		h      map[string]string
		status int
		code   int
	}{
		{map[string]string{"X-Delay": "9s"}, 400, 40005},
		{map[string]string{"Delay": "73h"}, 400, 40006},
		{map[string]string{"At": "whenever"}, 400, 40004},
		{map[string]string{"In": "30m", "Cache": "no"}, 400, 40002},
		{map[string]string{"X-Delay": "tomorrow, 3pm", "X-Timezone": "Mars/Olympus"}, 400, 40059},
	} {
		assertError(t, hs.do(http.MethodPost, "/t", "x", c.h), c.status, c.code)
	}
	// A bad time zone without a delay is ignored, as in ntfy.
	if r := hs.do(http.MethodPost, "/t", "x", map[string]string{"Timezone": "Mars/Olympus"}); r.Code != 200 {
		t.Fatalf("tz alone: %d", r.Code)
	}
	assertError(t, hs.do(http.MethodPost, "/", `{"topic":"t","message":"j","delay":"1h","timezone":"Mars/X"}`, nil), 400, 40059)
	// An upload with a bad delay stores nothing.
	assertError(t, hs.do(http.MethodPut, "/t", pngHead, map[string]string{"Filename": "a.png", "X-Delay": "1s"}), 400, 40005)
	if r := hs.do(http.MethodPut, "/t", pngHead, map[string]string{"Filename": "a.png", "X-Delay": "1h"}); r.Code != 200 {
		t.Fatalf("upload later: %d", r.Code)
	}
	_ = io.Discard
}

func TestScheduledInTheWebApp(t *testing.T) {
	clk := &clock{t: testNow}
	hs := newHarness(t, withNow(clk.now))
	admin := hs.adminSession()
	due := testNow.Add(2 * time.Hour).Unix()
	rec := hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"plans","message":"Send later","delay":"`+num(due)+`"}`, admin)
	if rec.Code != 200 || decode(t, rec.Body.Bytes())["time"] != float64(due) {
		t.Fatalf("compose later: %d %s", rec.Code, rec.Body)
	}
	id := decode(t, rec.Body.Bytes())["id"].(string)
	list := decode(t, hs.api(http.MethodGet, "/api/v1/topics/plans/scheduled", "", admin).Body.Bytes())["messages"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != id {
		t.Fatalf("scheduled %v", list)
	}
	// Only those who may send see and cancel them.
	u, _ := hs.member("reader", auth.NewUser{NoTopicCreation: true})
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "plans").ID, u.ID, store.Grant{CanRead: true})
	assertError(t, hs.api(http.MethodGet, "/api/v1/topics/plans/scheduled", "", hs.session("reader")), 403, 40301)
	assertError(t, hs.api(http.MethodDelete, "/api/v1/topics/plans/scheduled/"+id, "", hs.session("reader")), 403, 40301)
	if r := hs.api(http.MethodDelete, "/api/v1/topics/plans/scheduled/"+id, "", admin); r.Code != 204 {
		t.Fatalf("cancel: %d", r.Code)
	}
	assertError(t, hs.api(http.MethodDelete, "/api/v1/topics/plans/scheduled/"+id, "", admin), 404, 40490)
	clk.add(3 * time.Hour)
	if n := hs.h.DeliverDue(t.Context()); n != 0 {
		t.Fatalf("a cancelled message went out: %d", n)
	}
	// Too soon from the web app too.
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"plans","message":"x","delay":"`+num(clk.now().Unix()+5)+`"}`, admin), 400, 40005)
}
