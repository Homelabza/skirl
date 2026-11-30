// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
)

// NewDevProxy returns a handler that forwards requests to the Vite dev server
// at target, so `npm run dev` hot reload works while the Go server handles the
// API. WebSocket upgrades (Vite's HMR channel) are forwarded too. The
// licences are the server's own, as without it (licences.go).
func NewDevProxy(target *url.URL, log *slog.Logger) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			// SetURL also sets Host to the target's, which Vite's host check expects.
			pr.SetURL(target)
			pr.SetXForwarded()
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Warn("web dev server did not answer", "target", target.String(), "path", r.URL.Path, "err", err)
			msg := fmt.Sprintf("skirl: the web dev server at %s did not answer. Start it with: cd web && npm run dev", target)
			http.Error(w, msg, http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !serveLicence(w, r) {
			proxy.ServeHTTP(w, r)
		}
	})
}
