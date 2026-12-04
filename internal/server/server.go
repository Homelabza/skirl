// SPDX-License-Identifier: AGPL-3.0-only

// Package server wires Skirl together: data directory, store, hub, API and
// web app routes, request logging, the pruner, and graceful shutdown.
package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/homelabza/skirl/internal/api"
	"github.com/homelabza/skirl/internal/attach"
	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/lockfile"
	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/webui"
)

const (
	// DrainTimeout is how long in-flight requests get to finish after a
	// shutdown signal before remaining connections are closed.
	DrainTimeout = 10 * time.Second
	// PruneInterval is how often expired messages and sessions are deleted.
	PruneInterval = 10 * time.Minute
	// AttachmentsDir holds uploaded files, in the data directory.
	AttachmentsDir = "attachments"
	// SweepInterval is how often idle rate-limit state and expired password
	// cache entries are dropped.
	SweepInterval = 5 * time.Minute
	// TestDeliveryLife is how long the delivery log keeps test
	// notifications (seconds).
	TestDeliveryLife = 7 * 24 * 60 * 60
	// DatabaseFile is the SQLite file inside the data directory.
	DatabaseFile = "skirl.db"
	// BackupsDir holds the copies taken before migrations, in the data
	// directory (docs/specs/R1.md, section 1).
	BackupsDir = "backups"
	// LockFile is held by a running server, in the data directory.
	LockFile = "skirl.lock"
)

// ErrDataDirInUse: a server is running on the data directory.
var ErrDataDirInUse = errors.New("a skirl server is using this data directory")

// LockDataDir takes the running server's lock on a data directory, or
// returns ErrDataDirInUse. The operating system drops it when the process
// ends, so a crash leaves no stale lock.
func LockDataDir(dir string) (release func() error, err error) {
	release, err = lockfile.Lock(filepath.Join(dir, LockFile))
	if errors.Is(err, lockfile.ErrLocked) {
		return nil, fmt.Errorf("%s: %w", dir, ErrDataDirInUse)
	}
	return release, err
}

// openStore opens the data directory's database, copying it into
// BackupsDir before any migration (docs/specs/R1.md, section 1).
func openStore(ctx context.Context, dataDir, version string, log *slog.Logger) (*store.SQLite, error) {
	return store.OpenSQLiteWith(ctx, filepath.Join(dataDir, DatabaseFile), store.OpenOptions{
		BackupDir: filepath.Join(dataDir, BackupsDir), Version: version, Log: log,
	})
}

// Server is a configured Skirl server, not yet listening.
type Server struct {
	cfg        Config
	log        *slog.Logger
	http       *http.Server
	drain      time.Duration
	pruneEvery time.Duration
	dataDir    string
	store      store.Store // nil in handler-only test servers
	ws         int64
	auth       *auth.Service
	limits     *ratelimit.Limiter
	push       *push.Service // nil in handler-only test servers
	files      *attach.Service
	handler    *api.Handler // nil in handler-only test servers
	diag       *diagnostics.Runner
	setup      setupToken
	// diagFirst is how long after the start the first scheduled run of the
	// server checks waits.
	diagFirst time.Duration

	streamsDone chan struct{} // closed on shutdown: ends every subscription
	endStreams  sync.Once
	closeOnce   sync.Once
	closeErr    error
}

// New prepares the data directory, opens the database (applying any pending
// migrations) and builds the routes. webFS is the built web app (see package
// web); it is not used when cfg.DevWeb is set. Run serves and then releases
// everything; a Server that is never run must be closed with Close.
func New(cfg Config, webFS fs.FS, log *slog.Logger) (*Server, error) {
	if cfg.DatabaseURL != "" {
		return nil, errors.New("--database-url: PostgreSQL is not supported yet; leave it empty to use SQLite in the data dir")
	}
	dataDir, err := prepareDataDir(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	makePrivate(dataDir, log)
	unlock, err := LockDataDir(dataDir)
	if err != nil {
		return nil, fmt.Errorf("%w: stop it first, or give this one another --data-dir", err)
	}
	ctx := context.Background()
	st, err := openStore(ctx, dataDir, cfg.Build.Version, log)
	if err != nil {
		_ = unlock()
		return nil, err
	}
	st.OnClose(unlock)
	ws, err := st.DefaultWorkspace(ctx)
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("default workspace: %w", err)
	}
	limits, err := loadLimits(ctx, st, ws.ID, cfg.NoRateLimit)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	live, err := settings.Load(ctx, st, ws.ID, overrides(cfg), log)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	setup, err := prepareSetup(ctx, st, ws.ID, cfg.SetupToken, time.Now())
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	web, err := webHandler(cfg, webFS, func() bool { return live.Get().Messages.ExternalImages }, log)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	// The build every device's service worker should be: the embedded web
	// app's (docs/specs/T5.md, section 2). Unknown with --dev-web, whose
	// worker comes from the Vite dev server.
	workerBuild := ""
	if cfg.DevWeb == nil {
		workerBuild = webui.Build(webFS)
	}
	authSvc := auth.NewService(auth.Config{Store: st, WorkspaceID: ws.ID, Limits: limits, Log: log, Now: sessionClock(),
		TopicDefaults: func() (int, string) { d := live.Get().Defaults; return d.RetentionDays, d.Visibility },
		TopicGrouping: func() store.Grouping { return live.Get().Grouping },
		LockAfter:     func() time.Duration { return live.Get().SignIn.LockAfter }})
	keys, err := push.LoadKeys(ctx, st, ws.ID)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	// The pair before the current one, while devices are still on it
	// (SEC3 DEV3).
	prevKeys, err := push.LoadPreviousKeys(ctx, st, ws.ID)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	var handler *api.Handler
	// One hub: the API's streams, and the access generation pushes on
	// their way check (SEC3, AUTHZ4).
	streams := hub.New(0)
	// The real clocks; the end-to-end build can move them (clock_e2e.go).
	apiNow, pushClock := messageClocks()
	pushSvc := push.New(push.Config{
		Store: st, Auth: authSvc, Keys: keys, PreviousKeys: prevKeys, WorkspaceID: ws.ID, Log: log.With("part", "push"),
		Clock:             pushClock,
		DevicesChanged:    func(userID int64) { handler.DevicesChanged(userID) },
		DeliveriesChanged: func(userID int64) { handler.DeliveriesChanged(userID) },
		AccessGeneration:  streams.Generation,
		ImagePath:         func(a *store.Attachment, until time.Time) string { return handler.SignedFilePath(a, until) },
	})

	diag := diagnostics.New(diagnostics.Config{
		Store: st, WorkspaceID: ws.ID, Engine: "SQLite", Location: filepath.Join(dataDir, DatabaseFile),
		Reach: pushSvc.Reach, ReachError: push.ReachError, Hosts: push.ReachHosts,
		Private:     func() string { return PrivacyProblem(dataDir) },
		CheckKeys:   func(ctx context.Context) error { return push.CheckVAPID(ctx, st, ws.ID) },
		WorkerBuild: workerBuild,
		PreviousKey: pushSvc.PreviousKey,
		Refusals:    func() []diagnostics.Refusal { return handler.FeedRefusals() },
		Requests:    func() diagnostics.RequestRefusals { return handler.RequestRefusals() },
		Proxy: func() diagnostics.ProxyTrust {
			v := live.Get()
			return diagnostics.ProxyTrust{Enabled: v.ProxyEnabled, Trusted: v.ProxyTrusted, LockedBy: cfg.LockedBy["proxy_trusted"]}
		},
		Done: func(diagnostics.Run) { handler.DiagnosticsDone() },
		Log:  log.With("part", "diagnostics"),
	})

	files, err := attach.New(attach.Config{Dir: filepath.Join(dataDir, AttachmentsDir), Store: st, WorkspaceID: ws.ID,
		Limits: func() settings.Messages { return live.Get().Messages }, Log: log.With("part", "attachments")})
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	// The database holds files' keys; their links are the files' names
	// (SEC2 DATA4).
	st.SetFileLinks(files.Link)

	streamsDone := make(chan struct{})
	handler = api.New(api.Config{
		Now:            apiNow,
		Store:          st,
		Hub:            streams,
		Auth:           authSvc,
		Limits:         limits,
		Push:           pushSvc,
		Attach:         files,
		Templates:      TemplateEngine(),
		Settings:       live,
		Diagnostics:    diag,
		Build:          api.BuildInfo{Version: cfg.Build.Version, Commit: cfg.Build.Commit, Date: cfg.Build.Date},
		StartedAt:      time.Now(),
		DBPath:         filepath.Join(dataDir, DatabaseFile),
		SetupTokenHash: setup.hash,
		LockedBy:       cfg.LockedBy,
		Log:            log,
		WorkspaceID:    ws.ID,
		Web:            web,
		WorkerBuild:    workerBuild,
		StreamsDone:    streamsDone,
		Access:         st,
	})
	mux := http.NewServeMux()
	handler.Register(mux)
	mux.Handle("/", handler.Fallback(web)) // the web app answers everything else

	// Every answer's own headers: nosniff, HSTS when on (api.Headers).
	s := newServer(cfg, handler.Headers(mux), log)
	s.dataDir, s.store, s.streamsDone = dataDir, st, streamsDone
	s.ws, s.auth, s.limits, s.push, s.files, s.handler, s.diag = ws.ID, authSvc, limits, pushSvc, files, handler, diag
	s.setup = setup
	return s, nil
}

// overrides are the settings given on the command line.
func overrides(cfg Config) settings.Overrides {
	ov := settings.Overrides{BaseURL: cfg.BaseURL}
	if cfg.BehindProxySet {
		on := cfg.BehindProxy
		ov.ProxyEnabled = &on
	}
	if cfg.TrustedProxiesSet {
		ov.ProxyTrusted, ov.ProxyTrustedSet = cfg.TrustedProxies, true
	}
	return ov
}

// OpenDataDir opens the database in a data directory (creating both if
// needed, applying migrations after a copy, as the server does) and returns
// it with the default workspace. The command line uses it; SQLite's locking
// lets it run beside a server. version names the copy; log says where it is.
func OpenDataDir(ctx context.Context, dir, version string, log *slog.Logger) (*store.SQLite, store.Workspace, error) {
	abs, err := prepareDataDir(dir)
	if err != nil {
		return nil, store.Workspace{}, err
	}
	makePrivate(abs, log)
	st, err := openStore(ctx, abs, version, log)
	if err != nil {
		return nil, store.Workspace{}, err
	}
	ws, err := st.DefaultWorkspace(ctx)
	if err != nil {
		_ = st.Close()
		return nil, store.Workspace{}, fmt.Errorf("default workspace: %w", err)
	}
	return st, ws, nil
}

// loadLimits stores the default rate limits for any ratelimit.* setting
// not set yet, then reads them all back.
func loadLimits(ctx context.Context, st store.Store, ws int64, disabled bool) (*ratelimit.Limiter, error) {
	if err := st.EnsureSettings(ctx, ws, ratelimit.DefaultSettings()); err != nil {
		return nil, fmt.Errorf("rate-limit settings: %w", err)
	}
	rows, err := st.Settings(ctx, ws, ratelimit.SettingsPrefix)
	if err != nil {
		return nil, fmt.Errorf("rate-limit settings: %w", err)
	}
	cfg, err := ratelimit.FromSettings(rows)
	if err != nil {
		return nil, err
	}
	cfg.Disabled = disabled
	return ratelimit.New(cfg, nil), nil
}

func webHandler(cfg Config, webFS fs.FS, externalImages func() bool, log *slog.Logger) (http.Handler, error) {
	if cfg.DevWeb != nil {
		return webui.NewDevProxy(cfg.DevWeb, log), nil
	}
	return webui.New(webFS, externalImages)
}

// bodyGrace and bodyMinRate are each request body's deadline (SEC2,
// INPUT4; api.BodyDeadline): variables so tests can make them short.
var (
	bodyGrace         = api.BodyGrace
	bodyMinRate int64 = api.BodyMinRate
)

func newServer(cfg Config, h http.Handler, log *slog.Logger) *Server {
	return &Server{
		cfg: cfg,
		log: log,
		http: &http.Server{
			// The body deadline sits outside the request log, on the
			// server's own ResponseWriter, whose connection it sets.
			Handler:           api.BodyDeadline(logRequests(log, h), bodyGrace, bodyMinRate),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       2 * time.Minute,
			// No ReadTimeout: it would have to allow the longest upload,
			// and bodies have deadlines of their own (api.BodyDeadline).
			// No WriteTimeout: subscriptions stay open indefinitely. Each
			// stream write has its own deadline instead.
			ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		},
		drain:       DrainTimeout,
		pruneEvery:  PruneInterval,
		diagFirst:   diagnostics.FirstRun,
		streamsDone: make(chan struct{}),
	}
}

// Run listens on cfg.Listen and serves until ctx is cancelled, then drains
// in-flight requests and closes the database.
func (s *Server) Run(ctx context.Context) error {
	defer s.Close()
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", s.cfg.Listen, err)
	}
	s.log.Info("skirl started",
		"listen", ln.Addr().String(),
		"data_dir", s.dataDir,
		"version", s.cfg.Build.Version,
		"mode", string(s.cfg.Mode),
	)
	if s.cfg.NoRateLimit {
		s.log.Warn("rate limits are off (--no-rate-limit); only the failed-login limit applies")
	}
	logSetup(s.log, s.setup, s.cfg.SetupToken != "")
	s.setup.made = "" // printed: nothing keeps it now
	if s.cfg.DevWeb != nil {
		s.log.Info("web app is proxied to the dev server", "target", s.cfg.DevWeb.String())
	}
	return s.Serve(ctx, ln)
}

// Serve serves on ln until ctx is cancelled. It then ends every subscription,
// stops accepting connections and waits up to DrainTimeout for in-flight
// requests before closing whatever is left. ln is always closed.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	errc := make(chan error, 1)
	go func() { errc <- s.http.Serve(ln) }()

	pruneCtx, stopPruning := context.WithCancel(context.Background())
	var background sync.WaitGroup
	background.Go(func() { s.prune(pruneCtx) })
	background.Go(func() { s.sweep(pruneCtx) })
	if s.handler != nil {
		// Scheduled messages: whatever came due while stopped goes out now.
		background.Go(func() { s.handler.RunScheduler(pruneCtx) })
		// Access taken away, here or by the skirl commands from another
		// process, ends the streams that relied on it (SEC3, AUTHZ4).
		background.Go(func() { s.handler.RunAccessWatch(pruneCtx) })
	}
	if s.diag != nil {
		// The server checks, on their schedule (docs/specs/T1a.md, section 2).
		background.Go(func() { s.diag.Schedule(pruneCtx, s.diagFirst, diagnostics.Every) })
	}
	// Pushes a restart left queued go out now (or are given up when old).
	if err := s.push.Start(); err != nil {
		s.log.Warn("could not resume queued pushes", "err", err)
	}
	stopBackground := func() {
		stopPruning()
		background.Wait()
	}
	defer func() {
		stopBackground()
		s.push.Stop()
	}()

	select {
	case err := <-errc:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	s.log.Info("shutting down", "drain_timeout", s.drain)
	// Subscriptions never finish on their own; end them first so the drain
	// only waits for real requests.
	s.endStreams.Do(func() { close(s.streamsDone) })
	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.drain)
	defer cancel()
	if err := s.http.Shutdown(shutdownCtx); err != nil {
		s.log.Warn("drain timed out; closing remaining connections", "err", err)
		_ = s.http.Close()
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	// Every publish has finished: the pushes they queued get the rest of the
	// drain time (docs/specs/R1.md, section 3). The scheduler stops first,
	// so nothing new is queued meanwhile.
	stopBackground()
	if err := s.push.Drain(shutdownCtx); err != nil {
		s.log.Warn("pushes still on their way when the drain ended; they are sent at the next start")
	}
	s.log.Info("stopped")
	return nil
}

// Close releases the database. It is safe to call more than once.
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		if s.store != nil {
			s.closeErr = s.store.Close()
		}
	})
	return s.closeErr
}

// prune deletes expired messages now and then every pruneEvery, until ctx
// ends.
func (s *Server) prune(ctx context.Context) {
	if s.store == nil {
		return
	}
	t := time.NewTicker(s.pruneEvery)
	defer t.Stop()
	for {
		s.pruneOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) pruneOnce(ctx context.Context) {
	now := time.Now().Unix()
	n, err := s.store.DeleteExpired(ctx, now)
	switch {
	case err != nil && ctx.Err() == nil:
		s.log.Warn("pruning expired messages failed", "err", err)
	case n > 0:
		s.log.Info("pruned expired messages", "count", n)
	}
	if _, err := s.store.DeleteExpiredSessions(ctx, now); err != nil && ctx.Err() == nil {
		s.log.Warn("pruning expired sessions failed", "err", err)
	}
	// Message deliveries go with their message; test ones after a week.
	if _, err := s.store.DeleteTestDeliveries(ctx, now-TestDeliveryLife); err != nil && ctx.Err() == nil {
		s.log.Warn("pruning test deliveries failed", "err", err)
	}
	// What "Listen for a real message" caught, a day after it arrived
	// (docs/specs/T1b.md, section 2).
	if _, err := s.store.DeleteOldCaptures(ctx, now-store.CaptureTTL, now); err != nil && ctx.Err() == nil {
		s.log.Warn("pruning captured webhook bodies failed", "err", err)
	}
	// Expired files, and files whose message expired or was deleted.
	if s.files != nil {
		if err := s.files.Sweep(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("sweeping attachments failed", "err", err)
		}
	}
}

// sweep drops idle rate-limit state and expired password-cache entries
// every SweepInterval, until ctx ends.
func (s *Server) sweep(ctx context.Context) {
	if s.limits == nil {
		return
	}
	t := time.NewTicker(SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.limits.Sweep()
			s.auth.Sweep()
		}
	}
}
