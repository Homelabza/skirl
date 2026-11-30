// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/homelabza/skirl/internal/settings"
)

// The setup wizard (docs/specs/M5.md, section 2). Every route but
// /setup/state needs an admin's session.

// sseGap is how long /setup/sse waits between its two events (a variable
// so tests can shorten it).
var sseGap = 2 * time.Second

const (
	// wsEchoTimeout bounds /setup/ws.
	wsEchoTimeout = 5 * time.Second
	// maxProbeValue caps each header value the probe returns.
	maxProbeValue = 200
)

// Checks the admin may continue without (POST /setup/skip).
var skippableChecks = []string{"https", "address", "host", "scheme", "visitor-address", "websocket", "stream", "clock", "push-keys", "push-reach"}

type lockedString struct {
	Value  string `json:"value"`
	Locked bool   `json:"locked"`
	// By: where a locked value was given, "--base-url" or "SKIRL_BASE_URL".
	By string `json:"by,omitempty"`
}

type lockedBool struct {
	Value  bool   `json:"value"`
	Locked bool   `json:"locked"`
	By     string `json:"by,omitempty"`
}

type lockedList struct {
	Value  []string `json:"value"`
	Locked bool     `json:"locked"`
	By     string   `json:"by,omitempty"`
}

// setupSettingsJSON is what the wizard and the Diagnostics page edit. A
// locked setting was given on the command line.
type setupSettingsJSON struct {
	BaseURL      lockedString `json:"base_url"`
	ProxyEnabled lockedBool   `json:"proxy_enabled"`
	ProxyTrusted lockedList   `json:"proxy_trusted"`
	Skipped      []string     `json:"skipped"`
	CompletedAt  int64        `json:"completed_at"`
}

func (h *Handler) setupSettings() setupSettingsJSON {
	v, lk := h.settings.Get(), h.settings.Locked()
	trusted := make([]string, len(v.ProxyTrusted))
	for i, p := range v.ProxyTrusted {
		trusted[i] = settings.FormatPrefix(p)
	}
	return setupSettingsJSON{
		BaseURL:      lockedString{Value: v.BaseURL, Locked: lk.BaseURL, By: h.lockedBy["base_url"]},
		ProxyEnabled: lockedBool{Value: v.ProxyEnabled, Locked: lk.ProxyEnabled, By: h.lockedBy["proxy_enabled"]},
		ProxyTrusted: lockedList{Value: trusted, Locked: lk.ProxyTrusted, By: h.lockedBy["proxy_trusted"]},
		Skipped:      append([]string{}, v.Skipped...),
		CompletedAt:  v.CompletedAt,
	}
}

type setupStateJSON struct {
	NeedsAdmin bool `json:"needs_admin"`
	// TokenRequired: creating the first admin needs the setup token
	// (always, on a server server.New made).
	TokenRequired bool `json:"token_required"`
	Completed     bool `json:"completed"`
	// For a signed-in admin only: the first step not done (1 admin
	// account, 2 public address, 3 connection test; steps 3 to 5 are
	// checked live each time) and the settings.
	Step     int                `json:"step,omitempty"`
	Settings *setupSettingsJSON `json:"settings,omitempty"`
	// BaseURL is the stored public address, for anyone signed in (the
	// snippets on a topic's "Send to this topic" tab); "" if none.
	BaseURL string `json:"base_url,omitempty"`
}

// setupState reports whether the first admin still has to be created,
// whether that needs the setup token and whether the wizard was finished.
// Admins also get the step and the settings; anyone signed in, the
// public address.
func (h *Handler) setupState(w http.ResponseWriter, r *http.Request, c caller) {
	open, err := h.setupOpen(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	v := h.settings.Get()
	out := setupStateJSON{NeedsAdmin: open, TokenRequired: open && len(h.setupHash) > 0, Completed: v.CompletedAt != 0}
	if c.id.User != nil {
		out.BaseURL = v.BaseURL
	}
	if c.id.SessionHash != "" && c.id.Admin() {
		out.Step = 3
		if v.BaseURL == "" {
			out.Step = 2
		}
		s := h.setupSettings()
		out.Settings = &s
	}
	writeJSON(w, http.StatusOK, out)
}

type forwardedJSON struct {
	For    string `json:"for"`
	Proto  string `json:"proto"`
	Host   string `json:"host"`
	Port   string `json:"port"`
	Server string `json:"server"`
	RealIP string `json:"real_ip"`
	Via    string `json:"via"`
	CF     bool   `json:"cf"`
}

// probeJSON is what the server saw of the probe request, for the browser
// to compare with its own view. Header values are capped and cleaned.
type probeJSON struct {
	Remote     string        `json:"remote"`
	RemoteKind string        `json:"remote_kind"`
	SchemeSeen string        `json:"scheme_seen"`
	HostSeen   string        `json:"host_seen"`
	Forwarded  forwardedJSON `json:"forwarded"`
	// Visitor is the address rate limits and logins count this request
	// against, with the proxy settings as they are now.
	Visitor           string `json:"visitor"`
	ProxyEnabled      bool   `json:"proxy_enabled"`
	ProxyTrustsRemote bool   `json:"proxy_trusts_remote"`
	ServerTime        int64  `json:"server_time"`
}

func (h *Handler) setupProbe(w http.ResponseWriter, r *http.Request, c caller) {
	p := h.proxy()
	remote := remoteOf(r)
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	header := func(name string) string { return cleanHeader(strings.Join(r.Header.Values(name), ", ")) }
	out := probeJSON{
		Remote:     remote.String(),
		RemoteKind: addrKind(remote),
		SchemeSeen: scheme,
		HostSeen:   cleanHeader(r.Host),
		Forwarded: forwardedJSON{
			For: header("X-Forwarded-For"), Proto: header("X-Forwarded-Proto"), Host: header("X-Forwarded-Host"),
			Port: header("X-Forwarded-Port"), Server: header("X-Forwarded-Server"), RealIP: header("X-Real-Ip"),
			Via: header("Via"), CF: hasCloudflare(r.Header),
		},
		Visitor:           c.addr.String(),
		ProxyEnabled:      p.Enabled,
		ProxyTrustsRemote: remote.IsValid() && slices.ContainsFunc(p.Trusted, func(t netip.Prefix) bool { return t.Contains(remote) }),
		ServerTime:        h.now().Unix(),
	}
	if !remote.IsValid() {
		out.Remote = ""
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func remoteOf(r *http.Request) netip.Addr {
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return ap.Addr().Unmap()
	}
	a, _ := netip.ParseAddr(r.RemoteAddr)
	return a.Unmap()
}

func addrKind(a netip.Addr) string {
	switch {
	case a.IsLoopback():
		return "loopback"
	case a.IsPrivate() || a.IsLinkLocalUnicast():
		return "private"
	}
	return "public"
}

func hasCloudflare(h http.Header) bool {
	for _, k := range []string{"Cf-Connecting-Ip", "Cf-Ray", "Cf-Visitor", "Cf-Ipcountry"} {
		if h.Get(k) != "" {
			return true
		}
	}
	return false
}

// cleanHeader makes a header value safe to show: valid UTF-8, no control
// or bidirectional-override characters, at most maxProbeValue bytes (cut
// on a character boundary).
func cleanHeader(s string) string {
	s = strings.ToValidUTF8(s, "�")
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > maxProbeValue {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// setupSSE sends one event at once and a second after sseGap, then ends:
// the browser measures whether the proxy delivers them as they are sent.
func (h *Handler) setupSSE(w http.ResponseWriter, r *http.Request, _ caller) {
	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
	hdr.Set("Cache-Control", "no-store")
	hdr.Set("X-Accel-Buffering", "no") // as the real streams send it
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	send := func(n int) bool {
		if _, err := w.Write(sseEvent("probe", map[string]int64{"n": int64(n), "t": h.now().UnixMilli()})); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send(1) {
		return
	}
	t := time.NewTimer(sseGap)
	defer t.Stop()
	select {
	case <-t.C:
		send(2)
	case <-r.Context().Done():
	case <-h.streamsDone:
	}
}

// setupWS echoes one text frame and closes. Cookies authenticate the
// handshake and CrossOriginProtection does not cover GET, so the Origin
// must name this server as the browser reached it.
func (h *Handler) setupWS(w http.ResponseWriter, r *http.Request, _ caller) {
	if !h.sameOriginHost(r) {
		writeError(w, h.log, r, errOriginRefused)
		return
	}
	// InsecureSkipVerify skips the library's own Origin check (not TLS):
	// sameOriginHost made it above, with the forwarded host.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(1024)
	ctx, cancel := context.WithTimeout(r.Context(), wsEchoTimeout)
	defer cancel()
	typ, msg, err := conn.Read(ctx)
	if err != nil || typ != websocket.MessageText {
		_ = conn.Close(websocket.StatusPolicyViolation, "send one text frame")
		return
	}
	if err := conn.Write(ctx, websocket.MessageText, msg); err != nil {
		return
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

// sameOriginHost: the Origin header is present and its host is the one
// the request was made to (the forwarded host from a trusted proxy, else
// Host), as a WebSocket library would check.
func (h *Handler) sameOriginHost(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return false
	}
	u, err := url.Parse(o)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, h.proxy().ForwardedHost(r))
}

type addressRequest struct {
	BaseURL string `json:"base_url"`
}

func (h *Handler) setupAddress(w http.ResponseWriter, r *http.Request, c caller) {
	var in addressRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if _, err := h.settings.SetBaseURL(r.Context(), in.BaseURL, c.id.User.Username); err != nil {
		h.fail(w, r, settingsError(err))
		return
	}
	h.recheck()
	writeJSON(w, http.StatusOK, h.setupSettings())
}

// recheck runs the server checks again soon: the public address or the
// proxy settings changed (docs/specs/T1a.md, section 2).
func (h *Handler) recheck() {
	if h.diagnostics != nil {
		h.diagnostics.Kick()
	}
}

type proxyRequest struct {
	Enabled       bool     `json:"enabled"`
	Trusted       []string `json:"trusted"`
	ConfirmPublic bool     `json:"confirm_public"`
}

func (h *Handler) setupProxy(w http.ResponseWriter, r *http.Request, c caller) {
	var in proxyRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	before, _ := h.cookieName(r)
	err := h.settings.SetProxy(r.Context(), in.Enabled, in.Trusted, in.ConfirmPublic, c.id.User.Username)
	if errors.Is(err, settings.ErrPublicProxy) {
		list, _ := settings.ParseTrusted(in.Trusted)
		err = errConfirmPublic.with(settings.FormatPrefixes(settings.PublicEntries(list)))
	}
	if err != nil {
		h.fail(w, r, settingsError(err))
		return
	}
	h.moveSession(w, r, before)
	h.recheck()
	writeJSON(w, http.StatusOK, h.setupSettings())
}

// moveSession keeps the admin signed in when a proxy change alters the
// scheme this request counts as: trusting a TLS proxy turns the plain
// skirl_session cookie into __Host-skirl_session, which the next request
// would otherwise look for in vain (and the other way round).
func (h *Handler) moveSession(w http.ResponseWriter, r *http.Request, before string) {
	after, secure := h.cookieName(r)
	if after == before {
		return
	}
	ck, err := r.Cookie(before)
	if err != nil || ck.Value == "" {
		return
	}
	clearSessionCookie(w, before, !secure)
	setSessionCookie(w, after, ck.Value, secure, callerOf(r).session.MaxAge)
}

type skipRequest struct {
	Check string `json:"check"`
}

func (h *Handler) setupSkip(w http.ResponseWriter, r *http.Request, c caller) {
	var in skipRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if !slices.Contains(skippableChecks, in.Check) {
		h.fail(w, r, errCheckInvalid)
		return
	}
	if err := h.settings.Skip(r.Context(), in.Check, c.id.User.Username); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.setupSettings())
}

func (h *Handler) setupComplete(w http.ResponseWriter, r *http.Request, c caller) {
	if err := h.settings.Complete(r.Context(), h.now().Unix(), c.id.User.Username); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.setupSettings())
}

// settingsError maps the settings package's refusals to API errors.
func settingsError(err error) error {
	var api *apiError
	switch {
	case errors.As(err, &api):
		return err
	case errors.Is(err, settings.ErrLocked):
		return errLocked
	case errors.Is(err, settings.ErrBaseURL):
		return errBaseURLInvalid
	case errors.Is(err, settings.ErrTrusted):
		return errTrustedInvalid
	}
	return err
}
