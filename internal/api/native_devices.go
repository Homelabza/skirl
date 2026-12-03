// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/webui"
)

const (
	maxDeviceLabel    = 128
	maxDevicePlatform = 64
	maxUserAgent      = 512
)

// deviceJSON never carries the endpoint or the keys. EndpointHash (SHA-256
// of the endpoint, hex) lets a browser find its own row.
type deviceJSON struct {
	ID             int64  `json:"id"`
	Label          string `json:"label"`
	Platform       string `json:"platform"`
	Installed      bool   `json:"installed"`
	Origin         string `json:"origin"`
	State          string `json:"state"`
	StateReason    string `json:"state_reason,omitempty"`
	CreatedAt      int64  `json:"created_at"`
	LastSeenAt     int64  `json:"last_seen_at"`
	LastSentAt     int64  `json:"last_sent_at,omitempty"`
	LastReceivedAt int64  `json:"last_received_at,omitempty"`
	EndpointHash   string `json:"endpoint_hash"`
	// What its service worker reported (docs/specs/T5.md, section 2): its
	// build ("" if it never said); whether it needs to open Skirl once to
	// update (it was sent a push and has not named the server's build,
	// store.Device.NeedsUpdate); and the last step of its push handler
	// that failed.
	WorkerBuild string                    `json:"worker_build"`
	NeedsUpdate bool                      `json:"needs_update"`
	LastError   *diagnostics.HandlerError `json:"last_error,omitempty"`
	// Session says which sign-in set the device up, seen from the caller's
	// (SEC2): "this" (the caller's own session: it goes when this session
	// ends), "other", or "none" (set up before 1.0.0-test.12; the app on
	// it ties it to its session when next opened). Absent in lists that
	// are not the caller's own.
	Session string `json:"session,omitempty"`
	// SEC3 A2: why it asks for a fresh confirmation, "" when it does not
	// (store.Device.Attention: "stale", "build" or "failed"), the reason
	// of the failure when it is "failed", and its history, newest first.
	Attention    string              `json:"attention,omitempty"`
	FailedReason string              `json:"failed_reason,omitempty"`
	History      []diagnostics.Event `json:"history,omitempty"`
	// Moving: its subscription is on the push key that was replaced; it
	// moves to the new one with its next notification (SEC3 DEV3).
	Moving bool `json:"moving,omitempty"`
}

func endpointHash(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])
}

// toOwnDeviceJSON is toDeviceJSON for a list of the caller's own devices.
func (h *Handler) toOwnDeviceJSON(d store.Device, session string) deviceJSON {
	j := h.toDeviceJSON(d)
	switch d.SessionHash {
	case "":
		j.Session = "none"
	case session:
		j.Session = "this"
	default:
		j.Session = "other"
	}
	return j
}

func (h *Handler) toDeviceJSON(d store.Device) deviceJSON {
	j := deviceJSON{ID: d.ID, Label: d.Label, Platform: d.Platform, Installed: d.Installed, Origin: d.Origin,
		State: d.State, StateReason: d.StateReason, CreatedAt: d.CreatedAt, LastSeenAt: d.LastSeenAt,
		LastSentAt: d.LastSentAt, LastReceivedAt: d.LastReceivedAt, EndpointHash: endpointHash(d.Endpoint),
		WorkerBuild: d.WorkerBuild, NeedsUpdate: d.NeedsUpdate(h.workerBuild), LastError: diagnostics.HandlerErrorOf(d.LastError),
		Attention: d.Attention(h.now().Unix())}
	if j.Attention == store.AttentionFailed {
		j.FailedReason = d.FailedReason
	}
	if prev := h.push.PreviousKey(); prev != "" && d.VAPIDKey == prev && d.State != store.DeviceFailing {
		j.Moving = true
	}
	return j
}

// withHistories adds each device's history to its JSON.
func (h *Handler) withHistories(r *http.Request, out []deviceJSON) []deviceJSON {
	ids := make([]int64, 0, len(out))
	for _, j := range out {
		ids = append(ids, j.ID)
	}
	hs, err := h.store.DeviceHistories(r.Context(), ids)
	if err != nil {
		h.log.Warn("could not read the devices' histories", "err", err)
		return out
	}
	for i := range out {
		out[i].History = diagnostics.EventsOf(hs[out[i].ID])
	}
	return out
}

type deliveryJSON struct {
	ID             int64  `json:"id"`
	DeviceID       int64  `json:"device_id"`
	DeviceLabel    string `json:"device_label,omitempty"`
	DevicePlatform string `json:"device_platform,omitempty"`
	Status         string `json:"status"`
	Reason         string `json:"reason,omitempty"`
	// Answer is what the push service said when it refused the push,
	// plain text (T6).
	Answer     string `json:"answer,omitempty"`
	Attempts   int    `json:"attempts"`
	CreatedAt  int64  `json:"created_at"`
	SentAt     int64  `json:"sent_at,omitempty"`
	ReceivedAt int64  `json:"received_at,omitempty"`
	// Handler is the newest step of the device's push handler that failed
	// for this delivery, when one was reported.
	Handler *diagnostics.HandlerError `json:"handler,omitempty"`
	// Grouped: a repeat on a device already alerted for its group (RC7):
	// skipped as grouped, or pushed quietly as an update. ClosedAt: when
	// the device said the person closed its notification. Builder P.
	Grouped  bool  `json:"grouped,omitempty"`
	ClosedAt int64 `json:"closed_at,omitempty"`
}

func toDeliveryJSON(d store.Delivery) deliveryJSON {
	return deliveryJSON{ID: d.ID, DeviceID: d.DeviceID, Status: d.Status, Reason: d.Reason, Answer: d.Answer, Attempts: d.Attempts,
		CreatedAt: d.CreatedAt, SentAt: d.SentAt, ReceivedAt: d.ReceivedAt, Handler: diagnostics.HandlerErrorOf(d.Handler),
		Grouped: d.Grouped, ClosedAt: d.ClosedAt}
}

// NotifyTopics tells a user's open tabs to refresh (the push service calls
// it when a device turns failing).
func (h *Handler) NotifyTopics(userID int64) { h.notifyTopics(userID) }

// pushKey is what a browser subscribes with, and the build its service
// worker should be ("" when the server does not know), so a page can tell
// that its worker is behind without being an admin.
func (h *Handler) pushKey(w http.ResponseWriter, r *http.Request, _ caller) {
	if h.push == nil {
		writeError(w, h.log, r, errPushOff)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"public_key": h.push.PublicKey(), "worker_build": h.workerBuild})
}

// requestOrigin is the scheme and host this request reached the server at,
// and whether a browser's notifications may come from there: https, or
// http on this machine.
func (h *Handler) requestOrigin(r *http.Request) (string, bool) {
	scheme := "http"
	if r.TLS != nil || h.proxy().ForwardedHTTPS(r) {
		scheme = "https"
	}
	host := strings.ToLower(h.proxy().ForwardedHost(r))
	origin := scheme + "://" + host
	if scheme == "https" {
		return origin, true
	}
	return origin, isLocalHost(host)
}

func isLocalHost(hostport string) bool {
	host := hostport
	if u, err := url.Parse("http://" + hostport); err == nil {
		host = u.Hostname()
	}
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "127.0.0.1" || host == "::1"
}

type registerRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	Label     string `json:"label"`
	Platform  string `json:"platform"`
	Installed bool   `json:"installed"`
	// SEC3: the build of the browser's service worker, the push key its
	// subscription was made with (base64url, as /push/key gives it), and
	// the endpoint of the subscription this one replaces. All optional.
	Build            string `json:"build"`
	ServerKey        string `json:"server_key"`
	PreviousEndpoint string `json:"previous_endpoint"`
}

// registerDevice stores this browser's push subscription for the caller.
func (h *Handler) registerDevice(w http.ResponseWriter, r *http.Request, c caller) {
	if h.push == nil {
		writeError(w, h.log, r, errPushOff)
		return
	}
	// A shared computer shows the next person what arrives for this one:
	// no notifications there (SEC2).
	if c.session.Kind == store.SessionShared {
		writeError(w, h.log, r, errSharedNoPush)
		return
	}
	var in registerRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	origin, ok := h.requestOrigin(r)
	if got := strings.ToLower(r.Header.Get("Origin")); got != origin {
		writeError(w, h.log, r, errOriginInvalid.with("the Origin header must be "+origin))
		return
	}
	if !ok {
		writeError(w, h.log, r, errOriginInvalid.with("notifications need https (or http on localhost)"))
		return
	}
	if err := h.push.CheckEndpoint(in.Endpoint); err != nil {
		var ee *push.EndpointError
		if errors.As(err, &ee) {
			writeError(w, h.log, r, errPushEndpointInvalid.with(ee.Reason))
			return
		}
		h.fail(w, r, err)
		return
	}
	if _, err := push.CheckKeys(in.Keys.P256dh, in.Keys.Auth); err != nil {
		writeError(w, h.log, r, errPushKeysInvalid)
		return
	}
	if len(in.Label) > maxDeviceLabel || len(in.Platform) > maxDevicePlatform || auth.CheckLabel(in.Label) != nil || !utf8.ValidString(in.Platform) {
		h.fail(w, r, errNameInvalid)
		return
	}
	ua := r.UserAgent()
	if len(ua) > maxUserAgent || !utf8.ValidString(ua) {
		ua = strings.ToValidUTF8(ua[:min(len(ua), maxUserAgent)], "")
	}
	// A subscription made with a key this server no longer has could
	// never be pushed to: the page subscribes again (SEC3 DEV3, E3). A
	// browser that does not say which key (Safari may not) keeps what the
	// server recorded for it; a new one is taken to be on the current key.
	key := in.ServerKey
	if key != "" && !h.push.KnownKey(key) {
		writeError(w, h.log, r, errOldPushKey)
		return
	}
	previous := in.PreviousEndpoint
	if len(previous) > 2048 || previous == in.Endpoint {
		previous = ""
	}
	now := h.now().Unix()
	d := &store.Device{
		WorkspaceID: h.workspaceID, UserID: c.id.UserID(), Kind: store.DeviceWebPush, Label: in.Label, UserAgent: ua,
		Platform: in.Platform, Installed: in.Installed, Origin: origin, Endpoint: in.Endpoint,
		P256dh: in.Keys.P256dh, Auth: in.Keys.Auth, CreatedAt: now, LastSeenAt: now,
		// The device lives and dies with this session (DEV1).
		SessionHash: c.id.SessionHash,
		// The same browser again keeps its history (SEC3 A2).
		VAPIDKey: key, ReportedBuild: workerBuildOf(in.Build), PreviousEndpoint: previous,
	}
	existed := false
	if list, err := h.store.ListDevices(r.Context(), h.workspaceID, c.id.UserID()); err == nil {
		for _, e := range list {
			existed = existed || e.Endpoint == in.Endpoint
		}
	}
	moved, err := h.store.RegisterDevice(r.Context(), d, push.MaxDevices)
	if errors.Is(err, store.ErrLimit) {
		writeError(w, h.log, r, errTooManyDevices)
		return
	}
	if errors.Is(err, store.ErrConflict) {
		writeError(w, h.log, r, errSubscriptionTaken)
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if moved {
		h.log.Info("a browser's push registration moved to another user", "user", c.id.User.Username)
	}
	if previous != "" {
		h.push.Retire(r.Context()) // it may have been the last device on a replaced key
	}
	h.notifyTopics(c.id.UserID())
	status := http.StatusCreated
	if existed {
		status = http.StatusOK
	}
	out := h.withHistories(r, []deviceJSON{h.toOwnDeviceJSON(*d, c.id.SessionHash)})
	writeJSON(w, status, out[0])
}

// workerBuildOf is the build a page reported for its worker, or "" when it
// is not a build.
func workerBuildOf(b string) string {
	if webui.ValidBuild(b) {
		return b
	}
	return ""
}

func (h *Handler) listDevices(w http.ResponseWriter, r *http.Request, c caller) {
	list, err := h.store.ListDevices(r.Context(), h.workspaceID, c.id.UserID())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]deviceJSON, 0, len(list))
	for _, d := range list {
		out = append(out, h.toOwnDeviceJSON(d, c.id.SessionHash))
	}
	writeJSON(w, http.StatusOK, h.withHistories(r, out))
}

// device is one of the caller's devices, by the {id} in the path; another
// user's device is the same 404 as none.
func (h *Handler) device(r *http.Request, c caller) (store.Device, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return store.Device{}, store.ErrNotFound
	}
	return h.store.DeviceByID(r.Context(), h.workspaceID, c.id.UserID(), id)
}

type renameRequest struct {
	Label string `json:"label"`
}

func (h *Handler) renameDevice(w http.ResponseWriter, r *http.Request, c caller) {
	d, err := h.device(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in renameRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if len(in.Label) > maxDeviceLabel || auth.CheckLabel(in.Label) != nil {
		h.fail(w, r, errNameInvalid)
		return
	}
	if d, err = h.store.RenameDevice(r.Context(), h.workspaceID, c.id.UserID(), d.ID, strings.TrimSpace(in.Label)); err != nil {
		h.fail(w, r, err)
		return
	}
	h.notifyTopics(c.id.UserID())
	writeJSON(w, http.StatusOK, h.toOwnDeviceJSON(d, c.id.SessionHash))
}

func (h *Handler) deleteDevice(w http.ResponseWriter, r *http.Request, c caller) {
	d, err := h.device(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.store.DeleteDevice(r.Context(), h.workspaceID, c.id.UserID(), d.ID); err != nil {
		h.fail(w, r, err)
		return
	}
	h.notifyTopics(c.id.UserID())
	w.WriteHeader(http.StatusNoContent)
}

// testDevice sends a test notification to one device: 6 a minute per user.
func (h *Handler) testDevice(w http.ResponseWriter, r *http.Request, c caller) {
	if h.push == nil {
		writeError(w, h.log, r, errPushOff)
		return
	}
	d, err := h.device(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if ok, wait := h.push.AllowTest(c.id.UserID()); !ok {
		writeError(w, h.log, r, tooMany(errTooManyTests, wait))
		return
	}
	row, err := h.push.Test(r.Context(), *c.id.User, d)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := toDeliveryJSON(row)
	out.DeviceLabel, out.DevicePlatform = d.Label, d.Platform
	writeJSON(w, http.StatusOK, out)
}

// messageDeliveries lists a message's delivery rows for the caller's own
// devices.
func (h *Handler) messageDeliveries(w http.ResponseWriter, r *http.Request, c caller) {
	m, err := h.message(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	rows, err := h.store.DeliveriesForMessage(r.Context(), c.id.UserID(), m.Seq)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]deliveryJSON, 0, len(rows))
	for _, v := range rows {
		j := toDeliveryJSON(v.Delivery)
		j.DeviceLabel, j.DevicePlatform = v.DeviceLabel, v.DevicePlatform
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, out)
}

type subscriptionPushRequest struct {
	MutedUntil  *int64 `json:"muted_until"`
	MinPriority *int   `json:"min_priority"`
}

// setSubscriptionPush sets a subscribed topic's mute and minimum priority.
func (h *Handler) setSubscriptionPush(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.readableTopic(r, c, r.PathValue("name"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in subscriptionPushRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	stats, err := h.store.TopicStats(r.Context(), c.id.UserID(), []int64{t.ID}, h.now().Unix())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	cur := stats[t.ID]
	if !cur.Subscribed {
		writeError(w, h.log, r, errNotSubscribed)
		return
	}
	muted, minPrio := cur.MutedUntil, cur.MinPriority
	if in.MutedUntil != nil {
		muted = *in.MutedUntil
		if muted < 0 || muted > store.MutedForever {
			writeError(w, h.log, r, errParamInvalid.with("muted_until must be 0, a Unix time, or "+strconv.FormatInt(store.MutedForever, 10)))
			return
		}
	}
	if in.MinPriority != nil {
		minPrio = *in.MinPriority
		if minPrio < 1 || minPrio > 5 {
			writeError(w, h.log, r, errParamInvalid.with("min_priority must be 1 to 5"))
			return
		}
	}
	if err := h.store.SetSubscriptionPush(r.Context(), c.id.UserID(), t.ID, muted, minPrio); err != nil {
		h.fail(w, r, err)
		return
	}
	h.notifyTopics(c.id.UserID())
	h.writeOneTopic(w, r, c, t)
}
