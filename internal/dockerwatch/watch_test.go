// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDocker answers as a daemon does, only to GET, and records every
// request (docs/specs/T1c.md, section 4: the companion only reads).
type fakeDocker struct {
	t       *testing.T
	mu      sync.Mutex
	methods []string
	paths   []string
	since   []string
	streams chan chan []byte // each /events request takes the next stream
}

func newFakeDocker(t *testing.T) (*fakeDocker, *httptest.Server) {
	f := &fakeDocker{t: t, streams: make(chan chan []byte, 8)}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeDocker) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.methods = append(f.methods, r.Method)
	f.paths = append(f.paths, r.URL.Path)
	f.mu.Unlock()
	if r.Method != http.MethodGet {
		f.t.Errorf("the companion sent %s %s: it may only read", r.Method, r.URL.Path)
		http.Error(w, `{"message":"read only"}`, http.StatusMethodNotAllowed)
		return
	}
	p := r.URL.Path
	switch {
	case p == "/_ping":
		w.Header().Set("Api-Version", "1.57")
		_, _ = io.WriteString(w, "OK")
	case p == "/version":
		_, _ = io.WriteString(w, `{"Version":"29.10.1","ApiVersion":"1.57","MinAPIVersion":"1.40"}`)
	case p == "/v1.57/info":
		_, _ = io.WriteString(w, `{"Name":"pve01"}`)
	case p == "/v1.57/containers/json":
		_, _ = io.WriteString(w, `[{"Id":"`+id("db")+`","Names":["/db"],"Image":"postgres:17","ImageID":"sha256:1","Status":"Up 3 hours (healthy)","Labels":{"POSTGRES_PASSWORD":"never-sent"}}]`)
	case strings.HasPrefix(p, "/v1.57/containers/") && strings.HasSuffix(p, "/json"):
		_, _ = io.WriteString(w, `{"Image":"sha256:2","State":{},"Config":{"Env":["SECRET=never-sent"]},"HostConfig":{"Memory":0}}`)
	case p == "/v1.57/events":
		f.mu.Lock()
		f.since = append(f.since, r.URL.Query().Get("since"))
		f.mu.Unlock()
		var filters map[string][]string
		if err := json.Unmarshal([]byte(r.URL.Query().Get("filters")), &filters); err != nil || !slices.Equal(filters["type"], []string{"container"}) {
			f.t.Errorf("events filters %q", r.URL.Query().Get("filters"))
		}
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		var s chan []byte
		select {
		case s = <-f.streams:
		case <-r.Context().Done():
			return
		}
		for {
			select {
			case b, ok := <-s:
				if !ok {
					return // the stream ends
				}
				_, _ = w.Write(append(b, '\n'))
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
		}
	default:
		http.NotFound(w, r)
	}
}

func id(name string) string { return name + strings.Repeat("0", 64-len(name)) }

func event(name, action string, at time.Time, attrs ...string) []byte {
	a := map[string]string{"name": name, "image": "app:1", "API_KEY": "never-sent"}
	for i := 0; i+1 < len(attrs); i += 2 {
		a[attrs[i]] = attrs[i+1]
	}
	b, _ := json.Marshal(map[string]any{"Type": "container", "Action": action, "Actor": map[string]any{"ID": id(name), "Attributes": a}, "time": at.Unix(), "timeNano": at.UnixNano()})
	return b
}

// fakeSkirl records posts, and can be down.
type fakeSkirl struct {
	mu    sync.Mutex
	down  bool
	posts []string // event:container
	urls  []string
	auth  []string
	raw   []string
}

func (s *fakeSkirl) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down {
		http.Error(w, "down", http.StatusBadGateway)
		return
	}
	b, _ := io.ReadAll(r.Body)
	var n Notice
	_ = json.Unmarshal(b, &n)
	s.posts = append(s.posts, n.Event+":"+n.Container)
	s.urls = append(s.urls, r.URL.String())
	s.auth = append(s.auth, r.Header.Get("Authorization"))
	s.raw = append(s.raw, string(b))
}

func (s *fakeSkirl) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.posts)
}

func (s *fakeSkirl) setDown(v bool) {
	s.mu.Lock()
	s.down = v
	s.mu.Unlock()
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestWatcherEndToEnd(t *testing.T) {
	docker, dsrv := newFakeDocker(t)
	skirl := &fakeSkirl{}
	ssrv := httptest.NewServer(http.HandlerFunc(skirl.serve))
	defer ssrv.Close()
	s, err := Load(env(map[string]string{"SKIRL_URL": ssrv.URL + "/docker", "SKIRL_TOKEN": fakeToken, "DOCKER_HOST": "tcp://" + strings.TrimPrefix(dsrv.URL, "http://"), "EXCLUDE": "skip-*"}))
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(s.DockerHost)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, err := client.Negotiate(ctx)
	if err != nil || d.Asked != "1.57" {
		t.Fatalf("%+v %v", d, err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sender := NewSender(s, log, "test")
	sender.FirstWait, sender.MaxWait = 10*time.Millisecond, 40*time.Millisecond
	go sender.Run(ctx)
	w := &Watcher{Docker: client, Settings: s, Sender: sender, Log: log, Self: id("skirl-docker")}
	go func() { _ = w.Run(ctx, "pve01") }()

	now := time.Now()
	first := make(chan []byte, 16)
	docker.streams <- first
	first <- event("web", "start", now)
	first <- event("web", "die", now.Add(time.Second), "exitCode", "1", "execDuration", "1")
	first <- event("skip-me", "die", now.Add(2*time.Second), "exitCode", "1")
	first <- event("skirl-docker", "die", now.Add(2*time.Second), "exitCode", "1")
	first <- event("quiet", "die", now.Add(2*time.Second), "exitCode", "1", "skirl.notify", "false")
	last := event("web2", "die", now.Add(3*time.Second), "exitCode", "2")
	first <- last
	until(t, "two crashes", func() bool { return len(skirl.got()) == 2 })
	if got := skirl.got(); !slices.Equal(got, []string{"crash:web", "crash:web2"}) {
		t.Fatalf("%v", got)
	}
	// The stream ends; it connects again from the last event, which the
	// daemon sends again: not posted twice.
	second := make(chan []byte, 16)
	docker.streams <- second
	close(first)
	second <- last
	second <- event("web3", "die", now.Add(4*time.Second), "exitCode", "3")
	until(t, "the third crash", func() bool { return len(skirl.got()) == 3 })
	time.Sleep(100 * time.Millisecond)
	if got := skirl.got(); !slices.Equal(got, []string{"crash:web", "crash:web2", "crash:web3"}) {
		t.Fatalf("%v", got)
	}
	docker.mu.Lock()
	since := slices.Clone(docker.since)
	methods := slices.Clone(docker.methods)
	docker.mu.Unlock()
	if len(since) < 2 || since[1] != fmt.Sprintf("%d.%09d", now.Add(3*time.Second).Unix(), now.Add(3*time.Second).Nanosecond()) {
		t.Errorf("since %v", since)
	}
	for _, m := range methods {
		if m != http.MethodGet {
			t.Errorf("a %s request", m)
		}
	}
	skirl.mu.Lock()
	defer skirl.mu.Unlock()
	for i, u := range skirl.urls {
		if u != "/docker?template=docker&events=crash,oom,unhealthy,recovered,restart_loop" || skirl.auth[i] != "Bearer "+fakeToken {
			t.Errorf("posted to %s with %q", u, skirl.auth[i])
		}
		if strings.Contains(skirl.raw[i], "never-sent") || strings.Contains(skirl.raw[i], "API_KEY") {
			t.Errorf("a label or the environment was sent: %s", skirl.raw[i])
		}
	}
}

// While Skirl cannot be reached the notices wait, and arrive once it is
// back, in order, each once.
func TestSenderOutage(t *testing.T) {
	skirl := &fakeSkirl{down: true}
	srv := httptest.NewServer(http.HandlerFunc(skirl.serve))
	defer srv.Close()
	var logs bytes.Buffer
	s := &Sender{Target: srv.URL + "/docker", Token: fakeToken, Log: slog.New(slog.NewTextHandler(&logs, nil)), HTTP: srv.Client(),
		QueueMax: 100, FirstWait: 5 * time.Millisecond, MaxWait: 20 * time.Millisecond, wake: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	for i := range 5 {
		s.Add(Notice{Event: Crash, Container: fmt.Sprintf("c%d", i)})
	}
	time.Sleep(100 * time.Millisecond)
	if len(skirl.got()) != 0 || s.Pending() != 5 {
		t.Fatalf("%v %d", skirl.got(), s.Pending())
	}
	skirl.setDown(false)
	until(t, "all five", func() bool { return s.Pending() == 0 })
	if got := skirl.got(); !slices.Equal(got, []string{"crash:c0", "crash:c1", "crash:c2", "crash:c3", "crash:c4"}) {
		t.Fatalf("%v", got)
	}
	if strings.Count(logs.String(), "cannot send to Skirl") != 1 || strings.Contains(logs.String(), fakeToken) {
		t.Errorf("one warning, no token: %s", logs.String())
	}
}

func TestSenderKeepsTheLastHundred(t *testing.T) {
	s := &Sender{QueueMax: 100, wake: make(chan struct{}, 1)}
	for i := range 130 {
		s.Add(Notice{Container: fmt.Sprint(i)})
	}
	if s.Pending() != 100 || s.queue[0].n.Container != "30" || s.dropped != 30 {
		t.Errorf("%d %s %d", s.Pending(), s.queue[0].n.Container, s.dropped)
	}
	// One sent while the oldest were dropped: only it is taken off.
	sent := s.queue[0].id
	for i := range 5 {
		s.Add(Notice{Container: fmt.Sprint("late", i)})
	}
	s.take(sent)
	if s.Pending() != 100 || s.queue[0].n.Container != "35" {
		t.Errorf("took the wrong one: %d %s", s.Pending(), s.queue[0].n.Container)
	}
}

func TestPickVersion(t *testing.T) {
	for _, c := range []struct{ daemon, min, want, err string }{
		{"1.57", "1.40", "1.57", ""},
		{"1.55", "1.40", "1.55", ""},
		{"1.60", "1.44", "1.57", ""}, // newer than tested: ask for the newest tested
		{"1.41", "1.12", "1.41", ""},
		{"1.40", "1.12", "", "needs 1.41"},
		{"1.70", "1.60", "", "no longer accepts API 1.57"},
		{"", "", "", "does not say"},
	} {
		got, err := pickVersion(c.daemon, c.min)
		if got != c.want || (c.err == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s/%s: %q %v", c.daemon, c.min, got, err)
		}
	}
}

func TestSelfIDFromMountinfo(t *testing.T) {
	line := "1234 1200 0:44 /var/lib/docker/containers/" + id("abc") + "/hostname /etc/hostname rw,relatime - ext4 /dev/sda1 rw\n"
	if m := containerMount.FindStringSubmatch(line); m == nil || m[1] != id("abc") {
		t.Errorf("%v", m)
	}
}

// The daemon's stream is not strictly in time order: removing three
// containers at once (docker rm -f a b c, in CI on Docker 29.10), the kill
// of one came after the die of another, a millisecond older. Each is
// handled: a lost kill would make a stop a crash.
func TestWatcherTakesEventsOutOfTimeOrder(t *testing.T) {
	docker, dsrv := newFakeDocker(t)
	skirl := &fakeSkirl{}
	ssrv := httptest.NewServer(http.HandlerFunc(skirl.serve))
	defer ssrv.Close()
	s, err := Load(env(map[string]string{"SKIRL_URL": ssrv.URL + "/docker", "SKIRL_TOKEN": fakeToken, "DOCKER_HOST": "tcp://" + strings.TrimPrefix(dsrv.URL, "http://")}))
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(s.DockerHost)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := client.Negotiate(ctx); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sender := NewSender(s, log, "test")
	sender.FirstWait, sender.MaxWait = 10*time.Millisecond, 40*time.Millisecond
	go sender.Run(ctx)
	w := &Watcher{Docker: client, Settings: s, Sender: sender, Log: log}
	go func() { _ = w.Run(ctx, "pve01") }()

	now := time.Now()
	stream := make(chan []byte, 16)
	docker.streams <- stream
	stream <- event("x", "start", now)
	stream <- event("y", "start", now)
	stream <- event("y", "die", now.Add(3*time.Second), "exitCode", "1")
	stream <- event("x", "kill", now.Add(3*time.Second-time.Millisecond), "signal", "9")
	stream <- event("x", "die", now.Add(3*time.Second+time.Millisecond), "exitCode", "137")
	stream <- event("z", "die", now.Add(4*time.Second), "exitCode", "4")
	until(t, "the crashes", func() bool { return len(skirl.got()) == 2 })
	time.Sleep(100 * time.Millisecond)
	if got := skirl.got(); !slices.Equal(got, []string{"crash:y", "crash:z"}) {
		t.Fatalf("%v: x was removed (a kill, then its die), not crashed", got)
	}
}
