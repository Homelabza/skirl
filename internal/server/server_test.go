// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

var testWeb = fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>skirl</title>")}}

// newTestServer builds a full server (store, hub, API) on a temp data dir.
func newTestServer(t *testing.T, dataDir string) *Server {
	t.Helper()
	s, err := New(Config{DataDir: dataDir, Mode: ModeSelfHosted}, testWeb, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

func TestNewServesEmbeddedWebApp(t *testing.T) {
	s := newTestServer(t, t.TempDir())
	ts := httptest.NewServer(s.http.Handler)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "<title>skirl</title>") {
		t.Fatalf("status %d body %q", resp.StatusCode, body)
	}
}

func TestNewUsesDevProxy(t *testing.T) {
	vite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "vite dev server")
	}))
	defer vite.Close()
	dev, _ := url.Parse(vite.URL)

	// No web FS at all: with DevWeb set it must not be needed.
	s, err := New(Config{DevWeb: dev, DataDir: t.TempDir()}, nil, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rec := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/src/App.tsx", nil))
	if rec.Body.String() != "vite dev server" {
		t.Fatalf("body %q, want the dev server's response", rec.Body.String())
	}
}

func TestNewFailsWithoutWebApp(t *testing.T) {
	if _, err := New(Config{DataDir: t.TempDir()}, fstest.MapFS{}, discardLogger()); err == nil {
		t.Fatal("expected an error for a web FS without index.html")
	}
}

func TestNewRefusesDatabaseURL(t *testing.T) {
	_, err := New(Config{DataDir: t.TempDir(), DatabaseURL: "postgres://u:secret@db/skirl"}, testWeb, discardLogger())
	if err == nil || !strings.Contains(err.Error(), "--database-url") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v; want a refusal that does not echo the URL", err)
	}
}

func TestNewMountsTheAPI(t *testing.T) {
	dataDir := t.TempDir()
	s := newTestServer(t, dataDir)
	h := s.http.Handler
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mytopic", strings.NewReader("Disk full")))
	if rec.Code != 403 {
		t.Fatalf("anonymous publish on a fresh install: %d %s; want 403", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mytopic", strings.NewReader("Disk full"))
	req.Header.Set("Authorization", "Bearer "+adminToken(t, s))
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"message":"Disk full"`) {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/setup/state", nil))
	if rec.Body.String() != `{"needs_admin":false,"token_required":false,"completed":false}`+"\n" {
		t.Fatalf("setup state: %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/health", nil))
	if rec.Body.String() != `{"healthy":true}`+"\n" {
		t.Fatalf("health: %s", rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dataDir, DatabaseFile)); err != nil {
		t.Fatalf("database not in the data dir: %v", err)
	}
}

func TestServeDrainsInFlightRequests(t *testing.T) {
	started := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, "finished")
	})
	s := newServer(Config{}, h, discardLogger())
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, ln) }()

	type result struct {
		body string
		err  error
	}
	got := make(chan result, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			got <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		got <- result{string(b), err}
	}()

	<-started
	cancel() // like SIGTERM arriving mid-request

	r := <-got
	if r.err != nil || r.body != "finished" {
		t.Fatalf("in-flight request: body %q, err %v; want it to complete", r.body, r.err)
	}
	if err := <-served; err != nil {
		t.Fatalf("Serve returned %v", err)
	}
	if resp, err := http.Get("http://" + ln.Addr().String() + "/"); err == nil {
		resp.Body.Close()
		t.Fatal("server still accepting connections after shutdown")
	}
}

func TestServeClosesConnectionsAfterDrainTimeout(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	started := make(chan struct{})
	h := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(started)
		<-release
	})
	s := newServer(Config{}, h, discardLogger())
	s.drain = 100 * time.Millisecond
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, ln) }()
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err == nil {
			resp.Body.Close()
		}
	}()

	<-started
	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after the drain timeout")
	}
}

func TestRunLogsStartupLine(t *testing.T) {
	var buf bytes.Buffer
	dataDir := filepath.Join(t.TempDir(), "nested", "data")
	cfg := Config{
		Listen:  "127.0.0.1:0",
		DataDir: dataDir,
		Mode:    ModeSelfHosted,
		Build:   BuildInfo{Version: "1.2.3"},
	}
	s, err := New(cfg, testWeb, slog.New(slog.NewTextHandler(&buf, nil)))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Run still listens, logs and then shuts straight down.
	if err := s.Run(ctx); err != nil {
		t.Fatal(err)
	}

	logLines := strings.Split(buf.String(), "\n")
	for _, want := range []string{`msg="skirl started"`, "listen=127.0.0.1:", "data_dir=" + dataDir, "version=1.2.3", "mode=selfhosted"} {
		if !strings.Contains(logLines[0], want) {
			t.Errorf("startup line %q lacks %q", logLines[0], want)
		}
	}
	// Then, while nobody has an account, the setup token, once (AUTH4).
	if !strings.Contains(logLines[1], "level=WARN") || !strings.Contains(logLines[1], "no admin account yet: the setup wizard asks for this setup token") ||
		!regexp.MustCompile(`setup_token=[0-9a-f]{64}$`).MatchString(logLines[1]) {
		t.Errorf("second line %q is not the no-admin warning with the setup token", logLines[1])
	}
	if s.setup.made != "" {
		t.Error("the server still holds the token it printed")
	}
	if fi, err := os.Stat(dataDir); err != nil || !fi.IsDir() {
		t.Fatalf("data dir not created: %v", err)
	}
}

func TestShutdownEndsSubscriptionsQuickly(t *testing.T) {
	s := newTestServer(t, t.TempDir())
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, ln) }()

	req, _ := http.NewRequest(http.MethodGet, "http://"+ln.Addr().String()+"/t/json", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken(t, s))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil { // the open event
		t.Fatal(err)
	}

	start := time.Now()
	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve waited on an open subscription")
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("shutdown took %v with one open stream", time.Since(start))
	}
}

func TestRestartKeepsStoredMessages(t *testing.T) {
	dataDir := t.TempDir()
	s := newTestServer(t, dataDir)
	tok := adminToken(t, s)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/t", strings.NewReader("survives"))
	req.Header.Set("Authorization", "Bearer "+tok)
	s.http.Handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("publish: %d", rec.Code)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2 := newTestServer(t, dataDir) // users and tokens survive too
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/t/json?poll=1", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	s2.http.Handler.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"message":"survives"`) {
		t.Fatalf("after restart: %q", rec.Body)
	}
}

func TestPruneOnceDeletesExpiredMessages(t *testing.T) {
	s := newTestServer(t, t.TempDir())
	ctx := context.Background()
	ws, _ := s.store.DefaultWorkspace(ctx)
	topic, _, _ := s.store.CreateTopic(ctx, store.Topic{WorkspaceID: ws.ID, Name: "t", CreatedAt: 1}, 0)
	for id, expires := range map[string]int64{"expiredaaaaa": 1, "currentaaaaa": time.Now().Add(time.Hour).Unix()} {
		m := &store.Message{ID: id, WorkspaceID: ws.ID, TopicID: topic.ID, Time: 1, Expires: expires, Body: "x", Priority: 3}
		if err := s.store.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	s.pruneOnce(ctx)
	plan, err := s.store.PlanReplay(ctx, store.MessageQuery{TopicIDs: []int64{topic.ID}, Since: store.Since{Kind: store.SinceAll}})
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	_ = s.store.Replay(ctx, plan, func(m *store.Message) error {
		left = append(left, m.ID)
		return nil
	})
	if len(left) != 1 || left[0] != "currentaaaaa" {
		t.Fatalf("left %v", left)
	}
}

func TestRunFailsWhenPortTaken(t *testing.T) {
	ln := listen(t)
	defer ln.Close()
	s := newServer(Config{Listen: ln.Addr().String(), DataDir: t.TempDir()}, http.NotFoundHandler(), discardLogger())
	if err := s.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "listen") {
		t.Fatalf("err = %v, want a listen error", err)
	}
}

func TestPrepareDataDir(t *testing.T) {
	t.Run("creates missing directories", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "a", "b")
		got, err := prepareDataDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got != dir {
			t.Errorf("got %q, want %q", got, dir)
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) != 0 {
			t.Errorf("write check left files behind: %v", entries)
		}
	})
	t.Run("returns an absolute path", func(t *testing.T) {
		t.Chdir(t.TempDir())
		got, err := prepareDataDir("./data")
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsAbs(got) {
			t.Errorf("%q is not absolute", got)
		}
	})
	t.Run("path is a file", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := prepareDataDir(f); err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("not writable", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("permission bits are not enforced here")
		}
		dir := filepath.Join(t.TempDir(), "ro")
		if err := os.Mkdir(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		_, err := prepareDataDir(dir)
		if err == nil || !strings.Contains(err.Error(), "not writable") {
			t.Fatalf("err = %v, want 'not writable'", err)
		}
	})
}

func TestParseMode(t *testing.T) {
	for _, ok := range []string{"selfhosted", "cloud"} {
		if m, err := ParseMode(ok); err != nil || string(m) != ok {
			t.Errorf("ParseMode(%q) = %q, %v", ok, m, err)
		}
	}
	for _, bad := range []string{"", "Cloud", "self-hosted"} {
		if _, err := ParseMode(bad); err == nil {
			t.Errorf("ParseMode(%q) accepted", bad)
		}
	}
}

// adminToken creates the first admin on s and returns a full-rights token.
func adminToken(t *testing.T, s *Server) string {
	t.Helper()
	ctx := context.Background()
	u, err := s.auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "admin", Password: "admin-password"})
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := s.auth.CreateToken(ctx, auth.NewToken{UserID: u.ID, Name: "tests", Read: true, Publish: true})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}
