// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// Streams end when access ends (streams_access.go): the ways round it
// that SEC3 tried, the timing under load, and what the watch costs.

// testStream reads a stream of any format line by line (a WebSocket's
// frames, an HTTP stream's lines) and notes when it ended.
type testStream struct {
	lines   chan string
	done    chan struct{}
	endedAt time.Time // set before done is closed
	reason  string    // a WebSocket's close error
}

func openTestStream(t *testing.T, base, path, format string, hdr map[string]string) *testStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := &testStream{lines: make(chan string, 4096), done: make(chan struct{})}
	finish := func(reason string) {
		s.endedAt, s.reason = time.Now(), reason
		close(s.done)
	}
	if format == "ws" {
		h := http.Header{}
		for k, v := range hdr {
			if v != "" {
				h.Set(k, v)
			}
		}
		conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+path, &websocket.DialOptions{HTTPHeader: h})
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if err != nil {
			t.Fatalf("ws %s: %v", path, err)
		}
		t.Cleanup(func() { _ = conn.CloseNow() })
		go func() {
			for {
				_, b, err := conn.Read(ctx)
				if err != nil {
					finish(err.Error())
					return
				}
				s.lines <- string(b)
			}
		}()
		return s
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	for k, v := range hdr {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d", path, resp.StatusCode)
	}
	go func() {
		r := bufio.NewReader(resp.Body)
		for {
			line, err := r.ReadString('\n')
			if line != "" {
				s.lines <- line
			}
			if err != nil {
				finish("")
				return
			}
		}
	}()
	return s
}

// saw reports whether a line holding text arrives within d (or arrived
// before the stream ended).
func (s *testStream) saw(text string, d time.Duration) bool {
	timeout := time.After(d)
	for {
		select {
		case l := <-s.lines:
			if strings.Contains(l, text) {
				return true
			}
		case <-s.done:
			for {
				select {
				case l := <-s.lines:
					if strings.Contains(l, text) {
						return true
					}
				default:
					return false
				}
			}
		case <-timeout:
			return false
		}
	}
}

// endedWithin waits up to d for the stream to end and says how long after
// start it did.
func (s *testStream) endedWithin(start time.Time, d time.Duration) (time.Duration, bool) {
	select {
	case <-s.done:
		return s.endedAt.Sub(start), true
	case <-time.After(d):
		return 0, false
	}
}

func (s *testStream) closeReason() string {
	<-s.done
	return s.reason
}

// rawDB opens the database as any other program would (sqlite3, a script).
func rawDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// Not only the skirl commands: any program that writes the database
// (sqlite3 in a shell, a script) takes access away just as well, because
// the database itself raises the epoch.
func TestSEC1_AUTHZ4_AnyProgramWritingTheDatabaseEndsStreams(t *testing.T) {
	for _, c := range []struct{ name, stream, sql string }{
		{"grant", "token", `UPDATE topic_access SET can_read = 0 WHERE user_id = (SELECT id FROM users WHERE username = 'gina')`},
		{"token", "token", `UPDATE tokens SET revoked_at = 1 WHERE user_id = (SELECT id FROM users WHERE username = 'gina')`},
		{"person", "basic", `DELETE FROM users WHERE username = 'gina'`},
		{"visibility", "anon", `UPDATE topics SET visibility = 'private' WHERE name = 'pub'`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newAZWorld(t)
			srv := w.hs.serve()
			tc := authz4Case{stream: c.stream}
			s := openTestStream(t, srv.URL, "/"+tc.topic()+"/json", "json", w.streamHeader(c.stream))
			w.hs.publish(tc.topic(), "before", nil)
			if !s.saw("before", 5*time.Second) {
				t.Fatal("nothing before")
			}
			start := time.Now()
			if _, err := rawDB(t, w.hs.dbPath).Exec(c.sql); err != nil {
				t.Fatal(err)
			}
			w.hs.publish(tc.topic(), "after", nil)
			if s.saw("after", time.Second) {
				t.Error("delivered after the change")
			}
			if _, ok := s.endedWithin(start, 5*time.Second); !ok {
				t.Error("still open")
			}
		})
	}
}

// A token that runs out ends its streams when it does, not at the next
// keepalive.
func TestSEC1_AUTHZ4_StreamEndsWhenItsTokenRunsOut(t *testing.T) {
	hs := newHarness(t, withNow(time.Now))
	srv := hs.serve()
	u, _ := hs.member("runs", auth.NewUser{})
	hs.publish("runs-out", "x", nil)
	tp := mustTopic(t, hs, "runs-out")
	if err := hs.store.SetGrant(context.Background(), tp.ID, u.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	secret, tk, err := hs.h.auth.CreateToken(context.Background(), auth.NewToken{UserID: u.ID, Name: "short", Read: true, ExpiresIn: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	s := openTestStream(t, srv.URL, "/runs-out/json", "json", bearer(secret))
	if !s.saw(`"event":"open"`, 5*time.Second) {
		t.Fatal("no open")
	}
	ends := time.Unix(tk.ExpiresAt, 0)
	took, ok := s.endedWithin(ends, time.Until(ends)+5*time.Second)
	if !ok {
		t.Fatal("the stream outlived its token by 5 s (keepalive 45 s)")
	}
	if took < 0 {
		t.Fatalf("the stream ended %v before its token ran out", -took)
	}
	t.Logf("ended %v after the token ran out", took)
}

// A stream whose access is taken away while it is being opened (after its
// check, before it is registered) still ends: the generation it was
// checked at is the one read before the check.
func TestSEC1_AUTHZ4_StreamOpenedDuringTheChangeEnds(t *testing.T) {
	var revoke atomic.Pointer[func()]
	hs := newHarness(t, withStoreWrapper(func(s store.Store) store.Store { return revokeDuringCheck{s, &revoke} }))
	srv := hs.serve()
	ctx := context.Background()
	u, tok := hs.member("ann", auth.NewUser{})
	hs.publish("opening", "x", nil)
	tp := mustTopic(t, hs, "opening")
	if err := hs.store.SetGrant(ctx, tp.ID, u.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	list, _ := hs.store.ListTokens(ctx, hs.ws, u.ID)
	other, err := store.OpenSQLite(ctx, hs.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()
	f := func() {
		if err := other.RevokeToken(ctx, hs.ws, list[0].ID, 1); err != nil {
			t.Error(err)
		}
		time.Sleep(3 * accessPoll) // the watch has seen it before the stream is registered
	}
	revoke.Store(&f)
	start := time.Now()
	s := openTestStream(t, srv.URL, "/opening/json", "json", bearer(tok))
	if _, ok := s.endedWithin(start, 5*time.Second); !ok {
		t.Fatal("a stream allowed just before its token was revoked stays open (keepalive 45 s)")
	}
}

// revokeDuringCheck runs its function once, right after the access check
// of a subscription read the topic.
type revokeDuringCheck struct {
	store.Store
	f *atomic.Pointer[func()]
}

func (r revokeDuringCheck) TopicForUser(ctx context.Context, ws int64, name string, userID int64) (store.Topic, store.Grant, error) {
	t, g, err := r.Store.TopicForUser(ctx, ws, name, userID)
	if f := r.f.Swap(nil); f != nil && name == "opening" {
		(*f)()
	}
	return t, g, err
}

// A replay in progress stops at the change: a stream asking for every
// stored message does not get the rest once its token is revoked.
func TestSEC1_AUTHZ4_ReplayStopsAtTheChange(t *testing.T) {
	hs := newHarness(t)
	ctx := context.Background()
	u, tok := hs.member("ann", auth.NewUser{})
	for i := range 20 {
		hs.publish("replayed", fmt.Sprintf("m%d", i), nil)
	}
	tp := mustTopic(t, hs, "replayed")
	if err := hs.store.SetGrant(ctx, tp.ID, u.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	list, _ := hs.store.ListTokens(ctx, hs.ws, u.ID)
	r := httptest.NewRequest(http.MethodGet, "/replayed/json?since=all", nil)
	r.SetPathValue("topics", "replayed")
	r.Header.Set("Authorization", "Bearer "+tok)
	addr := netip.MustParseAddr("192.0.2.1")
	id, err := hs.h.auth.Ntfy(ctx, r, addr)
	if err != nil {
		t.Fatal(err)
	}
	r = withCaller(r, caller{id: id, addr: addr})
	sub, err := hs.h.prepare(r, "json")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.release()
	defer sub.live.Close()
	sent := 0
	err = hs.h.run(ctx, sub, func(m *wireMessage) error {
		if m.Event == eventMessage {
			sent++
		}
		if sent == 5 {
			if err := hs.store.RevokeToken(ctx, hs.ws, list[0].ID, 1); err != nil {
				t.Fatal(err)
			}
			hs.h.access.sync(ctx) // what the watch does within accessPoll
		}
		return nil
	})
	if !errors.Is(err, auth.ErrAccessEnded) {
		t.Fatalf("run: %v, want the access to have ended", err)
	}
	if sent != 5 {
		t.Fatalf("%d of 20 stored messages sent; the replay should stop after the 5th", sent)
	}
}

// An admin made a member hears no more of what only admins hear on the
// event stream (the "changed" events of Admin pages), even before her
// stream's next check would have ended it.
func TestSEC1_AUTHZ4_DemotedAdminHearsNoAdminEvents(t *testing.T) {
	w := newAZWorld(t)
	srv := w.hs.serve()
	w.okAPI(t, http.MethodPatch, w.userPath("gina"), `{"role":"admin"}`, w.cookie("admin"))
	s := openTestStream(t, srv.URL, "/api/v1/events", "events", w.cookie("gina"))
	if !s.saw("hello", 5*time.Second) {
		t.Fatal("no hello")
	}
	w.okAPI(t, http.MethodPost, "/api/v1/users", `{"username":"first","password":"first-password-1"}`, w.cookie("admin"))
	if !s.saw(`"what":"people"`, 5*time.Second) {
		t.Fatal("an admin's stream did not hear of a new person")
	}
	w.okAPI(t, http.MethodPatch, w.userPath("gina"), `{"role":"member"}`, w.cookie("admin"))
	time.Sleep(1100 * time.Millisecond) // the "people" announcement's window (live.go)
	w.okAPI(t, http.MethodPost, "/api/v1/users", `{"username":"second","password":"second-password-1"}`, w.cookie("admin"))
	if s.saw(`"what":"people"`, 2*time.Second) {
		t.Error("an admin made a member still heard an admin-only change")
	}
}

// SEC3: "Measure that a stream is ended within a second (robustly, under
// load) and that nothing is delivered after the change." 300 streams stay
// open on a busy topic; 15 people's streams are revoked one after another,
// from another process's connection (skirl token revoke).
//
//   - quiet: nothing is published, so only the watch (four times a second)
//     can end them;
//   - busy: a publisher floods the busy topic meanwhile, and a message is
//     published to the person's topic right after the revocation, which
//     must not reach them.
//
// The median must be under a second, and none may take five (the machine
// may be loaded by other work; the keepalive is 45 s).
func TestSEC1_AUTHZ4_StreamsEndWithinASecondUnderLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("load")
	}
	for _, busy := range []bool{false, true} {
		name := map[bool]string{false: "quiet", true: "busy"}[busy]
		t.Run(name, func(t *testing.T) { streamsEndUnderLoad(t, busy) })
	}
}

func streamsEndUnderLoad(t *testing.T, busy bool) {
	hs := newHarness(t)
	srv := hs.serve()
	ctx := context.Background()
	hs.publish("busy", "x", nil)
	hs.setVisibility("busy", store.VisibilityPublic)
	for range 300 {
		openTestStream(t, srv.URL, "/busy/json", "json", noAuth)
	}
	if busy {
		stop := make(chan struct{})
		var flood sync.WaitGroup
		flood.Go(func() {
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				hs.publish("busy", fmt.Sprintf("load %d", i), nil)
			}
		})
		defer func() { close(stop); flood.Wait() }()
	}
	cli, err := store.OpenSQLite(ctx, hs.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Close() }()
	var took []time.Duration
	for i := range 15 {
		name := fmt.Sprintf("load%02d", i)
		u, tok := hs.member(name, auth.NewUser{})
		hs.publish(name, "x", nil)
		tp := mustTopic(t, hs, name)
		if err := hs.store.SetGrant(ctx, tp.ID, u.ID, store.Grant{CanRead: true}); err != nil {
			t.Fatal(err)
		}
		list, _ := hs.store.ListTokens(ctx, hs.ws, u.ID)
		s := openTestStream(t, srv.URL, "/"+name+"/json", "json", bearer(tok))
		hs.publish(name, "before", nil)
		if !s.saw("before", 5*time.Second) {
			t.Fatal("nothing before")
		}
		start := time.Now()
		if err := cli.RevokeToken(ctx, hs.ws, list[0].ID, 1); err != nil {
			t.Fatal(err)
		}
		if busy {
			hs.publish(name, "after", nil)
			if s.saw("after", 200*time.Millisecond) {
				t.Errorf("%s: delivered after the revocation", name)
			}
		}
		d, ok := s.endedWithin(start, 5*time.Second)
		if !ok {
			t.Fatalf("%s: still open 5 s after the revocation", name)
		}
		took = append(took, d)
	}
	slices.Sort(took)
	median := took[len(took)/2]
	t.Logf("300 other streams open, busy %v: median %v, 90th percentile %v, slowest %v",
		busy, median, took[len(took)*9/10], took[len(took)-1])
	if median > time.Second {
		t.Errorf("the median stream took %v to end after its token was revoked, want under a second", median)
	}
}
