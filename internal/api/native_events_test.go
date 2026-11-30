// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// sse reads Server-Sent Events from /api/v1/events.
type sse struct {
	t    *testing.T
	resp *http.Response
	r    *bufio.Reader
	ch   chan sseRecord
	// changes gets the "changed" events (live.go), kept apart so the tests
	// of the other events read them in order.
	changes chan sseRecord
}

type sseRecord struct {
	event, data string
	err         error
}

func (hs *harness) openEvents(srv *httptest.Server, sess map[string]string) *sse {
	t := hs.t
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	req.Header.Set("Cookie", sess["Cookie"])
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events: %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream; charset=utf-8" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers %v", resp.Header)
	}
	s := &sse{t: t, resp: resp, r: bufio.NewReader(resp.Body), ch: make(chan sseRecord, 64), changes: make(chan sseRecord, 256)}
	go s.pump()
	return s
}

// pump parses records (comments are skipped, a retry-only block too).
func (s *sse) pump() {
	var rec sseRecord
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			s.ch <- sseRecord{err: err}
			return
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case line == "":
			switch {
			case rec.event == eventChanged:
				s.changes <- rec
			case rec.event != "" || rec.data != "":
				s.ch <- rec
			}
			rec = sseRecord{}
		case strings.HasPrefix(line, "event: "):
			rec.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			rec.data = strings.TrimPrefix(line, "data: ")
		}
	}
}

func (s *sse) next() sseRecord {
	s.t.Helper()
	select {
	case r := <-s.ch:
		if r.err != nil {
			s.t.Fatalf("stream ended: %v", r.err)
		}
		return r
	case <-time.After(3 * time.Second):
		s.t.Fatal("no event")
		return sseRecord{}
	}
}

func (s *sse) expect(event, dataContains string) {
	s.t.Helper()
	r := s.next()
	if r.event != event || !strings.Contains(r.data, dataContains) {
		s.t.Fatalf("got %s %s, want %s containing %s", r.event, r.data, event, dataContains)
	}
}

// expectChange waits for a "changed" event saying what, skipping others.
func (s *sse) expectChange(what string) sseRecord {
	s.t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case r := <-s.changes:
			if strings.Contains(r.data, `"what":"`+what+`"`) {
				return r
			}
		case <-deadline:
			s.t.Fatalf("no changed event for %s", what)
			return sseRecord{}
		}
	}
}

// noChange reports a "changed" event saying what within d.
func (s *sse) noChange(what string, d time.Duration) {
	s.t.Helper()
	deadline := time.After(d)
	for {
		select {
		case r := <-s.changes:
			if strings.Contains(r.data, `"what":"`+what+`"`) {
				s.t.Fatalf("unexpected changed event %s", r.data)
			}
		case <-deadline:
			return
		}
	}
}

// ends reports whether the stream ends within d. last is the last event
// before the end.
func (s *sse) ends(d time.Duration) (ended bool, last string) {
	s.t.Helper()
	deadline := time.After(d)
	for {
		select {
		case r := <-s.ch:
			if r.err != nil {
				return errors.Is(r.err, io.EOF) || errors.Is(r.err, io.ErrUnexpectedEOF), last
			}
			last = r.event
		case <-deadline:
			return false, last
		}
	}
}

func TestEventStream(t *testing.T) {
	hs := newHarness(t, withKeepalive(time.Hour))
	srv := hs.serve()
	_, annTok := hs.member("ann", auth.NewUser{})
	hs.publish("mine", "first", bearer(annTok))
	hs.publish("other", "not hers", nil)
	hs.setVisibility("other", store.VisibilityPublicRead)
	annS := hs.session("ann")
	one, two := hs.openEvents(srv, annS), hs.openEvents(srv, hs.session("ann"))
	one.expect("hello", "{}")
	two.expect("hello", "{}")

	// A new message in a subscribed topic, in the inbox shape.
	hs.publish("mine", "second", bearer(annTok))
	one.expect("message", `"message":"second"`)
	r := two.next()
	if r.event != "message" || !strings.Contains(r.data, `"read":false`) || !strings.Contains(r.data, `"seq":`) {
		t.Fatalf("message event %v", r)
	}
	// Not subscribed, or Cache: no (not stored): nothing.
	hs.publish("other", "public but not subscribed", nil)
	hs.publish("mine", "not stored", map[string]string{"Cache": "no", "Authorization": "Bearer " + annTok})

	// Read changes go to every stream of the user, the changer's included.
	id, seq := hs.idOf(annS, "second")
	_ = hs.api(http.MethodPost, "/api/v1/messages/"+id+"/read", "", annS)
	one.expect("read", `{"id":"`+id+`","read":true}`)
	two.expect("read", `"read":true`)
	_ = hs.api(http.MethodPost, "/api/v1/messages/"+id+"/unread", "", annS)
	one.expect("read", `"read":false`)
	two.expect("read", `"read":false`)
	_ = hs.api(http.MethodPost, "/api/v1/messages/read-all", `{"through":`+itoa(seq)+`}`, annS)
	one.expect("read", `{"through":`+itoa(seq)+`}`)
	two.expect("read", `"through"`)
	_ = hs.api(http.MethodPost, "/api/v1/messages/read-all", `{"topic":"MINE","through":`+itoa(seq)+`}`, annS)
	one.expect("read", `{"topic":"mine","through":`+itoa(seq)+`}`)
	two.expect("read", `"topic":"mine"`)

	// Subscribing changes the topic set: the client is told to reconnect.
	_ = hs.api(http.MethodPut, "/api/v1/topics/other/subscription", "", annS)
	one.expect("topics", "{}")
	two.expect("topics", "{}")
	// So is a grant, and a visibility change (everyone's).
	admin := hs.adminSession()
	hs.publish("ops", "x", nil)
	_ = hs.api(http.MethodPut, "/api/v1/topics/ops/access/ann", `{"can_read":true}`, admin)
	one.expect("topics", "{}")
	two.expect("topics", "{}")
	_ = hs.api(http.MethodPatch, "/api/v1/topics/ops", `{"visibility":"public"}`, admin)
	one.expect("topics", "{}")
	two.expect("topics", "{}")

	// Session only; anonymous is 401.
	assertError(t, hs.api(http.MethodGet, "/api/v1/events", "", bearer(annTok)), 403, 40301)
	assertError(t, hs.api(http.MethodGet, "/api/v1/events", "", nil), 401, 40101)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// At every keepalive the session and every topic are checked again, as on
// the ntfy streams: losing a topic (here behind the server's back, as the
// CLI does it) or the session ends the stream.
func TestEventStreamEndsWhenAccessEnds(t *testing.T) {
	hs := newHarness(t, withKeepalive(40*time.Millisecond))
	srv := hs.serve()
	ctx := context.Background()
	ann, annTok := hs.member("ann", auth.NewUser{})
	hs.publish("ops", "x", nil)
	topic := mustTopic(t, hs, "ops")
	if err := hs.store.SetGrant(ctx, topic.ID, ann.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	hs.publish("mine", "y", bearer(annTok))

	annS := hs.session("ann")
	s := hs.openEvents(srv, annS)
	s.expect("hello", "{}")
	if ended, _ := s.ends(200 * time.Millisecond); ended {
		t.Fatal("ended although nothing changed")
	}
	if err := hs.store.DeleteGrant(ctx, topic.ID, ann.ID); err != nil {
		t.Fatal(err)
	}
	// It ends, and says "topics" first so the client refetches at once.
	if ended, last := s.ends(2 * time.Second); !ended || last != "topics" {
		t.Fatalf("after the grant was removed: ended %v, last event %q", ended, last)
	}

	// Reconnecting gives a stream without that topic; it lasts.
	s = hs.openEvents(srv, annS)
	s.expect("hello", "{}")
	if ended, _ := s.ends(200 * time.Millisecond); ended {
		t.Fatal("the new stream ended")
	}
	// Signing out ends it.
	if rec := hs.api(http.MethodPost, "/api/v1/auth/logout", "", annS); rec.Code != 204 {
		t.Fatalf("logout %d", rec.Code)
	}
	if ended, last := s.ends(2 * time.Second); !ended || last != "topics" {
		t.Fatalf("after sign-out: ended %v, last event %q", ended, last)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/events", "", annS), 401, 40101)
}

// An event stream is an open subscription for the rate limiter.
func TestEventStreamCountsAsSubscription(t *testing.T) {
	lim := noLimits()
	lim.Disabled = false
	lim.Authenticated = ratelimit.Class{RequestBurst: 1000, RequestEvery: time.Millisecond, Subscriptions: 1, TopicBurst: 10, TopicEvery: time.Second}
	hs := newHarness(t, withLimits(lim))
	srv := hs.serve()
	hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	s := hs.openEvents(srv, annS)
	s.expect("hello", "{}")
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	req.Header.Set("Cookie", annS["Cookie"])
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second stream: %d", resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "42903") {
		t.Fatalf("body %s", b)
	}
}
