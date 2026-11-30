// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// M1 acceptance: a stream started before publishing prints open, then the message.
func TestJSONStream(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	s := subscribe(t, "/"+tp+"/json")
	if ct := s.resp.Header.Get("Content-Type"); ct != "application/x-ndjson; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	open := s.nextJSON()
	if open["event"] != "open" || open["topic"] != tp || len(open["id"].(string)) != 12 {
		t.Fatalf("open %v", open)
	}
	if _, ok := open["expires"]; ok {
		t.Errorf("open event has expires: %v", open)
	}
	sent := publish(t, tp, "Disk full", map[string]string{"Title": "Hi"})
	got := s.nextJSON()
	for _, k := range []string{"id", "time", "expires", "event", "topic", "title", "message"} {
		if got[k] != sent[k] {
			t.Errorf("%s: stream %v, publish response %v", k, got[k], sent[k])
		}
	}
}

// The stream ntfy's Android app opens before it has seen a message:
// since=none (JsonConnection.kt): nothing old, then what is published.
func TestJSONStreamSinceNone(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	publish(t, tp, "old", nil)
	s := subscribe(t, "/"+tp+"/json?since=none")
	if open := s.nextJSON(); open["event"] != "open" {
		t.Fatalf("open %v", open)
	}
	publish(t, tp, "new", nil)
	if got := s.nextJSON(); got["message"] != "new" {
		t.Fatalf("got %v, want the new message only", got)
	}
}

func TestSSEStream(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	s := subscribe(t, "/"+tp+"/sse")
	if ct := s.resp.Header.Get("Content-Type"); ct != "text/event-stream; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if l := s.next(5 * time.Second); l != "event: open\n" {
		t.Fatalf("first line %q", l)
	}
	if l := s.next(time.Second); !strings.HasPrefix(l, "data: {") || !strings.Contains(l, `"event":"open"`) {
		t.Fatalf("open data %q", l)
	}
	if l := s.next(time.Second); l != "\n" {
		t.Fatalf("separator %q", l)
	}
	publish(t, tp, "Hi!", nil)
	l := s.next(5 * time.Second) // message records carry only a data: line
	var m map[string]any
	if !strings.HasPrefix(l, "data: ") || json.Unmarshal([]byte(strings.TrimPrefix(l, "data: ")), &m) != nil || m["message"] != "Hi!" {
		t.Fatalf("message line %q", l)
	}
	if l := s.next(time.Second); l != "\n" {
		t.Fatalf("separator %q", l)
	}
}

func TestRawStream(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	s := subscribe(t, "/"+tp+"/raw")
	if ct := s.resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if l := s.next(5 * time.Second); l != "\n" {
		t.Fatalf("open should be an empty line, got %q", l)
	}
	publish(t, tp, "Disk full", nil)
	if l := s.next(5 * time.Second); l != "Disk full\n" {
		t.Fatalf("got %q", l)
	}
	publish(t, tp, "line1\nline2", nil)
	if l := s.next(5 * time.Second); l != "line1 line2\n" {
		t.Fatalf("multi-line body %q, want newlines as spaces", l)
	}
}

func TestWebSocketStream(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(baseURL, "http")+"/"+tp+"/ws",
		&websocket.DialOptions{HTTPHeader: authHeader(nil)})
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
			t.Fatalf("read %v %v", typ, err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("frame %q: %v", data, err)
		}
		return m
	}
	if open := read(); open["event"] != "open" || open["topic"] != tp {
		t.Fatalf("open %v", open)
	}
	publish(t, tp, "hi there", nil)
	if m := read(); m["event"] != "message" || m["message"] != "hi there" {
		t.Fatalf("message %v", m)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

func TestWebSocketWithoutUpgrade(t *testing.T) {
	t.Parallel()
	wantError(t, do(t, http.MethodGet, "/"+topic(t)+"/ws", "", nil), 400, 40016)
}

// docs.ntfy.sh/subscribe/api/#poll-for-messages
func TestPoll(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	publish(t, tp, "one", nil)
	publish(t, tp, "two", nil)
	for _, q := range []string{"poll=1", "poll=true", "po=1", "poll=1&since=all", "poll=1&scheduled=1", "poll=1&sched=1"} {
		got := poll(t, tp, q)
		if messages(got) != "one,two" || got[0]["event"] != "message" {
			t.Errorf("%s: %v (no open event, every message)", q, got)
		}
	}
	r := do(t, http.MethodGet, "/"+tp+"/json", "", map[string]string{"X-Poll": "1", "X-Since": "all"})
	if messages(r.lines(t)) != "one,two" {
		t.Errorf("parameters as headers: %s", r.body)
	}
	for _, f := range []string{"sse", "raw"} {
		r := do(t, http.MethodGet, "/"+tp+"/"+f+"?poll=1", "", nil)
		if r.status != 200 || strings.Contains(r.body, `"open"`) || !strings.Contains(r.body, "two") {
			t.Errorf("%s poll: %d %q", f, r.status, r.body)
		}
	}
}

// docs.ntfy.sh/subscribe/api/#fetch-cached-messages
func TestSince(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	first := publish(t, tp, "one", nil)
	publish(t, tp, "two", nil)
	ts := int64(first["time"].(float64))
	for q, want := range map[string]string{
		"poll=1&since=all":                     "one,two",
		"poll=1&since=latest":                  "two",
		"poll=1&since=" + first["id"].(string): "two",
		"poll=1&since=zzzzzzzzzzzz":            "one,two", // unknown id: everything
		"poll=1&since=10m":                     "one,two",
		"poll=1&since=1h30m":                   "one,two",
		fmt.Sprintf("poll=1&since=%d", ts):     "one,two", // inclusive
		fmt.Sprintf("poll=1&since=%d", ts+120): "",
		"poll=1&si=latest":                     "two",
		"poll=1&since=none":                    "", // ntfy's Android app, before its first message
	} {
		if got := messages(poll(t, tp, q)); got != want {
			t.Errorf("%s: got %q, want %q", q, got, want)
		}
	}
	for _, bad := range []string{"banana", "1d"} {
		wantError(t, do(t, http.MethodGet, "/"+tp+"/json?poll=1&since="+bad, "", nil), 400, 40008)
	}
}

// docs.ntfy.sh/subscribe/api/#filter-messages, with values in the exact case
// they were published (ntfy matches values exactly).
func TestFilters(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	hit := publish(t, tp, "Disk full", map[string]string{"Title": "Hi", "Tags": "skull,Warn", "Priority": "high"})
	publish(t, tp, "other", nil)
	for q, want := range map[string]string{
		"message=Disk%20full": "Disk full", "m=Disk%20full": "Disk full",
		"title=Hi": "Disk full", "t=Hi": "Disk full",
		"tags=Warn": "Disk full", "tags=skull,Warn": "Disk full", "ta=skull": "Disk full", "tags=skull,nope": "",
		"priority=high": "Disk full", "p=4,5": "Disk full", "prio=high,urgent": "Disk full",
		"p=3": "other", "p=default": "other",
		"id=" + hit["id"].(string): "Disk full", "id=nope": "",
	} {
		if got := messages(poll(t, tp, "poll=1&"+q)); got != want {
			t.Errorf("%s: got %q, want %q", q, got, want)
		}
	}
	r := do(t, http.MethodGet, "/"+tp+"/json?poll=1", "", map[string]string{"X-Title": "Hi"})
	if messages(r.lines(t)) != "Disk full" {
		t.Errorf("filter as header: %s", r.body)
	}
	wantError(t, do(t, http.MethodGet, "/"+tp+"/json?poll=1&p=0", "", nil), 400, 40007)
}

// Filter values match exactly: a different case is a different value.
func TestFiltersAreCaseSensitive(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	publish(t, tp, "Disk full", map[string]string{"Title": "Hi", "Tags": "Warn"})
	for _, q := range []string{"message=DISK%20FULL", "message=disk%20full", "title=hi", "title=HI", "tags=warn", "tags=WARN"} {
		if got := messages(poll(t, tp, "poll=1&"+q)); got != "" {
			t.Errorf("%s matched %q", q, got)
		}
	}
	if got := messages(poll(t, tp, "poll=1&message=Disk%20full&title=Hi&tags=Warn")); got != "Disk full" {
		t.Errorf("exact values: %q", got)
	}
}

// docs.ntfy.sh/subscribe/api/#replay-limits: a replay returns the newest
// messages that fit in 10 MB per topic and marks the response with
// X-Messages-Truncated: 1. Sizes are counted as ntfy's Message.Size does:
// id (12) + sequence id (defaults to the id, 12) + "message" (7) + topic +
// title + body.
func TestReplayCap(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	const limit = 10 << 20
	title := strings.Repeat("t", 1000)
	body := func(i int) string { return fmt.Sprintf("%05d-", i) + strings.Repeat("x", 3994) } // 4000 bytes
	size := 12 + 12 + 7 + len(tp) + len(title) + 4000
	fit := limit / size
	n := fit + 25
	for i := 0; i < n; i++ {
		publish(t, tp, body(i), map[string]string{"Title": title})
	}

	r := do(t, http.MethodGet, "/"+tp+"/json?poll=1", "", nil)
	if r.status != 200 || r.header.Get("X-Messages-Truncated") != "1" {
		t.Fatalf("status %d, X-Messages-Truncated %q", r.status, r.header.Get("X-Messages-Truncated"))
	}
	got := r.lines(t)
	if len(got) != fit {
		t.Fatalf("replayed %d messages, want the newest %d of %d", len(got), fit, n)
	}
	for i, m := range got {
		if want := body(n - fit + i); m["message"] != want {
			t.Fatalf("message %d starts %q, want %q (the newest, oldest first)", i, m["message"].(string)[:6], want[:6])
		}
	}
	// A small topic is not truncated, and says nothing.
	small := topic(t)
	publish(t, small, "x", nil)
	if r := do(t, http.MethodGet, "/"+small+"/json?poll=1", "", nil); r.header.Values("X-Messages-Truncated") != nil {
		t.Errorf("X-Messages-Truncated %q on an untruncated replay", r.header.Get("X-Messages-Truncated"))
	}
}

// docs.ntfy.sh/subscribe/api/#subscribe-to-multiple-topics
func TestMultipleTopics(t *testing.T) {
	t.Parallel()
	a, b := topic(t), topic(t)
	s := subscribe(t, "/"+a+","+b+","+a+"/json")
	if open := s.nextJSON(); open["topic"] != a+","+b+","+a {
		t.Errorf("open topic %v, want the list as requested", open["topic"])
	}
	publish(t, a, "for a", nil)
	publish(t, b, "for b", nil)
	if m := s.nextJSON(); m["topic"] != a || m["message"] != "for a" {
		t.Errorf("%v", m)
	}
	if m := s.nextJSON(); m["topic"] != b || m["message"] != "for b" {
		t.Errorf("%v", m)
	}
	if got := messages(poll(t, a+","+b, "poll=1")); got != "for a,for b" {
		t.Errorf("poll both: %q", got)
	}
}

func TestTooManyTopics(t *testing.T) {
	t.Parallel()
	names := make([]string, 151)
	for i := range names {
		names[i] = fmt.Sprintf("compat_many_%d", i)
	}
	wantError(t, do(t, http.MethodGet, "/"+strings.Join(names, ",")+"/json?poll=1", "", nil), 400, 40061)
}

func TestKeepalive(t *testing.T) {
	if os.Getenv("SKIRL_COMPAT_SLOW") == "" {
		t.Skip("takes 45 s; set SKIRL_COMPAT_SLOW=1")
	}
	t.Parallel()
	tp := topic(t)
	s := subscribe(t, "/"+tp+"/json")
	s.nextJSON() // open
	start := time.Now()
	l := s.next(50 * time.Second)
	var m map[string]any
	if err := json.Unmarshal([]byte(l), &m); err != nil || m["event"] != "keepalive" || m["topic"] != tp {
		t.Fatalf("got %q", l)
	}
	if d := time.Since(start); d < 40*time.Second {
		t.Errorf("keepalive after %v, want about 45 s", d)
	}
}

func TestHealth(t *testing.T) {
	t.Parallel()
	r := do(t, http.MethodGet, "/v1/health", "", nil)
	if r.status != 200 || r.json(t)["healthy"] != true {
		t.Fatalf("%d %s", r.status, r.body)
	}
}

func TestTopicPageInBrowser(t *testing.T) {
	t.Parallel()
	r := do(t, http.MethodGet, "/"+topic(t), "", map[string]string{"Accept": "text/html,application/xhtml+xml"})
	if r.status != 200 || !strings.HasPrefix(r.contentType, "text/html") {
		t.Fatalf("%d %q", r.status, r.contentType)
	}
}

// skirl-differs: GET /{topic} without Accept: text/html is 404 in Skirl M1;
// ntfy serves its web app regardless. Malformed topics in a subscribe URL are
// 400 in Skirl; ntfy's router serves the web app.
func TestSkirlGetRules(t *testing.T) {
	skirlDiffers(t, "404 for non-browser GET /{topic}; 400 for malformed subscribe topics")
	t.Parallel()
	wantError(t, do(t, http.MethodGet, "/"+topic(t), "", nil), 404, 40401)
	wantError(t, do(t, http.MethodGet, "/a.b/json?poll=1", "", nil), 400, 40009)
}
