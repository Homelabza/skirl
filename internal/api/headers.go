// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"

	"github.com/homelabza/skirl/internal/settings"
)

// Headers wraps everything the server answers, the ntfy routes, /api/v1,
// /file/, the web app and what no route takes alike, with the headers
// every answer needs (SEC1 XSS4, XSS6 and DEPLOY3):
//
//   - X-Content-Type-Options: nosniff. Many answers carry text a sender
//     chose (the ntfy streams, raw above all, messages in JSON, errors that
//     quote a request), and a browser that sniffs could run one as a
//     script or style sheet of Skirl's own origin (<script src="/t/raw">).
//     With nosniff it runs a script only when it is labelled as one, and
//     no answer here is but the web app's own.
//   - Cross-Origin-Resource-Policy: same-origin on /api/v1, which only the
//     web app reads. The web app sets its own (internal/webui), /file/ its
//     same-site, and the ntfy routes, which pages on other sites call with
//     CORS as from ntfy, none.
//   - Cross-Origin-Opener-Policy: same-origin (SEC1 XSS6), so a page of
//     Skirl's gets a browsing context group of its own: a page on another
//     site that opened Skirl, or that Skirl opened, cannot reach its
//     window. The app opens other sites only with noopener and is never
//     a popup, so nothing it does needs an opener. Sent only where
//     browsers apply it, over HTTPS (as any proxy says, believed or not)
//     and at this computer's own names (localhost, 127.0.0.1, [::1]):
//     elsewhere on plain HTTP they ignore it, and Chromium says so on the
//     console of every page. Never on a file (/file/, and the app's
//     /api/v1/files/, SEC3 AUTHZ7): with its CSP sandbox, a
//     browser refuses to open such an answer in a tab at all (HTML,
//     "create navigation params by fetching").
//   - Strict-Transport-Security, over HTTPS, at the one name "HTTPS only"
//     was turned on at (settings.HSTS.Header): never over plain HTTP,
//     which browsers ignore anyway (RFC 6797 section 7.2), and never
//     before an admin turned it on from a page on HTTPS.
func (h *Handler) Headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr := w.Header()
		hdr.Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			hdr.Set("Cross-Origin-Resource-Policy", "same-origin")
		}
		if !isFile(r.URL.Path) && (h.secure(r) || saysHTTPS(r) || loopbackName(h.hostOf(r))) {
			hdr.Set("Cross-Origin-Opener-Policy", "same-origin")
		}
		if v := h.hsts(r); v != "" {
			hdr.Set("Strict-Transport-Security", v)
		}
		next.ServeHTTP(w, r)
	})
}

// saysHTTPS reports a proxy saying the browser used HTTPS, trusted or not:
// enough for Cross-Origin-Opener-Policy, which only protects the page, so
// a proxy Skirl does not believe yet (proxy mode off) still gets it; never
// enough for anything that trusts the browser more (cookies, HSTS).
func saysHTTPS(r *http.Request) bool {
	values := r.Header.Values("X-Forwarded-Proto")
	if len(values) == 0 {
		return false
	}
	parts := strings.Split(values[len(values)-1], ",")
	proto := strings.TrimSpace(parts[len(parts)-1])
	return strings.EqualFold(proto, "https") || strings.EqualFold(proto, "wss")
}

// loopbackName reports a host name browsers treat as potentially
// trustworthy on plain HTTP: localhost and its subdomains, and loopback
// addresses (W3C Secure Contexts, section 3.1).
func loopbackName(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	a, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil && a.IsLoopback()
}

// secure reports whether the browser reached Skirl over HTTPS, as far as
// Skirl can tell: TLS on this connection or, with proxy mode on, a trusted
// proxy's X-Forwarded-Proto (the same rule as the session cookie's).
func (h *Handler) secure(r *http.Request) bool {
	return r.TLS != nil || h.proxy().ForwardedHTTPS(r)
}

// hostOf is the host name the browser asked for, without its port.
func (h *Handler) hostOf(r *http.Request) string {
	return settings.HSTSHostName(h.proxy().ForwardedHost(r))
}

func (h *Handler) hsts(r *http.Request) string {
	if !h.secure(r) {
		return ""
	}
	return h.settings.Get().HSTS.Header(h.hostOf(r), h.now())
}

// hstsJSON is "HTTPS only" in Admin → Settings: what it is set to, and
// whether the page asking may turn it on (here, or why not).
type hstsJSON struct {
	On bool `json:"on"`
	// Host is the name it is on for, or was ("" never).
	Host   string `json:"host"`
	MaxAge int64  `json:"max_age"`
	// Forgetting is when Skirl stops telling browsers to forget it, after
	// it was turned off (Unix seconds; 0 when not forgetting).
	Forgetting int64 `json:"forgetting,omitempty"`
	// Here is the name this page is at; HereProblem why it cannot be
	// turned on from here: not_https, address or local_name ("" it can).
	Here        string `json:"here"`
	HereProblem string `json:"here_problem,omitempty"`
}

func (h *Handler) hstsSettings(r *http.Request) hstsJSON {
	s := h.settings.Get().HSTS
	out := hstsJSON{On: s.On, Host: s.Host, MaxAge: int64(settings.HSTSMaxAge.Seconds()), Here: h.hostOf(r)}
	if until := s.ChangedAt + out.MaxAge; !s.On && s.Host != "" && h.now().Unix() < until {
		out.Forgetting = until
	}
	out.HereProblem = hstsProblemCode(h.hstsHere(r))
	return out
}

// hstsHere is why "HTTPS only" cannot be turned on from this request: it
// did not come over HTTPS as Skirl sees it, or its host is an address or a
// local name. Turning it on from the page is how an admin confirms that
// HTTPS works at that name.
func (h *Handler) hstsHere(r *http.Request) error {
	if !h.secure(r) {
		return errHSTSNotHTTPS
	}
	switch err := settings.HSTSHostProblem(h.hostOf(r)); {
	case errors.Is(err, settings.ErrHSTSAddress):
		return errHSTSAddress
	case err != nil:
		return errHSTSLocalName
	}
	return nil
}

func hstsProblemCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errHSTSNotHTTPS):
		return "not_https"
	case errors.Is(err, errHSTSAddress):
		return "address"
	}
	return "local_name"
}

// isFile reports the two addresses a stored file is served at (serveFile).
func isFile(path string) bool {
	return strings.HasPrefix(path, "/file/") || strings.HasPrefix(path, "/api/v1/files/")
}
