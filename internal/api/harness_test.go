// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/attach"
	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

var testNow = time.Unix(1_795_000_000, 0)

type harness struct {
	t           *testing.T
	h           *Handler
	mux         *http.ServeMux
	store       store.Store
	hub         *hub.Hub
	ws          int64
	streamsDone chan struct{}
	closeOnce   sync.Once
	// adminToken is sent with every request unless the request sets its
	// own Authorization header ("" sends none). Empty with a mock store.
	adminToken string
	admin      store.User
	// dbPath is the SQLite file of a real store ("" with a mock).
	dbPath string
	// srv is mux with every answer's headers (Handler.Headers), as
	// internal/server serves it; do and serve use it.
	srv http.Handler
}

// harnessConfig is the Handler's Config plus harness-only settings.
type harnessConfig struct {
	Config
	// wrap, if set, wraps the real SQLite store; the admin is still created.
	wrap func(store.Store) store.Store
	// pushTo, if set, starts web push sending to this fake push service
	// (host:port), which the allow-list then accepts.
	pushTo string
	// overrides are the settings given "on the command line".
	overrides settings.Overrides
	// diag, if set, changes the server checks' config.
	diag func(*diagnostics.Config)
	// params, if set, are the password hash's (fastParams otherwise).
	params *auth.Params
}

type option func(*harnessConfig)

func withStore(s store.Store) option       { return func(c *harnessConfig) { c.Store = s } }
func withKeepalive(d time.Duration) option { return func(c *harnessConfig) { c.Keepalive = d } }
func withHub(h *hub.Hub) option            { return func(c *harnessConfig) { c.Hub = h } }
func withLog(l *slog.Logger) option        { return func(c *harnessConfig) { c.Log = l } }
func withStoreWrapper(fn func(store.Store) store.Store) option {
	return func(c *harnessConfig) { c.wrap = fn }
}
func withOverrides(ov settings.Overrides) option { return func(c *harnessConfig) { c.overrides = ov } }
func withDiagnostics(fn func(*diagnostics.Config)) option {
	return func(c *harnessConfig) { c.diag = fn }
}
func withBuild(b BuildInfo) option        { return func(c *harnessConfig) { c.Build = b } }
func withNow(now func() time.Time) option { return func(c *harnessConfig) { c.Now = now } }

// withWorkerBuild is the web app's build, as internal/server reads it from
// build.json, for the API and the server checks.
func withWorkerBuild(b string) option {
	return func(c *harnessConfig) {
		c.WorkerBuild = b
		prev := c.diag
		c.diag = func(dc *diagnostics.Config) {
			dc.WorkerBuild = b
			if prev != nil {
				prev(dc)
			}
		}
	}
}
func withLimits(l ratelimit.Config) option {
	return func(c *harnessConfig) { c.Limits = ratelimit.New(l, func() time.Time { return testNow }) }
}

// fastParams keeps password hashing quick in tests.
var fastParams = auth.Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

// withParams hashes passwords with p instead.
func withParams(p auth.Params) option { return func(c *harnessConfig) { c.params = &p } }

// noLimits switches the rate limits off, failed logins included, so tests
// can fail as often as they like.
func noLimits() ratelimit.Config {
	c := ratelimit.DefaultConfig()
	c.Disabled, c.FailedLogins = true, 0
	return c
}

// newHarness wires a Handler to a temp-dir SQLite store with an admin and
// their token (unless the store is replaced by a mock, which serves public
// topics to anonymous callers), a hub and a stub web app that answers
// "web app".
func newHarness(t *testing.T, opts ...option) *harness {
	t.Helper()
	return buildHarness(t, true, opts...)
}

// newBareHarness is newHarness without any user: a fresh install.
func newBareHarness(t *testing.T, opts ...option) *harness {
	t.Helper()
	return buildHarness(t, false, opts...)
}

func buildHarness(t *testing.T, withAdmin bool, opts ...option) *harness {
	t.Helper()
	var h *Handler // made below; the server checks' Done hook calls it
	hc := harnessConfig{Config: Config{
		Hub:         hub.New(0),
		Log:         slog.New(slog.DiscardHandler),
		WorkspaceID: 1,
		Web: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "web app")
		}),
		Now: func() time.Time { return testNow },
	}}
	for _, o := range opts {
		o(&hc)
	}
	if hc.Limits == nil {
		withLimits(noLimits())(&hc)
	}
	cfg := &hc.Config
	real := cfg.Store == nil
	dbPath := ""
	var db *store.SQLite
	if real {
		dbPath = filepath.Join(t.TempDir(), "skirl.db")
		s, err := store.OpenSQLite(context.Background(), dbPath)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		ws, err := s.DefaultWorkspace(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		cfg.Store, cfg.WorkspaceID, db = s, ws.ID, s
		if hc.wrap != nil {
			cfg.Store = hc.wrap(s)
		}
		if cfg.Access == nil {
			cfg.Access = s // as internal/server wires it
		}
	}
	if real {
		live, err := settings.Load(context.Background(), cfg.Store, cfg.WorkspaceID, hc.overrides, cfg.Log)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Settings = live
		st := cfg.Store
		dc := diagnostics.Config{Store: st, WorkspaceID: cfg.WorkspaceID, Engine: "SQLite", Location: "skirl.db",
			Reach: func(context.Context, string) error { return nil }, Hosts: []string{"fcm.googleapis.com"},
			CheckKeys: func(context.Context) error { return nil }, Now: cfg.Now,
			WorkerBuild: cfg.WorkerBuild, PreviousKey: func() string { return h.push.PreviousKey() },
			Requests: func() diagnostics.RequestRefusals { return h.RequestRefusals() },
			Done:     func(diagnostics.Run) { h.DiagnosticsDone() }} // as internal/server wires it
		if hc.diag != nil {
			hc.diag(&dc)
		}
		cfg.Diagnostics = diagnostics.New(dc)
	}
	params := &fastParams
	if hc.params != nil {
		params = hc.params
	}
	ac := auth.Config{Store: cfg.Store, WorkspaceID: cfg.WorkspaceID, Params: params, Limits: cfg.Limits, Now: cfg.Now}
	if live := cfg.Settings; live != nil { // as internal/server wires it
		ac.TopicDefaults = func() (int, string) { d := live.Get().Defaults; return d.RetentionDays, d.Visibility }
		ac.TopicGrouping = func() store.Grouping { return live.Get().Grouping }
		ac.LockAfter = func() time.Duration { return live.Get().SignIn.LockAfter }
	}
	cfg.Auth = auth.NewService(ac)
	if cfg.Attach == nil && real {
		limits := settings.DefaultMessages
		if live := cfg.Settings; live != nil {
			limits = func() settings.Messages { return live.Get().Messages }
		}
		files, err := attach.New(attach.Config{Dir: filepath.Join(t.TempDir(), "attachments"), Store: cfg.Store,
			WorkspaceID: cfg.WorkspaceID, Limits: limits, Now: cfg.Now})
		if err != nil {
			t.Fatal(err)
		}
		cfg.Attach = files
		db.SetFileLinks(files.Link) // as internal/server wires it
	}
	if cfg.Templates == nil {
		cfg.Templates = tmpl.New(tmpl.Funcs{Map: funcs.Map, Printable: funcs.Printable})
	}
	if hc.pushTo != "" {
		cfg.Push = newTestPush(t, cfg, hc.pushTo, func(id int64) { h.NotifyTopics(id) }, func(id int64) { h.DeliveriesChanged(id) })
	}
	done := make(chan struct{})
	cfg.StreamsDone = done
	h = New(*cfg)
	mux := http.NewServeMux()
	h.Register(mux)
	mux.Handle("/", h.Fallback(cfg.Web))
	hs := &harness{t: t, h: h, mux: mux, srv: h.Headers(mux), store: cfg.Store, hub: cfg.Hub, ws: cfg.WorkspaceID, streamsDone: done, dbPath: dbPath}
	if real && withAdmin {
		ctx := context.Background()
		admin, err := cfg.Auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "admin", Password: "admin-password"})
		if err != nil {
			t.Fatal(err)
		}
		tok, _, err := cfg.Auth.CreateToken(ctx, auth.NewToken{UserID: admin.ID, Name: "tests", Read: true, Publish: true})
		if err != nil {
			t.Fatal(err)
		}
		hs.admin, hs.adminToken = admin, tok
	}
	t.Cleanup(hs.shutdown)
	return hs
}

// authorize adds the admin token unless the header map says otherwise.
func (hs *harness) authorize(req *http.Request, header map[string]string) {
	if v, ok := header["Authorization"]; ok {
		if v == "" {
			req.Header.Del("Authorization")
		}
		return
	}
	if hs.adminToken != "" {
		req.Header.Set("Authorization", "Bearer "+hs.adminToken)
	}
}

// setProxy changes the proxy settings as an admin would.
func (hs *harness) setProxy(p ratelimit.Proxy) {
	hs.t.Helper()
	trusted := make([]string, len(p.Trusted))
	for i, t := range p.Trusted {
		trusted[i] = settings.FormatPrefix(t)
	}
	if err := hs.h.settings.SetProxy(context.Background(), p.Enabled, trusted, true, "test"); err != nil {
		hs.t.Fatal(err)
	}
}

func (hs *harness) shutdown() { hs.closeOnce.Do(func() { close(hs.streamsDone) }) }

// serve starts a real HTTP server for streaming tests, and the watch that
// ends streams when access ends (as internal/server runs it). Its cleanup
// ends every stream first: httptest.Server.Close waits for open requests,
// and a subscription only ends on shutdown or when the client leaves.
func (hs *harness) serve() *httptest.Server {
	srv := httptest.NewServer(hs.srv)
	ctx, stopWatch := context.WithCancel(context.Background())
	go hs.h.RunAccessWatch(ctx)
	hs.t.Cleanup(func() {
		stopWatch()
		hs.shutdown()
		srv.Close()
	})
	return srv
}

// do sends a request through the mux and returns the recorder.
func (hs *harness) do(method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	hs.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	hs.authorize(req, header)
	rec := httptest.NewRecorder()
	hs.srv.ServeHTTP(rec, req)
	return rec
}

// publish posts body to topic and decodes the response.
func (hs *harness) publish(topic, body string, header map[string]string) map[string]any {
	hs.t.Helper()
	rec := hs.do(http.MethodPost, "/"+topic, body, header)
	if rec.Code != http.StatusOK {
		hs.t.Fatalf("publish to %s: %d %s", topic, rec.Code, rec.Body)
	}
	return decode(hs.t, rec.Body.Bytes())
}

func decode(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("not JSON: %q: %v", b, err)
	}
	return m
}

// lines splits a poll response body into decoded JSON objects.
func lines(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(body), "\n") {
		if l != "" {
			out = append(out, decode(t, []byte(l)))
		}
	}
	return out
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, status, code int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type %q", ct)
	}
	m := decode(t, rec.Body.Bytes())
	if m["code"] != float64(code) || m["http"] != float64(status) || m["error"] == "" {
		t.Fatalf("error body %v, want code %d", m, code)
	}
}
