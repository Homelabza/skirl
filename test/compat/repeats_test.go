// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A burst of repeats (one title, a different text each time: 375 Wazuh
// "Integrity checksum changed." alerts in 42 minutes, RC7). Skirl groups
// them in its own app and notifications; every ntfy route delivers each one
// as ntfy does: a subscriber connected during the burst gets all of them,
// one by one, in order, each with its own id, and a poll afterwards
// returns them all. Nothing about groups reaches these routes: each
// message has exactly the fields of a message with a title. The same test
// passes against ntfy (make compat-golden).

const repeats = 375

// messageFields are the fields of a stored text message with a title, on
// ntfy and on Skirl alike.
var messageFields = []string{"event", "expires", "id", "message", "time", "title", "topic"}

// collect reads decoded objects from next until want message events have
// come, keeping up with the stream so a burst never backs it up.
func collect(next func() (map[string]any, error), want int, out chan<- []map[string]any) {
	var got []map[string]any
	for len(got) < want {
		m, err := next()
		if err != nil {
			break
		}
		if m["event"] == "message" {
			got = append(got, m)
		}
	}
	out <- got
}

// quiet is how long a stream may say nothing before the burst counts as
// over (what came is then checked).
const quiet = 10 * time.Second

// lineObjects decodes a stream's JSON lines; prefix is "data: " for SSE.
func lineObjects(s *liveStream, prefix string) func() (map[string]any, error) {
	return func() (map[string]any, error) {
		for {
			var l string
			var ok bool
			select {
			case l, ok = <-s.lines:
			case <-time.After(quiet):
				return nil, fmt.Errorf("quiet for %v", quiet)
			}
			if !ok {
				return nil, fmt.Errorf("stream closed")
			}
			if !strings.HasPrefix(l, prefix+"{") {
				continue // SSE's event: lines and separators
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(l, prefix)), &m); err != nil {
				return nil, err
			}
			return m, nil
		}
	}
}

func TestRepeatsReachEverySubscriberOneByOne(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	js := subscribe(t, "/"+tp+"/json")
	if open := js.nextJSON(); open["event"] != "open" {
		t.Fatalf("json open %v", open)
	}
	sse := subscribe(t, "/"+tp+"/sse")
	for range 3 { // event: open, its data, the separator
		sse.next(5 * time.Second)
	}
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(baseURL, "http")+"/"+tp+"/ws",
		&websocket.DialOptions{HTTPHeader: authHeader(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Body != nil {
		_ = resp.Body.Close()
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(1 << 20)
	wsNext := func() (map[string]any, error) {
		rctx, done := context.WithTimeout(ctx, quiet)
		defer done()
		_, data, err := conn.Read(rctx)
		if err != nil {
			return nil, err
		}
		var m map[string]any
		return m, json.Unmarshal(data, &m)
	}
	if open, err := wsNext(); err != nil || open["event"] != "open" {
		t.Fatalf("ws open %v %v", open, err)
	}
	streams := map[string]chan []map[string]any{"json": make(chan []map[string]any, 1), "sse": make(chan []map[string]any, 1),
		"ws": make(chan []map[string]any, 1)}
	go collect(lineObjects(js, ""), repeats, streams["json"])
	go collect(lineObjects(sse, "data: "), repeats, streams["sse"])
	go collect(wsNext, repeats, streams["ws"])

	sent := make([]string, repeats)
	for i := range repeats {
		m := publish(t, tp, fmt.Sprintf("File /etc/f%d modified", i), map[string]string{"Title": "Integrity checksum changed."})
		sent[i], _ = m["id"].(string)
		if i == 0 || i == repeats-1 {
			wantFields(t, fmt.Sprintf("publish answer %d", i), m)
		}
	}
	seen := map[string]bool{}
	for _, id := range sent {
		if id == "" || seen[id] {
			t.Fatalf("id %q given twice or not at all", id)
		}
		seen[id] = true
	}

	for name, ch := range streams {
		var got []map[string]any
		select {
		case got = <-ch:
		case <-ctx.Done():
			t.Fatalf("%s: no messages", name)
		}
		checkRepeats(t, name, got, sent)
	}
	checkRepeats(t, "poll", poll(t, tp, "poll=1"), sent)
	checkRepeats(t, "poll since all", poll(t, tp, "poll=1&since=all"), sent)
}

// checkRepeats requires the burst, one by one, in the order sent.
func checkRepeats(t *testing.T, name string, got []map[string]any, sent []string) {
	t.Helper()
	if len(got) != len(sent) {
		t.Fatalf("%s: %d messages of %d", name, len(got), len(sent))
	}
	for i, m := range got {
		if m["id"] != sent[i] || m["message"] != fmt.Sprintf("File /etc/f%d modified", i) || m["title"] != "Integrity checksum changed." {
			t.Fatalf("%s: message %d is %v, want id %s", name, i, m, sent[i])
		}
		wantFields(t, fmt.Sprintf("%s message %d", name, i), m)
	}
}

// wantFields requires exactly messageFields. A sequence_id that is the
// message's own id says what its absence says (ntfy's WebSocket writes it
// so; its other routes and Skirl leave it out), so it is not counted.
func wantFields(t *testing.T, name string, m map[string]any) {
	t.Helper()
	keys := make([]string, 0, len(m))
	for k := range m {
		if k == "sequence_id" && m[k] == m["id"] {
			continue
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, messageFields) {
		t.Fatalf("%s: fields %v, want %v", name, keys, messageFields)
	}
}
