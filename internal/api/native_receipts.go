// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
)

// What a device's service worker sends this server (docs/specs/M4.md,
// docs/specs/T5.md, section 2): the receipt, which may name the worker's
// build, and its report of a step of its push handler that failed. Neither
// has a cookie: the receipt token (128 random bits, only ever inside the
// encrypted push) is the proof, and every token, unknown or malformed,
// gets the same 204. Both have the request limit of every /api/v1 route
// (native), and the server's log shows neither the token (LogPath) nor
// what the report says.

const (
	// maxReceiptBody caps a receipt's body, {"build":"…"}.
	maxReceiptBody = 1 << 10
	// maxFailureBody caps a report's body, {"build","step","error","message"}.
	maxFailureBody = 2 << 10
)

// receipt is the service worker's beacon that a notification arrived. A
// body that is missing, empty, too big or not JSON still counts as the
// receipt; only the build it would have named is not recorded.
func (h *Handler) receipt(w http.ResponseWriter, r *http.Request, _ caller) {
	in, _ := readReport[struct {
		Build string `json:"build"`
	}](w, r, maxReceiptBody)
	if err := h.push.Receipt(r.Context(), r.PathValue("token"), in.Build); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type failureRequest struct {
	Build   string `json:"build"`
	Step    string `json:"step"`
	Error   string `json:"error"`
	Message string `json:"message"`
}

// handlerFailure is the worker's report that a step of its push handler
// failed. A report that is too big or not JSON is dropped without a word,
// as push.Service.HandlerFailed drops one that names no step of the
// handler: the answer is always the receipt's.
func (h *Handler) handlerFailure(w http.ResponseWriter, r *http.Request, _ caller) {
	if in, ok := readReport[failureRequest](w, r, maxFailureBody); ok {
		if err := h.push.HandlerFailed(r.Context(), r.PathValue("token"), push.Failure(in)); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// readReport reads a worker's JSON body of at most limit bytes, and says
// whether it could; when it could not, the value is empty. Fields it does
// not know are ignored, so a newer worker's report still counts.
func readReport[T any](w http.ResponseWriter, r *http.Request, limit int64) (T, bool) {
	var v T
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || len(body) == 0 {
		return v, false
	}
	if json.Unmarshal(body, &v) != nil {
		var empty T
		return empty, false
	}
	return v, true
}

// getDelivery is one delivery, for its device's owner or an admin: how
// "Check this device" and the admin's Send a test follow a test until it
// arrives (the pages also hear "deliveries" change). Anyone else gets the
// same 404 as an id that does not exist.
func (h *Handler) getDelivery(w http.ResponseWriter, r *http.Request, c caller) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.fail(w, r, store.ErrNotFound)
		return
	}
	v, err := h.store.DeliveryInWorkspace(r.Context(), h.workspaceID, id)
	if err == nil && v.UserID != c.id.UserID() && !c.id.Admin() {
		err = store.ErrNotFound
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := toDeliveryJSON(v.Delivery)
	out.DeviceLabel, out.DevicePlatform = v.DeviceLabel, v.DevicePlatform
	writeJSON(w, http.StatusOK, out)
}
