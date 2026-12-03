// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"

	"github.com/homelabza/skirl/internal/auth"
)

// The request limit on /api/v1 (native, and the receipts' handlers).

// appRead reports a request the app's own reads allowance counts
// (ratelimit.Limiter.AllowAppRead, RC6): one that only reads, GET or HEAD
// (the event stream too), made with a live browser session. A token or a
// password is never one, even beside a session cookie (the token is what
// authenticates then), and no request that changes anything is: those
// count against the person's one allowance, as their scripts' do.
func appRead(r *http.Request, id auth.Identity) bool {
	return id.SessionHash != "" && id.Token == nil && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// allowRequest takes the request from its caller's allowance, or answers
// 429 (42901, with Retry-After) and says false.
func (h *Handler) allowRequest(w http.ResponseWriter, r *http.Request, c caller) bool {
	allow := h.limits.AllowRequest
	if appRead(r, c.id) {
		allow = h.limits.AllowAppRead
	}
	ok, wait := allow(c.visitor())
	if !ok {
		h.refusedRequest(r, c.id, c.addr)
		writeError(w, h.log, r, tooMany(errTooManyRequests, wait))
	}
	return ok
}
