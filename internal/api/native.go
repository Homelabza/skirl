// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// Session cookie names. Over HTTPS the cookie is __Host-skirl_session:
// the prefix makes the browser insist on Secure, Path=/ and no Domain, so a
// sibling subdomain cannot plant a session. Over plain HTTP a Secure cookie
// would never come back, so it is skirl_session without Secure, and the
// server warns once.
const (
	httpsSessionCookie = "__Host-skirl_session"
	plainSessionCookie = "skirl_session"
	maxAPIBody         = 64 << 10
)

// access is what a /api/v1 route requires of its caller. Tokens are for
// scripts: they may read who they are and which topics they can use, and
// nothing else here. Everything that changes state, and the lists of users
// and tokens, needs a browser session; a bearer token gets 403.
type access int

const (
	public       access = iota // anyone
	signedIn                   // a session or a token
	sessionOnly                // a session
	sessionAdmin               // an admin's session
)

type nativeFunc func(w http.ResponseWriter, r *http.Request, c caller)

// nativeRoute is a registered /api/v1 route, for docs/api.md (a test checks
// that page against this list).
type nativeRoute struct {
	pattern string
	need    access
	// gzip: the answer may be compressed (compress.go).
	gzip bool
}

// registerNative adds /api/v1. Unsafe methods pass through
// http.CrossOriginProtection, which refuses cross-origin browser requests
// (Sec-Fetch-Site, falling back to Origin) and lets non-browser clients
// through. No Access-Control-Allow-* header is ever sent here.
func (h *Handler) registerNative(mux *http.ServeMux) {
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, h.log, r, errCrossOrigin)
	}))
	route := func(pattern string, need access, fn nativeFunc) {
		mux.Handle(pattern, cop.Handler(h.native(need, fn)))
		h.nativeRoutes = append(h.nativeRoutes, nativeRoute{pattern: pattern, need: need})
	}
	// Routes that change something announce it to the pages that show it
	// (h.announce, live.go); a few do so themselves where the audience
	// depends on what changed (deleteToken, publishing, the push service).
	//
	// compressed: a route whose answer may be gzipped (compress.go says
	// which ones may, and why no other).
	compressed := func(pattern string, need access, fn nativeFunc) {
		route(pattern, need, gzipJSON(fn))
		h.nativeRoutes[len(h.nativeRoutes)-1].gzip = true
	}

	route("GET /api/v1/setup/state", public, h.setupState)
	route("POST /api/v1/setup/admin", public, h.setupAdmin)
	route("GET /api/v1/setup/probe", sessionAdmin, h.setupProbe)
	route("GET /api/v1/setup/sse", sessionAdmin, h.setupSSE)
	route("GET /api/v1/setup/ws", sessionAdmin, h.setupWS)
	route("PUT /api/v1/setup/address", sessionAdmin, h.announce("settings", toAdmins, h.setupAddress))
	route("PUT /api/v1/setup/proxy", sessionAdmin, h.announce("settings", toAdmins, h.setupProxy))
	route("POST /api/v1/setup/skip", sessionAdmin, h.announce("settings", toAdmins, h.setupSkip))
	route("POST /api/v1/setup/complete", sessionAdmin, h.announce("settings", toAdmins, h.setupComplete))
	route("GET /api/v1/setup/qr.svg", sessionAdmin, h.setupQR)

	route("POST /api/v1/auth/login", public, h.login)
	route("POST /api/v1/auth/logout", public, h.logout)
	route("GET /api/v1/auth/me", signedIn, h.me)
	route("POST /api/v1/auth/password", sessionOnly, h.changePassword)
	// SEC2, lock after inactivity (native_sessions.go): the app reports
	// use; a locked session comes back with the password; a person's own
	// sessions and their own "Lock after".
	route("POST /api/v1/auth/activity", sessionOnly, h.activity)
	route("POST /api/v1/auth/unlock", public, h.unlock)
	route("GET /api/v1/auth/sessions", sessionOnly, h.ownSessions)
	route("DELETE /api/v1/auth/sessions/{id}", sessionOnly, h.announce("sessions", toCaller|toAdmins, h.endOwnSession))
	route("PUT /api/v1/auth/lock", sessionOnly, h.announce("sessions", toCaller, h.setOwnLock))

	compressed("GET /api/v1/users", sessionAdmin, h.listUsers)
	route("POST /api/v1/users", sessionAdmin, h.announce("people", toAdmins, h.createUser))
	route("GET /api/v1/users/{id}", sessionAdmin, h.getUser)
	route("PATCH /api/v1/users/{id}", sessionAdmin, h.announce("people", toAdmins, h.updateUser))
	route("DELETE /api/v1/users/{id}", sessionAdmin, h.announce("people", toAdmins, h.deleteUser))
	route("POST /api/v1/users/{id}/sessions/revoke", sessionAdmin, h.announce("sessions", toAdmins, h.revokeSessions))
	route("GET /api/v1/users/{id}/sessions", sessionAdmin, h.userSessions)
	route("DELETE /api/v1/users/{id}/sessions/{sid}", sessionAdmin, h.announce("sessions", toAdmins, h.endUserSession))

	compressed("GET /api/v1/topics", signedIn, h.listTopics)
	route("POST /api/v1/topics", sessionOnly, h.announce("topics", toEveryone, h.createTopicNative))
	compressed("GET /api/v1/topics/{name}", signedIn, h.getTopic)
	// Admins, or the topic's creator (managedTopic).
	route("PATCH /api/v1/topics/{name}", sessionOnly, h.announce("topics", toEveryone, h.updateTopic))
	route("DELETE /api/v1/topics/{name}", sessionOnly, h.announce("topics", toEveryone, h.deleteTopic))
	route("GET /api/v1/topics/{name}/access", sessionOnly, h.topicAccess)
	route("GET /api/v1/topics/{name}/scheduled", signedIn, h.listScheduled)
	route("DELETE /api/v1/topics/{name}/scheduled/{id}", sessionOnly, h.announce("scheduled", toTopic, h.cancelScheduled))
	route("PUT /api/v1/topics/{name}/access/{username}", sessionOnly, h.announce("access", toTopic, h.grantAccess))
	route("DELETE /api/v1/topics/{name}/access/{username}", sessionOnly, h.announce("access", toTopic, h.revokeAccess))

	route("PUT /api/v1/topics/{name}/subscription", sessionOnly, h.announce("topics", toAdmins, h.subscribeTopic))
	route("DELETE /api/v1/topics/{name}/subscription", sessionOnly, h.announce("topics", toAdmins, h.unsubscribeTopic))

	route("GET /api/v1/tokens", sessionOnly, h.listTokens)
	route("POST /api/v1/tokens", sessionOnly, h.announce("tokens", toCaller|toAdmins, h.createToken))
	route("PATCH /api/v1/tokens/{id}", sessionOnly, h.announce("tokens", toCaller|toAdmins, h.renameToken))
	route("DELETE /api/v1/tokens/{id}", sessionOnly, h.deleteToken)
	route("POST /api/v1/tokens/{id}/rotate", sessionOnly, h.announce("tokens", toCaller|toAdmins, h.rotateToken))
	route("GET /api/v1/admin/tokens", sessionAdmin, h.adminTokens)
	route("DELETE /api/v1/admin/tokens/{id}", sessionAdmin, h.deleteToken)

	route("GET /api/v1/messages", sessionOnly, h.listMessages)
	route("POST /api/v1/messages", sessionOnly, h.compose)
	route("POST /api/v1/messages/read-all", sessionOnly, h.readAll)
	route("GET /api/v1/messages/{id}", sessionOnly, h.getMessage)
	route("GET /api/v1/messages/{id}/versions", sessionOnly, h.versions)
	route("POST /api/v1/messages/{id}/read", sessionOnly, h.setRead(true))
	route("POST /api/v1/messages/{id}/unread", sessionOnly, h.setRead(false))
	// The app's Delete: ntfy's DELETE /{topic}/{sid} for the message's sequence (sequence.go).
	route("DELETE /api/v1/messages/{id}", sessionOnly, h.deleteMessage)
	route("POST /api/v1/messages/existing", sessionOnly, h.existingMessages)
	// A message's file, for the app: the session must still be able to
	// read its topic (SEC3 AUTHZ7, file_access.go).
	route("GET /api/v1/files/{file}", sessionOnly, h.nativeFile)
	// A group of repeats (RC7, native_groups.go): its messages, and
	// marking all of them read or unread.
	route("GET /api/v1/messages/{id}/group", sessionOnly, h.groupMessages)
	route("POST /api/v1/messages/{id}/group/read", sessionOnly, h.setGroupRead(true))
	route("POST /api/v1/messages/{id}/group/unread", sessionOnly, h.setGroupRead(false))

	route("GET /api/v1/events", sessionOnly, h.events)

	route("GET /api/v1/push/key", sessionOnly, h.pushKey)
	route("GET /api/v1/push/quiet-hours", sessionOnly, h.getQuietHours)
	route("PUT /api/v1/push/quiet-hours", sessionOnly, h.announce("quiet", toCaller, h.putQuietHours))
	route("GET /api/v1/devices", sessionOnly, h.listDevices)
	route("POST /api/v1/devices", sessionOnly, h.announce("devices", toCaller|toAdmins, h.registerDevice))
	route("PATCH /api/v1/devices/{id}", sessionOnly, h.announce("devices", toCaller|toAdmins, h.renameDevice))
	route("DELETE /api/v1/devices/{id}", sessionOnly, h.announce("devices", toCaller|toAdmins, h.deleteDevice))
	route("POST /api/v1/devices/{id}/test", sessionOnly, h.testDevice)
	route("GET /api/v1/messages/{id}/deliveries", sessionOnly, h.messageDeliveries)
	// The device's owner, or an admin (native_receipts.go).
	route("GET /api/v1/deliveries/{id}", sessionOnly, h.getDelivery)
	route("PATCH /api/v1/topics/{name}/subscription", sessionOnly, h.setSubscriptionPush)
	// T1b, section 2: "Listen for a real message" (capture.go).
	route("GET /api/v1/topics/{name}/capture", sessionOnly, h.getCapture)
	route("POST /api/v1/topics/{name}/capture", sessionOnly, h.announce("capture", toTopic, h.startCapture))
	route("DELETE /api/v1/topics/{name}/capture", sessionOnly, h.announce("capture", toTopic, h.forgetCapture))
	route("POST /api/v1/topics/{name}/capture/preview", sessionOnly, h.previewCapture)
	// The service worker's receipt, and its report of a step that failed:
	// no cookie, the token is the proof (native_receipts.go). Each applies
	// the request limit itself: not to what Skirl waits to hear.
	selfLimited := func(pattern string, fn nativeFunc) {
		mux.Handle(pattern, cop.Handler(h.nativeWith(public, false, fn)))
		h.nativeRoutes = append(h.nativeRoutes, nativeRoute{pattern: pattern, need: public})
	}
	selfLimited("POST /api/v1/receipts/{token}", h.receipt)
	selfLimited("POST /api/v1/receipts/{token}/failure", h.handlerFailure)
	selfLimited("POST /api/v1/receipts/{token}/closed", h.closedReport) // RC7, builder P (native_receipts.go)
	// Moving a device to a replaced push key's successor: the same proof
	// (native_push_keys.go, SEC3 DEV3).
	route("POST /api/v1/receipts/{token}/key", public, h.moveKey)
	route("POST /api/v1/receipts/{token}/move", public, h.announce("devices", toAdmins, h.moveDevice))
	route("POST /api/v1/admin/push/rotate-key", sessionAdmin, h.announce("diagnostics", toAdmins, h.rotatePushKey))

	route("POST /api/v1/clients/seen", sessionOnly, h.announce("devices", toAdmins, h.clientSeen))
	route("POST /api/v1/admin/diagnostics/run", sessionAdmin, h.runDiagnostics)
	compressed("GET /api/v1/admin/diagnostics", sessionAdmin, h.lastDiagnostics)
	compressed("GET /api/v1/admin/devices", sessionAdmin, h.adminDevices)
	route("POST /api/v1/admin/devices/{id}/test", sessionAdmin, h.adminTestDevice)
	route("GET /api/v1/admin/deliveries/recent", sessionAdmin, h.recentDeliveries)
	route("GET /api/v1/admin/deliveries", sessionAdmin, h.deliveryLog)
	compressed("GET /api/v1/admin/overview", sessionAdmin, h.overview)
	compressed("GET /api/v1/admin/topics", sessionAdmin, h.adminTopics)
	compressed("GET /api/v1/templates", signedIn, h.listTemplateNames)
	compressed("GET /api/v1/admin/templates", sessionAdmin, h.listTemplates)
	route("POST /api/v1/admin/templates/preview", sessionAdmin, h.previewTemplate)
	route("PUT /api/v1/admin/templates/{name}", sessionAdmin, h.announce("templates", toEveryone, h.putTemplate))
	route("DELETE /api/v1/admin/templates/{name}", sessionAdmin, h.announce("templates", toEveryone, h.deleteTemplate))
	route("POST /api/v1/admin/templates/renamed/dismiss", sessionAdmin, h.announce("templates", toAdmins, h.dismissRenamed))
	route("GET /api/v1/admin/settings", sessionAdmin, h.getConsoleSettings)
	route("PATCH /api/v1/admin/settings", sessionAdmin, h.announce("settings", toAdmins, h.patchConsoleSettings))

	// No CORS answer for /api/. Other unknown /api/ paths are answered by
	// Fallback (a pattern for them here would clash with the ntfy routes).
	mux.HandleFunc("OPTIONS /api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, h.log, r, errNoSuchThing)
	})
}

// Fallback serves what no route matched: a JSON 404 under /api/ and /v1/,
// the web app everywhere else.
func (h *Handler) Fallback(web http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, h.log, r, errNoSuchThing)
			return
		}
		// Uploaded files: two path segments, which no ntfy route takes
		// unless the second is json, sse, raw, ws, auth or a publish alias,
		// and a file id never is.
		if strings.HasPrefix(r.URL.Path, "/file/") {
			h.serveFile(w, r)
			return
		}
		// ntfy's other /v1 calls answer 404 in JSON, as ntfy does for a
		// path it does not know, so a client reads an error, not the app;
		// so does any method but GET and HEAD (the app only answers those),
		// such as POST /<topic>/<sid>/clear.
		if strings.HasPrefix(r.URL.Path, "/v1/") || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			writeError(w, h.log, r, errNotFound)
			return
		}
		web.ServeHTTP(w, r)
	})
}

// native authenticates a /api/v1 request (bearer token, else session
// cookie), applies the request limit and checks the route's access level.
// A locked session is refused on every route but the public ones
// (sign-in, sign-out, unlock) with 40140, which names whose session it is
// so the sign-in screen can say so. No answer here is stored by a browser
// or a proxy (DEV2).
func (h *Handler) native(need access, fn nativeFunc) http.HandlerFunc {
	return h.nativeWith(need, true, fn)
}

// nativeWith is native; limited false leaves the request limit to the
// route's handler (the receipts: native_receipts.go).
func (h *Handler) nativeWith(need access, limited bool, fn nativeFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		addr := ratelimit.ClientAddr(r, h.proxy())
		name, _ := h.cookieName(r)
		var sessionID string
		if ck, err := r.Cookie(name); err == nil && !embeddedFromElsewhere(r) {
			sessionID = ck.Value
		}
		fail := ratelimit.FailureAddr(r, h.proxy())
		id, info, err := h.auth.Native(r.Context(), r, sessionID, fail)
		if err != nil {
			h.failedCredentials(w, r, addr, err)
			return
		}
		if info.Resend && !info.Locked {
			h.setSession(w, r, sessionID, info.MaxAge)
		}
		if name == httpsSessionCookie && info.Hash != "" {
			h.dropPlainCookie(w, r)
		}
		c := caller{id: id, addr: addr, fail: fail, session: info}
		if limited && !h.allowRequest(w, r, c) {
			return
		}
		switch {
		case need == public:
		case info.Locked:
			writeLocked(w, info)
			return
		case id.Anonymous():
			writeError(w, h.log, r, errUnauthorized)
			return
		case need >= sessionOnly && id.SessionHash == "", need == sessionAdmin && !id.Admin():
			writeError(w, h.log, r, errForbidden) // a token, or a member on an admin route
			return
		}
		fn(w, withCaller(r, c), c)
	}
}

// cookieName picks the session cookie for this request: the __Host-
// cookie over HTTPS, skirl_session over plain HTTP. HTTPS means TLS on this
// connection or, with --behind-proxy, X-Forwarded-Proto: https from a
// trusted proxy.
func (h *Handler) cookieName(r *http.Request) (name string, secure bool) {
	if r.TLS != nil || h.proxy().ForwardedHTTPS(r) {
		return httpsSessionCookie, true
	}
	return plainSessionCookie, false
}

// setSession sets the session cookie. The first one sent over plain HTTP
// after the server started is logged as a warning.
//
// Over what looks like plain HTTP the __Host- cookie is set as well: the
// browser may be on HTTPS at a proxy Skirl does not believe yet, and would
// otherwise be signed out the moment it does (the proxy fixed, or proxy
// mode turned on). A browser really on plain HTTP ignores that cookie, as
// it is Secure. Over HTTPS only the __Host- cookie is ever set, so no
// session cookie without Secure exists for an HTTPS site.
//
// maxAge is the cookie's Max-Age in seconds; 0 sends none, so the browser
// drops the cookie when it closes (a shared computer's sign-in).
func (h *Handler) setSession(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	name, secure := h.cookieName(r)
	if !secure {
		h.plainCookieOnce.Do(func() {
			h.log.Warn("a login cookie was sent over plain HTTP, without Secure: anyone on the network path can read it; " +
				"serve Skirl over HTTPS (behind a TLS proxy: --behind-proxy, with the proxy in --trusted-proxies)")
		})
	}
	setSessionCookie(w, name, value, secure, maxAge)
	if !secure {
		setSessionCookie(w, httpsSessionCookie, value, true, maxAge)
	}
}

// dropPlainCookie clears a skirl_session cookie that came with a request
// the __Host- cookie authenticated. setSession sets the plain cookie
// beside the secure one while the request looks like plain HTTP; once the
// proxy says HTTPS it must not linger for 30 days holding a valid session.
func (h *Handler) dropPlainCookie(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(plainSessionCookie); err == nil {
		clearSessionCookie(w, plainSessionCookie, false)
	}
}

// Secure is false only for the plain-HTTP cookie (see cookieName); over
// HTTPS it is the __Host- cookie, which must be Secure.
func setSessionCookie(w http.ResponseWriter, name, value string, secure bool, maxAge int) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure is off only over plain HTTP, where a Secure cookie would never come back
		Name: name, Value: value, Path: "/", MaxAge: max(maxAge, 0),
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter, name string, secure bool) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: as setSessionCookie
		Name: name, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}

// decodeBody reads a JSON request body of at most maxAPIBody bytes.
// Unknown fields are refused, so a typo is an error rather than a no-op.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAPIBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return errJSONBodyTooLarge
		}
		if cut := bodyCut(err); cut != nil {
			return cut
		}
		return errJSONInvalid
	}
	return nil
}

// nativeError maps auth and store errors to API errors.
func nativeError(err error) error {
	for _, m := range []struct {
		from error
		to   *apiError
	}{
		{auth.ErrUsernameInvalid, errUsernameInvalid},
		{auth.ErrPasswordInvalid, errPasswordInvalid},
		{auth.ErrRoleInvalid, errRoleInvalid},
		{auth.ErrNameInvalid, errNameInvalid},
		{auth.ErrRightsInvalid, errRightsInvalid},
		{auth.ErrExpiryInvalid, errExpiryInvalid},
		{auth.ErrVisibilityInvalid, errVisibilityInvalid},
		{auth.ErrRetentionInvalid, errRetentionInvalid},
		{store.ErrConflict, errUserExists},
		{store.ErrLastAdmin, errLastAdmin},
		{auth.ErrTooManyTokens, errTooManyTokens},
		{auth.ErrTopicExists, errTopicExists},
		{store.ErrNotFound, errNoSuchThing},
	} {
		if errors.Is(err, m.from) {
			return m.to
		}
	}
	// The account's slowdown has its own words in the app; the ntfy
	// routes answer ntfy's 42909 for it (accessError).
	if le := (*auth.LimitError)(nil); errors.As(err, &le) && le.Account {
		return tooMany(errAccountSlowed, le.RetryAfter)
	}
	return accessError(err)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	writeError(w, h.log, r, nativeError(err))
}

// JSON shapes. Times are Unix seconds, as in ntfy's messages.

type userJSON struct {
	ID              int64  `json:"id"`
	Username        string `json:"username"`
	DisplayName     string `json:"display_name"`
	Role            string `json:"role"`
	CanCreateTopics bool   `json:"can_create_topics"`
	CreatedAt       int64  `json:"created_at"`
	Disabled        bool   `json:"disabled"`
}

func toUserJSON(u store.User) userJSON {
	return userJSON{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, Role: u.Role,
		CanCreateTopics: u.CanCreateTopics, CreatedAt: u.CreatedAt, Disabled: !u.Active()}
}

type tokenJSON struct {
	ID         int64  `json:"id"`
	User       string `json:"user"`
	Name       string `json:"name"`
	Prefix     string `json:"prefix"`
	Topic      string `json:"topic,omitempty"`
	CanRead    bool   `json:"can_read"`
	CanPublish bool   `json:"can_publish"`
	ExpiresAt  int64  `json:"expires_at,omitempty"`
	LastUsedAt int64  `json:"last_used_at,omitempty"`
	CreatedAt  int64  `json:"created_at"`
	RevokedAt  int64  `json:"revoked_at,omitempty"`
	// MadeBy is where it was made: "session" (the web app), "password"
	// (ntfy's account API) or "command" (the skirl command); absent for a
	// token made before 1.0.0-test.13 (SEC3, AUTH7).
	MadeBy string `json:"made_by,omitempty"`
	// Token is the secret, present only in the answer to its creation.
	Token string `json:"token,omitempty"`
}

func toTokenJSON(t store.Token) tokenJSON {
	return tokenJSON{ID: t.ID, User: t.Username, Name: t.Name, Prefix: auth.DisplayToken(t.DisplayPrefix),
		Topic: t.ScopeTopic, CanRead: t.CanRead, CanPublish: t.CanPublish, ExpiresAt: t.ExpiresAt,
		LastUsedAt: t.LastUsedAt, CreatedAt: t.CreatedAt, RevokedAt: t.RevokedAt, MadeBy: t.MadeBy}
}

type grantJSON struct {
	Username   string `json:"username"`
	CanRead    bool   `json:"can_read"`
	CanPublish bool   `json:"can_publish"`
}

type topicJSON struct {
	Name          string `json:"name"`
	DisplayName   string `json:"display_name"`
	Visibility    string `json:"visibility"`
	RetentionDays int    `json:"retention_days"`
	CreatedAt     int64  `json:"created_at"`
	CreatedBy     string `json:"created_by,omitempty"`
	// The caller's own rights.
	CanRead    bool `json:"can_read"`
	CanPublish bool `json:"can_publish"`
	// The inbox: whether the topic is in it and how much is unread there
	// (0 when not subscribed). For a token, the token's owner.
	Subscribed   bool `json:"subscribed"`
	Unread       int  `json:"unread"`
	UnreadUrgent int  `json:"unread_urgent"`
	// Push settings of the subscription: muted_until 0 (not muted), a Unix
	// time, or 253402300799 (until switched back on); no push below
	// min_priority.
	MutedUntil  int64 `json:"muted_until"`
	MinPriority int   `json:"min_priority"`
	// LastMessageTime is 0 when the topic holds no message.
	LastMessageTime int64 `json:"last_message_time"`
	// CanManage: the caller runs this topic (an admin, or its creator).
	CanManage bool `json:"can_manage"`
	// RunBy, for an admin: the member who made and runs the topic, whom an
	// admin's tokens and password do not feed unchosen (SEC3 AUTHZ6).
	RunBy string `json:"run_by,omitempty"`
	// Devices counts the devices subscribed to it, and Notified how many of
	// them a message sent now would be pushed to at priority 1 to 5
	// (push.Reach; one topic's answer only; both absent when push is off).
	Devices  *int    `json:"devices,omitempty"`
	Notified *[5]int `json:"notified,omitempty"`
	// Access lists every grant, and Messages counts what the topic holds;
	// for those who run the topic.
	Access   []grantJSON `json:"access,omitempty"`
	Messages *int        `json:"messages,omitempty"`
	// Senders: the templates that post to it, the most recent first
	// (senders.go); for people signed in who may send to it.
	Senders []senderJSON `json:"senders,omitempty"`
	// Grouping is how it groups repeats (RC7), for those who may read it
	// or run it. Grouping24h is what that saved in the last day, in the
	// one topic's answer only: on every device for those who run it, on
	// the caller's own devices for anyone else.
	Grouping    *groupingJSON      `json:"grouping,omitempty"`
	Grouping24h *groupingSavedJSON `json:"grouping_24h,omitempty"`
}

func toTopicJSON(t store.Topic, rights store.Grant, st store.TopicStats) topicJSON {
	j := topicJSON{Name: t.Name, DisplayName: t.DisplayName, Visibility: t.Visibility,
		RetentionDays: t.RetentionDays, CreatedAt: t.CreatedAt, CreatedBy: t.CreatedByName,
		CanRead: rights.CanRead, CanPublish: rights.CanPublish,
		Subscribed: st.Subscribed, Unread: st.Unread, UnreadUrgent: st.UnreadUrgent, LastMessageTime: st.LastMessageTime,
		MutedUntil: st.MutedUntil, MinPriority: max(st.MinPriority, 1)}
	if rights.CanRead {
		g := toGroupingJSON(t.Grouping)
		j.Grouping = &g
	}
	return j
}
