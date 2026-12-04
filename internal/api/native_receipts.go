// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"sync"

	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
)

// What a device's service worker sends this server (docs/specs/M4.md,
// docs/specs/T5.md, section 2): the receipt, which may name the worker's
// build, its report of a step of its push handler that failed, and that
// the person closed a repeats group's notification (RC7). None has a
// cookie: the receipt token (128 random bits, only ever inside the
// encrypted push) is the proof, and every token, unknown or malformed,
// gets the same 204. Both have the request limit of every /api/v1 route,
// against the device's address, except for what Skirl waits to hear
// (owed), and the server's log shows neither the token (LogPath) nor what
// the report says.

const (
	// maxReceiptBody caps a receipt's body, {"build":"…"}.
	maxReceiptBody = 1 << 10
	// maxFailureBody caps a report's body, {"build","step","error","message"}.
	maxFailureBody = 2 << 10
)

// receipt is the service worker's beacon that a notification arrived. A
// body that is missing, empty, too big or not JSON still counts as the
// receipt; only the build it would have named is not recorded. A receipt
// Skirl waits for is not counted against the request limit (owed).
func (h *Handler) receipt(w http.ResponseWriter, r *http.Request, c caller) {
	release, owed := h.owed(r, false)
	defer release()
	if !owed && !h.allowRequest(w, r, c) {
		return
	}
	in, _ := readReport[struct {
		Build string `json:"build"`
	}](w, r, maxReceiptBody)
	if err := h.push.Receipt(r.Context(), r.PathValue("token"), in.Build); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// closedReport is the worker's report that the person closed (or tapped)
// the notification of a repeats group the push with this token showed:
// nothing more of the group is pushed to that device until it ends
// (push.Service.Closed). The body is not read. The first report on such a
// delivery is not counted against the request limit (owed); a report sent
// again, one for a delivery of a message in no group and an unknown token
// are, and every token gets the same 204.
func (h *Handler) closedReport(w http.ResponseWriter, r *http.Request, c caller) {
	release, owed := h.claimed(r, "/closed", func() bool { return h.push.AwaitedClose(r.Context(), r.PathValue("token")) })
	defer release()
	if !owed && !h.allowRequest(w, r, c) {
		return
	}
	if err := h.push.Closed(r.Context(), r.PathValue("token")); err != nil {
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
// handler: the answer is always the receipt's. The first report on a
// delivery, naming a step of the handler, is not counted against the
// request limit (owed); any other is, before its body is read unless its
// token awaits a report.
func (h *Handler) handlerFailure(w http.ResponseWriter, r *http.Request, c caller) {
	release, owed := h.owed(r, true)
	defer release()
	if !owed && !h.allowRequest(w, r, c) {
		return
	}
	in, ok := readReport[failureRequest](w, r, maxFailureBody)
	if owed && (!ok || !push.HandlerStep(in.Step)) && !h.allowRequest(w, r, c) {
		return // a report that would keep nothing is no first report
	}
	if ok {
		if err := h.push.HandlerFailed(r.Context(), r.PathValue("token"), push.Failure(in)); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// owed says whether this request is one Skirl waits to hear (RC6): the
// receipt of a delivery it sent that is not confirmed yet, or (report)
// the first report of a failed step on one. Such a request is not counted
// against the request limit: a burst of pushes Skirl itself sent, four
// phones behind one address at nine a minute or one at ten a second, must
// not have its receipts refused, nor use up that address's allowance for
// everyone else there. It gets round nothing:
//
//   - Only a delivery's own token is owed, and it is 128 random bits that
//     only ever travel inside the encrypted push; made-up, malformed and
//     repeated tokens are counted as before. Past the limit an owed token
//     is answered 204 and any other 429, so the answer tells whether a
//     token is owed, but only to someone who already holds it.
//   - Each delivery is owed once: the receipt marks it received and a
//     report keeps a step on it, after which neither is owed again. A
//     report naming no step of the handler keeps nothing, so it is counted
//     (handlerFailure).
//   - While a request with a token is being answered, another with the
//     same token is not owed (claim): sending it many times at once gains
//     nothing (SEC2, AUTH1).
//   - Deliveries are made only by sending to a topic, within the sender's
//     own limits, to at most push.MaxDevices devices of each reader.
//
// release must be called when the request is answered.
func (h *Handler) owed(r *http.Request, report bool) (release func(), owed bool) {
	suffix := ""
	if report {
		suffix = "/failure"
	}
	return h.claimed(r, suffix, func() bool { return h.push.Awaited(r.Context(), r.PathValue("token"), report) })
}

// claimed is owed for any of the token's routes (suffix tells them apart):
// owed when nobody else is answering the same request now and awaited
// says Skirl waits to hear it.
func (h *Handler) claimed(r *http.Request, suffix string, awaited func() bool) (release func(), owed bool) {
	release, claimed := h.receipts.claim(r.PathValue("token") + suffix)
	if !claimed {
		return release, false
	}
	return release, awaited()
}

// receiptClaims are the receipt tokens being answered as owed right now.
type receiptClaims struct {
	mu sync.Mutex
	m  map[string]struct{}
}

// claim takes key if nobody holds it; release gives it back (a no-op if
// it was not taken).
func (c *receiptClaims) claim(key string) (release func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, held := c.m[key]; held {
		return func() {}, false
	}
	c.m[key] = struct{}{}
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.m, key)
	}, true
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
