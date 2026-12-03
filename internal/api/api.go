// SPDX-License-Identifier: AGPL-3.0-only

// Package api implements Skirl's HTTP API: the ntfy-compatible publish and
// subscribe routes, the health check, and the native /api/v1.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/homelabza/skirl/internal/attach"
	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
)

// DefaultKeepalive is ntfy's keepalive interval.
const DefaultKeepalive = 45 * time.Second

// Config wires the API to the rest of the server.
type Config struct {
	Store  store.Store
	Hub    *hub.Hub
	Auth   *auth.Service
	Limits *ratelimit.Limiter
	// Push sends web push; nil turns it off (the device routes then answer
	// 503).
	Push *push.Service
	// Attach stores uploaded files; nil means attachments are refused
	// (400 40014, as ntfy without an attachment directory).
	Attach *attach.Service
	// Templates renders message templates (M6c); nil means a publish that
	// asks for one is answered "template not found".
	Templates *tmpl.Engine
	// Settings holds the public address and the proxy settings, which can
	// change while the server runs. Nil keeps defaults in memory.
	Settings *settings.Live
	// Diagnostics runs the server-side checks; nil answers 404.
	Diagnostics *diagnostics.Runner
	// Build, StartedAt and DBPath are for the admin Overview.
	Build     BuildInfo
	StartedAt time.Time
	DBPath    string
	// SetupTokenHash is the hash of the setup token (auth.HashSetupToken),
	// which must be sent as X-Setup-Token to create the first admin:
	// SKIRL_SETUP_TOKEN, or the one the server made at its first start
	// (docs/specs/SEC2.md, AUTH4). server.New always sets it while nobody
	// has an account; empty (tests only) means no token is asked for.
	SetupTokenHash []byte
	// LockedBy names where each setting fixed at start came from (a flag
	// or an environment variable), for the web app to say so.
	LockedBy    map[string]string
	Log         *slog.Logger
	WorkspaceID int64
	// Web serves the web app; GET /{topic} from a browser goes there.
	Web http.Handler
	// WorkerBuild is the web app's build (webui.Build): what every
	// device's service worker should be. "" when it is not known (the dev
	// server, tests); then no device needs an update.
	WorkerBuild string
	// StreamsDone is closed when the server shuts down; every open
	// subscription then ends. Nil means never.
	StreamsDone <-chan struct{}
	// Access is where open streams learn that access was taken away, by
	// this server or another process (streams_access.go; the server's
	// store). Nil: they are checked at every keepalive only.
	Access AccessSource
	// Keepalive defaults to DefaultKeepalive.
	Keepalive time.Duration
	// Now defaults to time.Now.
	Now func() time.Time
}

// Handler serves the API routes.
type Handler struct {
	nativeRoutes []nativeRoute    // registered /api/v1 routes, in order
	fileLinks    *fileSigner      // notification pictures' links (file_access.go)
	nameLookups  *nameLookups     // the Access tab's user names (access_names.go)
	refusals     *feedRefusals    // an admin's scripts refused on others' topics (feeds.go)
	receipts     receiptClaims    // receipt tokens being answered as owed (native_receipts.go)
	refused      *refusedRequests // the request limit's refusals of the last hour (refused.go)
	store        store.Store
	hub          *hub.Hub
	auth         *auth.Service
	limits       *ratelimit.Limiter
	push         *push.Service
	attach       *attach.Service
	templates    *tmpl.Engine
	settings     *settings.Live
	diagnostics  *diagnostics.Runner
	build        BuildInfo
	startedAt    time.Time
	dbPath       string
	setupHash    []byte
	lockedBy     map[string]string
	log          *slog.Logger
	// plainCookieOnce logs the first session cookie sent over plain HTTP.
	plainCookieOnce sync.Once
	workspaceID     int64
	web             http.Handler
	workerBuild     string
	streamsDone     <-chan struct{}
	keepalive       time.Duration
	now             func() time.Time
	// live announces changes to the event streams (live.go).
	live *liveNotifier
	// listen is which topics capture webhook bodies (capture.go).
	listen listening
	// searches bounds the searches running at once (search_gate.go).
	searches *searchGate
	// access ends streams when access ends (streams_access.go); nil
	// without Config.Access.
	access *accessWatch
	// senders remembers when each topic's sender was last written (senders.go).
	senders senderNotes
}

// New returns a Handler. Store, Hub, Auth, Limits, Log and Web are required.
func New(cfg Config) *Handler {
	h := &Handler{
		store:       cfg.Store,
		hub:         cfg.Hub,
		auth:        cfg.Auth,
		limits:      cfg.Limits,
		push:        cfg.Push,
		settings:    cfg.Settings,
		attach:      cfg.Attach,
		templates:   cfg.Templates,
		diagnostics: cfg.Diagnostics,
		build:       cfg.Build,
		startedAt:   cfg.StartedAt,
		dbPath:      cfg.DBPath,
		setupHash:   cfg.SetupTokenHash,
		lockedBy:    cfg.LockedBy,
		log:         cfg.Log,
		workspaceID: cfg.WorkspaceID,
		web:         cfg.Web,
		workerBuild: cfg.WorkerBuild,
		streamsDone: cfg.StreamsDone,
		keepalive:   cfg.Keepalive,
		now:         cfg.Now,
	}
	if h.streamsDone == nil {
		h.streamsDone = make(chan struct{})
	}
	h.live = &liveNotifier{pending: map[liveKey]bool{}, deliver: h.deliverChange, after: afterFunc}
	h.receipts.m, h.refused = map[string]struct{}{}, newRefusedRequests()
	h.fileLinks, h.nameLookups, h.refusals = newFileSigner(), newNameLookups(), &feedRefusals{m: map[[2]string]*diagnostics.Refusal{}}
	h.searches = newSearchGate(searchSlots)
	if cfg.Access != nil {
		h.access = newAccessWatch(cfg.Access, h.hub)
	}
	if h.keepalive <= 0 {
		h.keepalive = DefaultKeepalive
	}
	if h.now == nil {
		h.now = time.Now
	}
	if h.startedAt.IsZero() {
		h.startedAt = h.now()
	}
	if h.settings == nil {
		h.settings, _ = settings.Load(context.Background(), nil, h.workspaceID, settings.Overrides{}, h.log) // in memory: cannot fail
	}
	return h
}

// proxy is the reverse-proxy setting now: it can change at runtime.
func (h *Handler) proxy() ratelimit.Proxy { return h.settings.Get().Proxy() }

// Register adds the API routes to mux. The web app is expected on "/".
func (h *Handler) Register(mux *http.ServeMux) {
	// Health ignores credentials (ntfy answers bad ones with 401 even here).
	mux.HandleFunc("GET /v1/health", h.health)

	// Publish (docs.ntfy.sh/publish/).
	mux.HandleFunc("PUT /{$}", h.ntfy(h.publishJSON))
	mux.HandleFunc("POST /{$}", h.ntfy(h.publishJSON))
	mux.HandleFunc("PUT /{topic}", h.ntfy(h.publishBody))
	mux.HandleFunc("POST /{topic}", h.ntfy(h.publishBody))
	for _, alias := range []string{"publish", "send", "trigger"} {
		mux.HandleFunc("GET /{topic}/"+alias, h.webLink("topic", h.ntfy(h.publishGet)))
	}

	// Subscribe (docs.ntfy.sh/subscribe/api/).
	for _, format := range []string{"json", "sse", "raw", "ws"} {
		mux.HandleFunc("GET /{topics}/"+format, h.webLink("topics", h.ntfy(h.subscribe(format))))
	}

	// Update, clear and delete by sequence id: M6.
	mux.HandleFunc("POST /{topic}/{sid}", h.ntfy(h.publishUpdate))
	mux.HandleFunc("PUT /{topic}/{sid}", h.ntfy(h.publishUpdate))
	mux.HandleFunc("DELETE /{topic}/{sid}", h.ntfy(h.sequenceEvent(store.EventDelete)))
	for _, action := range []string{"clear", "read"} {
		mux.HandleFunc("PUT /{topic}/{sid}/"+action, h.ntfy(h.sequenceEvent(store.EventClear)))
		mux.HandleFunc("GET /{topic}/{sid}/"+action, h.ntfy(h.sequenceEvent(store.EventClear)))
	}
	mux.HandleFunc("GET /{topic}/{sid}/delete", h.ntfy(h.sequenceEvent(store.EventDelete)))

	// The part of ntfy's account API integrations call (ntfy_account.go),
	// and the topic auth check before subscribing.
	mux.HandleFunc("GET /v1/account", h.ntfy(h.accountGet))
	mux.HandleFunc("POST /v1/account/token", h.ntfy(h.accountTokenCreate))
	mux.HandleFunc("PATCH /v1/account/token", h.ntfy(h.accountTokenUpdate))
	mux.HandleFunc("DELETE /v1/account/token", h.ntfy(h.accountTokenDelete))
	mux.HandleFunc("GET /v1/version", h.ntfy(h.version))
	mux.HandleFunc("GET /{topics}/auth", h.webLink("topics", h.ntfy(h.topicAuth)))

	// CORS preflights for the ntfy routes; /api/v1 is same-origin only.
	mux.HandleFunc("OPTIONS /", h.preflight)

	mux.HandleFunc("GET /{topic}", h.topicPage)

	h.registerNative(mux)
}

// webLink lets the web app's /topics/{name} deep links reach the web app
// when the topic is called json, sse, raw, ws, publish, send or trigger,
// which would otherwise be ntfy routes. "topics" is a reserved name, so no
// ntfy request is ever taken away; only browser page loads are.
func (h *Handler) webLink(param string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.PathValue(param), "topics") && strings.Contains(r.Header.Get("Accept"), "text/html") {
			h.web.ServeHTTP(w, r)
			return
		}
		next(w, r)
	}
}

// topicPage serves GET /{topic}: the web app for browsers (a deep link),
// 404 for everything else. Paths that cannot be topics (files like
// /favicon.svg, reserved names like /setup) belong to the web app.
func (h *Handler) topicPage(w http.ResponseWriter, r *http.Request) {
	if checkTopic(r.PathValue("topic")) != nil || strings.Contains(r.Header.Get("Accept"), "text/html") {
		h.web.ServeHTTP(w, r)
		return
	}
	writeError(w, h.log, r, errNotFound)
}

type healthResponse struct {
	Healthy bool `json:"healthy"`
}

// health reports healthy only when the store answers a real query.
func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := h.store.Ping(ctx); err != nil {
		h.log.Warn("health check failed", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{Healthy: false})
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{Healthy: true})
}
