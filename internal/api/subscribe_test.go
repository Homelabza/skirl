// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
)

// stream opens a live subscription on a real server and returns a reader
// over its body.
type stream struct {
	t    *testing.T
	resp *http.Response
	r    *bufio.Reader
}

func (hs *harness) openStream(srv *httptest.Server, path string) *stream {
	t := hs.t
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	hs.authorize(req, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return &stream{t: t, resp: resp, r: bufio.NewReader(resp.Body)}
}

func (s *stream) line() string {
	s.t.Helper()
	type res struct {
		l   string
		err error
	}
	c := make(chan res, 1)
	go func() {
		l, err := s.r.ReadString('\n')
		c <- res{l, err}
	}()
	select {
	case r := <-c:
		if r.err != nil {
			s.t.Fatalf("read: %v (got %q)", r.err, r.l)
		}
		return r.l
	case <-time.After(3 * time.Second):
		s.t.Fatal("timed out waiting for a line")
		return ""
	}
}

func (s *stream) json() map[string]any { return decode(s.t, []byte(s.line())) }

func TestJSONStream(t *testing.T) {
	hs := newHarness(t, withKeepalive(150*time.Millisecond))
	srv := hs.serve()

	s := hs.openStream(srv, "/mytopic/json")
	if ct := s.resp.Header.Get("Content-Type"); ct != "application/x-ndjson; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if s.resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Error("X-Accel-Buffering: no missing")
	}
	open := s.json()
	if open["event"] != "open" || open["topic"] != "mytopic" || len(open["id"].(string)) != 12 {
		t.Fatalf("open %v", open)
	}
	if _, ok := open["expires"]; ok {
		t.Error("open event has expires")
	}
	hs.publish("mytopic", "Disk full", nil)
	if m := s.json(); m["event"] != "message" || m["message"] != "Disk full" || m["topic"] != "mytopic" {
		t.Fatalf("message %v", m)
	}
	if k := s.json(); k["event"] != "keepalive" || k["topic"] != "mytopic" {
		t.Fatalf("keepalive %v", k)
	}
}

func TestSSEAndRawFraming(t *testing.T) {
	hs := newHarness(t)
	srv := hs.serve()

	sse := hs.openStream(srv, "/t/sse")
	raw := hs.openStream(srv, "/t/raw")
	if sse.resp.Header.Get("Content-Type") != "text/event-stream; charset=utf-8" ||
		raw.resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("content types %q %q", sse.resp.Header.Get("Content-Type"), raw.resp.Header.Get("Content-Type"))
	}
	if l := sse.line(); l != "event: open\n" {
		t.Fatalf("sse first line %q", l)
	}
	if l := sse.line(); !strings.HasPrefix(l, `data: {"id":"`) || !strings.Contains(l, `"event":"open"`) {
		t.Fatalf("sse open data %q", l)
	}
	if l := sse.line(); l != "\n" {
		t.Fatalf("sse record separator %q", l)
	}
	if l := raw.line(); l != "\n" {
		t.Fatalf("raw open line %q, want an empty line", l)
	}

	hs.publish("t", "line1\nline2", nil)
	if l := sse.line(); !strings.HasPrefix(l, `data: {"id":"`) || !strings.Contains(l, `"message":"line1\nline2"`) {
		t.Fatalf("sse message %q (message events have no event: line)", l)
	}
	if l := raw.line(); l != "line1 line2\n" {
		t.Fatalf("raw message %q", l)
	}
}

func TestPoll(t *testing.T) {
	hs := newHarness(t)
	first := hs.publish("t", "one", map[string]string{"Title": "Hi", "Tags": "warning,Skull", "Priority": "high"})
	hs.publish("t", "two", nil)
	hs.publish("other", "elsewhere", nil)

	get := func(q string) []map[string]any {
		rec := hs.do(http.MethodGet, "/t/json?"+q, "", nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", q, rec.Code, rec.Body)
		}
		return lines(t, rec.Body.String())
	}
	msgs := func(q string) string {
		var out []string
		for _, m := range get(q) {
			out = append(out, m["message"].(string))
		}
		return strings.Join(out, ",")
	}

	if got := get("poll=1"); len(got) != 2 || got[0]["event"] != "message" {
		t.Fatalf("poll returned %v (no open event, all messages)", got)
	}
	for q, want := range map[string]string{
		"poll=1&since=all":                   "one,two",
		"poll=true&since=latest":             "two",
		"po=1&since=" + first["id"].(string): "two",
		"poll=1&since=zzzzzzzzzzzz":          "one,two",
		"poll=1&since=1795000000":            "one,two",
		"poll=1&since=1795000001":            "",
		"poll=1&since=10m":                   "one,two",
		"poll=1&message=one":                 "one",
		"poll=1&message=ONE":                 "", // values match exactly
		"poll=1&title=Hi":                    "one",
		"poll=1&title=hi":                    "",
		"poll=1&t=Hi&m=one":                  "one",
		"poll=1&tags=Skull,warning":          "one",
		"poll=1&tags=skull":                  "",
		"poll=1&tags=Skull,nope":             "",
		"poll=1&priority=high,urgent":        "one",
		"poll=1&p=3":                         "two",
		"poll=1&id=" + first["id"].(string):  "one",
		"poll=1&scheduled=1":                 "one,two",
	} {
		if got := msgs(q); got != want {
			t.Errorf("%s: got %q, want %q", q, got, want)
		}
	}
	rec := hs.do(http.MethodGet, "/t/json", "", map[string]string{"X-Poll": "1", "X-Since": "latest"})
	if got := lines(t, rec.Body.String()); len(got) != 1 || got[0]["message"] != "two" {
		t.Errorf("parameters as headers: %v", got)
	}
}

func TestMultiTopicAndSpelling(t *testing.T) {
	hs := newHarness(t)
	hs.publish("alerts", "a", nil)
	hs.publish("backup", "b", nil)
	rec := hs.do(http.MethodGet, "/ALERTS,backup,alerts/json?poll=1", "", nil)
	got := lines(t, rec.Body.String())
	if len(got) != 2 || got[0]["topic"] != "ALERTS" || got[1]["topic"] != "backup" {
		t.Fatalf("got %v; want both topics, alerts shown as the subscriber spelled it", got)
	}

	srv := hs.serve()
	s := hs.openStream(srv, "/Alerts,Alerts,backup/json")
	if open := s.json(); open["topic"] != "Alerts,Alerts,backup" {
		t.Errorf("open topic %v, want the list as requested", open["topic"])
	}
	hs.publish("alerts", "live", nil)
	if m := s.json(); m["topic"] != "Alerts" || m["message"] != "live" {
		t.Fatalf("live %v", m)
	}
}

func TestSubscribeErrors(t *testing.T) {
	hs := newHarness(t)
	many := make([]string, 151)
	for i := range many {
		many[i] = "t" + strings.Repeat("x", i%5) + string(rune('a'+i%26)) + itoa36(i)
	}
	for _, c := range []struct {
		target       string
		status, code int
	}{
		{"/a.b/json", 400, 40009},
		{"/ok,a.b/json", 400, 40009},
		{"/ok,,b/json", 400, 40009},
		{"/api/json", 400, 40010},
		{"/inbox/json", 400, 40010},
		{"/help/sse", 400, 40010},
		{"/ok,connect/json", 400, 40010},
		{"/" + strings.Join(many, ",") + "/json", 400, 40061},
		{"/t/json?since=banana", 400, 40008},
		{"/t/json?since=1d", 400, 40008},
		{"/t/json?p=0", 400, 40007},
		{"/t/ws", 400, 40016},
	} {
		assertError(t, hs.do(http.MethodGet, c.target, "", nil), c.status, c.code)
	}
	ok := hs.do(http.MethodGet, "/"+strings.Join(many[:150], ",")+"/json?poll=1", "", nil)
	if ok.Code != 200 {
		t.Fatalf("150 topics refused: %d %s", ok.Code, ok.Body)
	}
}

func itoa36(i int) string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	if i < 36 {
		return digits[i : i+1]
	}
	return itoa36(i/36) + digits[i%36:i%36+1]
}

// A message stored after the hub registration but before the replay plan
// reaches the subscriber twice, by replay and live; it must be sent once.
func TestRunDeduplicatesReplayAndLive(t *testing.T) {
	hs := newHarness(t)
	ctx := context.Background()
	topic, _, err := hs.store.CreateTopic(ctx, store.Topic{WorkspaceID: hs.ws, Name: "t", CreatedAt: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	key := hub.KeyFor(hs.ws, "t")
	live := hs.hub.Subscribe(key)
	defer live.Close()
	stored := func(id, body string) {
		m := &store.Message{ID: id, WorkspaceID: hs.ws, TopicID: topic.ID, Time: testNow.Unix(),
			Expires: testNow.Unix() + 3600, Body: body}
		if err := hs.store.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		hs.hub.Publish(key, m)
	}
	stored("m1aaaaaaaaaa", "one") // before the plan: replayed, and also queued live
	plan, err := hs.store.PlanReplay(ctx, store.MessageQuery{TopicIDs: []int64{topic.ID},
		Since: store.Since{Kind: store.SinceAll}, Now: testNow.Unix()})
	if err != nil {
		t.Fatal(err)
	}
	stored("m2aaaaaaaaaa", "two")                                                             // after the plan: live only
	hs.hub.Publish(key, &store.Message{ID: "m3aaaaaaaaaa", TopicID: topic.ID, Body: "three"}) // Cache: no, no Seq

	runCtx, cancel := context.WithCancel(ctx)
	var got []string
	s := &subscription{requested: "t", display: map[string]string{"t": "t"}, plan: plan, live: live}
	_ = hs.h.run(runCtx, s, func(m *wireMessage) error {
		got = append(got, m.Event+":"+m.Message)
		if len(got) == 4 {
			cancel()
		}
		return nil
	})
	if strings.Join(got, ",") != "open:,message:one,message:two,message:three" {
		t.Fatalf("got %v", got)
	}
}

// truncatingStore reports every replay as truncated.
type truncatingStore struct{ mockStore }

func (*truncatingStore) PlanReplay(_ context.Context, q store.MessageQuery) (*store.ReplayPlan, error) {
	return &store.ReplayPlan{Query: q, Truncated: true}, nil
}

func (*truncatingStore) Replay(context.Context, *store.ReplayPlan, func(*store.Message) error) error {
	return nil
}

func TestTruncatedReplayHeader(t *testing.T) {
	rec := newHarness(t, withStore(&truncatingStore{})).do(http.MethodGet, "/t/json?poll=1", "", nil)
	if rec.Code != 200 || rec.Header().Get("X-Messages-Truncated") != "1" {
		t.Fatalf("%d, X-Messages-Truncated %q", rec.Code, rec.Header().Get("X-Messages-Truncated"))
	}
	rec = newHarness(t).do(http.MethodGet, "/t/json?poll=1", "", nil)
	if _, ok := rec.Header()["X-Messages-Truncated"]; ok {
		t.Fatal("header sent although nothing was left out")
	}
}

func TestSlowSubscriberIsDisconnected(t *testing.T) {
	hs := newHarness(t, withHub(hub.New(1)))
	key := hub.KeyFor(hs.ws, "t")
	live := hs.hub.Subscribe(key)
	for i := 0; i < 3; i++ {
		hs.hub.Publish(key, &store.Message{ID: "slow" + itoa36(i), TopicID: 1, Priority: 3})
	}
	s := &subscription{requested: "t", display: map[string]string{"t": "t"}, plan: &store.ReplayPlan{}, live: live}
	err := hs.h.run(context.Background(), s, func(*wireMessage) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "too slow") {
		t.Fatalf("err = %v, want the subscription ended as too slow", err)
	}
}

func TestStreamsEndOnShutdown(t *testing.T) {
	hs := newHarness(t)
	srv := hs.serve()
	s := hs.openStream(srv, "/t/json")
	s.json() // open
	hs.shutdown()
	done := make(chan error, 1)
	go func() { _, err := s.r.ReadString('\n'); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("stream sent more data after shutdown")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stream still open after shutdown")
	}
}

func TestWebSocket(t *testing.T) {
	hs := newHarness(t)
	srv := hs.serve()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/t/ws",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + hs.adminToken}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Body != nil {
		_ = resp.Body.Close()
	}
	defer func() { _ = conn.CloseNow() }()
	read := func() map[string]any {
		typ, data, err := conn.Read(ctx)
		if err != nil || typ != websocket.MessageText {
			t.Fatalf("read: %v %v", typ, err)
		}
		return decode(t, data)
	}
	if open := read(); open["event"] != "open" || open["topic"] != "t" {
		t.Fatalf("open %v", open)
	}
	hs.publish("t", "over ws", nil)
	if m := read(); m["message"] != "over ws" {
		t.Fatalf("message %v", m)
	}
	hs.shutdown()
	_, _, err = conn.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("close status %v (%v), want going away", websocket.CloseStatus(err), err)
	}
}

// Any origin may connect, as in ntfy: the ntfy routes ignore cookies, so a
// page on another site can only use credentials it already holds.
func TestWebSocketAcceptsAnyOrigin(t *testing.T) {
	hs := newHarness(t)
	srv := hs.serve()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/t/ws",
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://evil.example"},
			"Authorization": {"Bearer " + hs.adminToken}}})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("cross-origin WebSocket refused: %v", err)
	}
	_ = conn.CloseNow()

	// Without credentials the topic is private, so the handshake is a 403.
	_, resp, err = websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/t/ws",
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://evil.example"}}})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("anonymous WebSocket on a private topic: resp %v err %v", resp, errors.Unwrap(err))
	}
}
