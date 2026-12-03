// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/homelabza/skirl/internal/store"
)

// Publishing, deleting and subscribing all at once: every stream gets
// every message and event once, never twice and never none, whatever the
// timing (the T4 round's review). Each round publishes messages, deletes every
// third soon after, and opens streams in every format while that goes on,
// with since=all and with since=<an id already sent, perhaps deleted>. A stream reads until "end", sent once every stream is open.
// Then what it got is checked against what the topic holds.
func TestStreamsGetEverythingOnceWhilePublishingAndDeleting(t *testing.T) {
	for round := range 8 {
		t.Run(fmt.Sprint(round), hammerRound)
	}
}

type got struct {
	ID         string `json:"id"`
	Event      string `json:"event"`
	Message    string `json:"message"`
	SequenceID string `json:"sequence_id"`
}

func hammerRound(t *testing.T) {
	hs := newHarness(t, withLimits(noLimits()))
	srv := hs.serve()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	authz := "Bearer " + hs.adminToken
	call := func(method, path, body string) (map[string]any, error) {
		req, _ := http.NewRequestWithContext(ctx, method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", authz)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s %s: %d", method, path, resp.StatusCode)
		}
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			return nil, fmt.Errorf("%s %s: %w", method, path, err)
		}
		return out, nil
	}
	if _, err := call(http.MethodPost, "/hammer", "seed"); err != nil {
		t.Fatal(err)
	}
	sess := hs.adminSession()
	if rec := hs.api(http.MethodPut, "/api/v1/topics/hammer/subscription", "", sess); rec.Code >= 300 {
		t.Fatalf("subscribe: %d %s", rec.Code, rec.Body)
	}

	var mu sync.Mutex
	var sent []string                // ids, in the order published
	deletedSeq := map[string]int64{} // id → its seq, read just before the delete
	afterHello := map[string]bool{}  // published once the app's stream said hello
	var hello atomic.Bool
	errs := make(chan error, 64)

	// The app's own stream: no replay; everything published after hello.
	app := hs.openEvents(srv, sess)

	toDelete := make(chan string, 64)
	var work sync.WaitGroup
	work.Go(func() {
		defer close(toDelete)
		for i := range 45 {
			late := hello.Load()
			m, err := call(http.MethodPost, "/hammer", fmt.Sprintf("m%02d", i))
			if err != nil {
				errs <- err
				return
			}
			id := m["id"].(string)
			mu.Lock()
			sent = append(sent, id)
			if late {
				afterHello[id] = true
			}
			mu.Unlock()
			if i%3 == 1 {
				toDelete <- id
			}
		}
	})
	work.Go(func() {
		for id := range toDelete {
			m, err := hs.store.MessageByID(ctx, hs.ws, id, testNow.Unix())
			if err != nil || m == nil {
				errs <- fmt.Errorf("before deleting %s: %w", id, err)
				return
			}
			mu.Lock()
			deletedSeq[id] = m.Seq
			mu.Unlock()
			if _, err := call(http.MethodDelete, "/hammer/"+id, ""); err != nil {
				errs <- err
				return
			}
		}
	})

	type opened struct {
		format, since string
		items         chan []got
	}
	var streams []opened
	var open sync.WaitGroup
	formats := []string{"json", "sse", "raw", "ws"}
	for i := range 12 {
		mu.Lock()
		since := "all"
		if i%3 == 1 && len(sent) > 0 { // one of each format
			since = sent[len(sent)/2]
		}
		mu.Unlock()
		o := opened{format: formats[i%len(formats)], since: since, items: make(chan []got, 1)}
		streams = append(streams, o)
		open.Add(1)
		go func() {
			items, err := readStream(ctx, srv, o.format, "/hammer/"+o.format+"?since="+o.since, authz, open.Done)
			if err != nil {
				errs <- fmt.Errorf("%s since=%s: %w", o.format, o.since, err)
			}
			o.items <- items
		}()
		if i == 2 {
			app.expect(eventHello, "")
			hello.Store(true)
		}
		time.Sleep(time.Duration(i%3) * time.Millisecond)
	}
	open.Wait()
	work.Wait()
	select {
	case err := <-errs:
		t.Fatal(err)
	default:
	}
	if _, err := call(http.MethodPost, "/hammer", "end"); err != nil {
		t.Fatal(err)
	}

	// What the topic holds now, events included, each with its seq.
	topic := mustTopic(t, hs, "hammer")
	plan, err := hs.store.PlanReplay(ctx, store.MessageQuery{TopicIDs: []int64{topic.ID}, Since: store.Since{Kind: store.SinceAll}, Now: testNow.Unix()})
	if err != nil {
		t.Fatal(err)
	}
	var rows []*store.Message
	if err := hs.store.Replay(ctx, plan, func(m *store.Message) error { rows = append(rows, m); return nil }); err != nil {
		t.Fatal(err)
	}
	seqOf := map[string]int64{}
	for _, r := range rows {
		seqOf[r.ID] = r.Seq
	}
	for id, seq := range deletedSeq {
		seqOf[id] = seq
	}
	for _, o := range streams {
		items := <-o.items
		var since int64
		if o.since != "all" {
			since = seqOf[o.since]
		}
		if err := checkOnce(items, rows, deletedSeq, since, o.format == "raw"); err != nil {
			t.Errorf("%s since=%s: %v", o.format, o.since, err)
		}
	}
	select {
	case err := <-errs:
		t.Fatal(err)
	default:
	}

	// The app's stream: each message published after its hello, once.
	seen := map[string]int{}
	for len(seen) == 0 || seen[rows[len(rows)-1].ID] == 0 {
		r := app.next()
		if r.event != eventMessage {
			continue
		}
		var m struct{ ID string }
		if err := json.Unmarshal([]byte(r.data), &m); err != nil {
			t.Fatal(err)
		}
		seen[m.ID]++
	}
	for id, n := range seen {
		if n > 1 {
			t.Errorf("app stream: %s %d times", id, n)
		}
	}
	for id := range afterHello {
		if seen[id] != 1 {
			t.Errorf("app stream: %s, published after hello, arrived %d times", id, seen[id])
		}
	}
}

// checkOnce: every row after since is there once, a deleted message at
// most once and before its delete, and nothing else (raw: by text, as
// raw streams carry no ids).
func checkOnce(items []got, rows []*store.Message, deletedSeq map[string]int64, since int64, raw bool) error {
	key := func(id, message string) string {
		if raw {
			return message
		}
		return id
	}
	must, may := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		if r.Seq > since && (!raw || r.EventName() == store.EventMessage) {
			must[key(r.ID, r.Body)] = true
		}
	}
	for id, seq := range deletedSeq {
		if seq > since {
			may[key(id, "")] = true
		}
	}
	count := map[string]int{}
	for i, it := range items {
		if raw && it.Message == "" {
			continue // an event's empty line
		}
		k := key(it.ID, it.Message)
		count[k]++
		switch {
		case count[k] > 1:
			return fmt.Errorf("%s twice", k)
		case raw && !must[k] && strings.HasPrefix(k, "m"):
			// a deleted message's text: allowed once
		case !must[k] && !may[k]:
			return fmt.Errorf("%s (#%d) should not be there", k, i)
		}
		if !raw && may[k] {
			for _, later := range items[i+1:] {
				if later.Event == store.EventDelete && later.SequenceID == it.ID {
					break
				}
				if later.Message == "end" {
					return fmt.Errorf("%s arrived but not its delete after it", k)
				}
			}
		}
	}
	for k := range must {
		if count[k] != 1 {
			return fmt.Errorf("%s arrived %d times", k, count[k])
		}
	}
	return nil
}

// readStream opens a subscription, calls opened once it said "open", and
// collects what follows until the message "end".
func readStream(ctx context.Context, srv *httptest.Server, format, path, authz string, opened func()) ([]got, error) {
	once := sync.OnceFunc(opened)
	defer once()
	var next func() (string, error)
	if format == "ws" {
		conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+path,
			&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {authz}}})
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if err != nil {
			return nil, err
		}
		defer func() { _ = conn.CloseNow() }()
		next = func() (string, error) {
			_, b, err := conn.Read(ctx)
			return string(b), err
		}
	} else {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
		req.Header.Set("Authorization", authz)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		r := bufio.NewReader(resp.Body)
		next = func() (string, error) {
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return "", err
				}
				switch {
				case format == "raw":
					return strings.TrimSuffix(line, "\n"), nil
				case format == "sse" && strings.HasPrefix(line, "data: "):
					return strings.TrimPrefix(line, "data: "), nil
				case format == "json":
					return line, nil
				}
			}
		}
	}
	var out []got
	for first := true; ; first = false {
		line, err := next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return out, err
		}
		if first {
			once() // the open event (raw: its empty line)
			continue
		}
		var g got
		if format == "raw" {
			g.Message = line
		} else if err := json.Unmarshal([]byte(line), &g); err != nil {
			return out, fmt.Errorf("%q: %w", line, err)
		}
		if g.Event == eventKeepalive {
			continue
		}
		out = append(out, g)
		if g.Message == "end" {
			return out, nil
		}
	}
}

// testdata/stream_tests.txt lists every test here that opens a stream
// (CI runs them 50 times under the race detector: make race-streams). A
// test added that opens one, and is not listed, fails this; so does a
// listed one that went.
func TestStreamTestsAreListed(t *testing.T) {
	b, err := os.ReadFile("testdata/stream_tests.txt")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			listed[l] = true
		}
	}
	opens := regexp.MustCompile(`openStream\(|openEvents\(|openWS\(|openRaw\(|websocket\.Dial\(|hammerRound|listen\(t, srv`)
	fn := regexp.MustCompile(`(?ms)^func (Test\w+)\(t \*testing\.T\) \{(.*?)^\}`)
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range fn.FindAllSubmatch(src, -1) {
			if name := string(m[1]); name != "TestStreamTestsAreListed" && opens.Match(m[2]) {
				found[name] = true
			}
		}
	}
	for name := range found {
		if !listed[name] {
			t.Errorf("%s opens a stream: add it to testdata/stream_tests.txt", name)
		}
	}
	for name := range listed {
		if !found[name] {
			t.Errorf("testdata/stream_tests.txt lists %s, which opens no stream (or is gone)", name)
		}
	}
}

// TestRepeatedTestsExist: every name in testdata/repeat_tests.txt, which
// CI's race jobs run 50 times with the stream tests, is a test of this
// package, so the list cannot quietly run nothing.
func TestRepeatedTestsExist(t *testing.T) {
	b, err := os.ReadFile("testdata/repeat_tests.txt")
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?m)^func (Test\w+)\(t \*testing\.T\) \{`)
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]bool{}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range fn.FindAllSubmatch(src, -1) {
			tests[string(m[1])] = true
		}
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		n++
		if !tests[l] {
			t.Errorf("testdata/repeat_tests.txt lists %s, which is not a test here", l)
		}
	}
	if n == 0 {
		t.Error("testdata/repeat_tests.txt lists no test")
	}
}
