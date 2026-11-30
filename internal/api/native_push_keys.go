// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"

	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
)

// Replacing the push key pair (SEC3 DEV3; push/rotate.go). An admin
// replaces it here, in the running server, which is the one that signs
// with both pairs while devices move and that must never hand a page a key
// it does not sign with. Each device then moves with its next push: its
// service worker asks for the key with that push's receipt token and sends
// its new subscription with the same token. Those two routes take no
// cookie, as the receipt does not: a locked session (40140) would stop
// the worker, and the token, only ever inside the encrypted push, is the
// proof. Opening Skirl on a device moves it too, through POST /devices.

// rotatePushKey replaces the pair and says how many devices have to move.
func (h *Handler) rotatePushKey(w http.ResponseWriter, r *http.Request, c caller) {
	if h.push == nil {
		writeError(w, h.log, r, errPushOff)
		return
	}
	rot, err := h.push.RotateKeys(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Warn("an admin replaced the push key pair", "admin", c.id.User.Username, "devices_moving", rot.Moving, "devices_gone", rot.Gone)
	writeJSON(w, http.StatusOK, map[string]any{"public_key": h.push.PublicKey(), "moving": rot.Moving, "gone": rot.Gone, "rotated_at": rot.At})
}

// moveKey answers the current public key to the worker of a device that
// has to move, proven by the receipt token of a push this server sent it.
func (h *Handler) moveKey(w http.ResponseWriter, r *http.Request, _ caller) {
	key, err := h.push.MoveKey(r.Context(), r.PathValue("token"))
	if errors.Is(err, push.ErrNoMove) {
		writeError(w, h.log, r, errNothingToMove)
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"public_key": key})
}

// maxMoveBody caps {"endpoint", "keys"}.
const maxMoveBody = 4 << 10

// moveDevice puts the worker's new subscription, made with the current
// key, on its device: the same row, session and history.
func (h *Handler) moveDevice(w http.ResponseWriter, r *http.Request, _ caller) {
	in, ok := readReport[registerRequest](w, r, maxMoveBody)
	if !ok {
		writeError(w, h.log, r, errPushEndpointInvalid.with("the body must be a push subscription as JSON"))
		return
	}
	d, err := h.push.Move(r.Context(), r.PathValue("token"), in.Endpoint, in.Keys.P256dh, in.Keys.Auth)
	var ee *push.EndpointError
	switch {
	case errors.Is(err, push.ErrNoMove):
		writeError(w, h.log, r, errNothingToMove)
		return
	case errors.As(err, &ee):
		writeError(w, h.log, r, errPushEndpointInvalid.with(ee.Reason))
		return
	case errors.Is(err, push.ErrKeys):
		writeError(w, h.log, r, errPushKeysInvalid)
		return
	case errors.Is(err, store.ErrConflict):
		writeError(w, h.log, r, errSubscriptionTaken)
		return
	case err != nil:
		h.fail(w, r, err)
		return
	}
	h.notifyTopics(d.UserID)
	w.WriteHeader(http.StatusNoContent)
}
