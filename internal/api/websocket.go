// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/coder/websocket"

	"github.com/homelabza/skirl/internal/auth"
)

// serveWebSocket streams a subscription as one JSON text frame per event.
//
// Any origin is accepted, as ntfy does. This is safe because the ntfy
// routes ignore session cookies: a page on another site can only connect
// with credentials it already holds (the auth parameter), never with the
// browser's Skirl login. M1 limited browsers to Skirl's own origin, which
// mattered only while no route could tell a logged-in browser apart; with
// cookies confined to /api/v1 the restriction just broke cross-site
// subscribers.
func (h *Handler) serveWebSocket(w http.ResponseWriter, r *http.Request, s *subscription) {
	setTruncated(w, s.plan) // sent with the 101 response
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return // Accept has already written the HTTP error
	}
	defer func() { _ = conn.CloseNow() }()

	// CloseRead answers pings and close frames from the client; its context
	// ends when the client goes away.
	ctx := conn.CloseRead(r.Context())
	send := func(m *wireMessage) error {
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		defer cancel()
		return conn.Write(wctx, websocket.MessageText, mustJSON(m))
	}
	err = h.run(ctx, s, send)

	status, reason := websocket.StatusNormalClosure, ""
	select {
	case <-h.streamsDone:
		status, reason = websocket.StatusGoingAway, "server shutting down"
	default:
		if err != nil {
			status, reason = websocket.StatusPolicyViolation, closeReason(err)
		}
	}
	_ = conn.Close(status, reason)
}

// closeReason is the close frame's reason: fixed text, never an internal
// error.
func closeReason(err error) string {
	switch {
	case errors.Is(err, auth.ErrAccessEnded):
		return "access ended"
	case errors.Is(err, errTooSlow):
		return "too slow to keep up"
	}
	return "subscription ended"
}
