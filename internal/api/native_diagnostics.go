// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
)

// The Diagnostics page (docs/specs/M5.md, sections 2, 3 and 5).

const (
	// recentMessages is how many messages Recent deliveries shows.
	recentMessages = 20
	// clientSeenEvery is how often an unchanged browser report is
	// written: once a day.
	clientSeenEvery = 24 * 60 * 60
)

type diagnosticsJSON struct {
	Last *diagnostics.Run `json:"last"`
	// Running: a run is under way; its result replaces Last when it ends
	// (a "changed" event says so, live.go).
	Running bool `json:"running"`
}

// runDiagnostics runs the server-side checks.
func (h *Handler) runDiagnostics(w http.ResponseWriter, r *http.Request, _ caller) {
	if h.diagnostics == nil {
		writeError(w, h.log, r, errNoSuchThing)
		return
	}
	run, err := h.diagnostics.Run(r.Context(), diagnostics.Asked)
	switch {
	case errors.Is(err, diagnostics.ErrRunning):
		writeError(w, h.log, r, errDiagnosticsRunning)
	case errors.Is(err, diagnostics.ErrTooMany):
		writeError(w, h.log, r, tooMany(errTooManyRuns, diagnosticsWait))
	case err != nil:
		h.fail(w, r, err)
	default:
		writeJSON(w, http.StatusOK, diagnosticsJSON{Last: &run})
	}
}

// diagnosticsWait is the Retry-After of a refused run: one run comes back
// every 10 s.
const diagnosticsWait = 10 * time.Second

// lastDiagnostics returns the last run as it is now, or null: the stored
// run with every check that reads only Skirl's own data worked out again
// (diagnostics.Runner.Current), so the cards say what the device list and
// the delivery counts say.
func (h *Handler) lastDiagnostics(w http.ResponseWriter, r *http.Request, _ caller) {
	var out diagnosticsJSON
	if h.diagnostics != nil {
		last, err := h.diagnostics.Current(r.Context())
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out.Last = last
		// A result older than diagnostics.StaleAfter is checked again in
		// the background (docs/specs/T1a.md, section 2).
		out.Running = h.diagnostics.Refresh(r.Context(), last)
	}
	writeJSON(w, http.StatusOK, out)
}

// adminDevices lists everyone's devices, and who is not receiving: the
// list the devices checks count (diagnostics.Runner.Devices).
func (h *Handler) adminDevices(w http.ResponseWriter, r *http.Request, _ caller) {
	var sum diagnostics.Summary
	var err error
	if h.diagnostics != nil {
		sum, err = h.diagnostics.Devices(r.Context())
	} else {
		sum, err = diagnostics.SummariseAt(r.Context(), h.store, h.workspaceID, h.workerBuild, h.now().Unix(), h.push.PreviousKey())
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if sum.Rows == nil {
		sum.Rows = []diagnostics.Row{}
	}
	writeJSON(w, http.StatusOK, sum)
}

// adminTestDevice sends a test notification to any user's device.
func (h *Handler) adminTestDevice(w http.ResponseWriter, r *http.Request, c caller) {
	if h.push == nil {
		writeError(w, h.log, r, errPushOff)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, h.log, r, errNoSuchThing)
		return
	}
	ctx := r.Context()
	d, err := h.store.DeviceInWorkspace(ctx, h.workspaceID, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	owner, err := h.store.UserByID(ctx, h.workspaceID, d.UserID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if ok, wait := h.push.AllowTest(c.id.UserID()); !ok {
		writeError(w, h.log, r, tooMany(errTooManyTests, wait))
		return
	}
	row, err := h.push.Test(ctx, owner, d)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("test notification sent to another user's device", "device", d.ID, "owner", owner.Username, "by", c.id.User.Username)
	out := toDeliveryJSON(row)
	out.DeviceLabel, out.DevicePlatform = d.Label, d.Platform
	writeJSON(w, http.StatusOK, out)
}

type notReceivedJSON struct {
	User     string `json:"user"`
	Device   string `json:"device"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
}

type recentDeliveryJSON struct {
	ID          string            `json:"id"`
	Topic       string            `json:"topic"`
	Time        int64             `json:"time"`
	Counts      map[string]int    `json:"counts"`
	Total       int               `json:"total"`
	NotReceived []notReceivedJSON `json:"not_received"`
	// A repeats group of two or more (RC7), summed up by device: how many
	// messages it holds; its deliveries by status as the deliveries check
	// counts them ("failed" without those stopped for lost access, which
	// are "stopped"; the repeats grouped left out); the repeats grouped
	// with a device's notification (not pushed) and the quiet updates
	// pushed. Builder P.
	Group      *recentGroupJSON `json:"group,omitempty"`
	Deliveries map[string]int   `json:"deliveries,omitempty"`
	Grouped    int              `json:"grouped,omitempty"`
	Updates    int              `json:"updates,omitempty"`
}

type recentGroupJSON struct {
	Seq   int64 `json:"seq"`
	Count int   `json:"count"`
	First int64 `json:"first"`
	Last  int64 `json:"last"`
}

// recentDeliveries sums up the delivery log of the newest messages.
func (h *Handler) recentDeliveries(w http.ResponseWriter, r *http.Request, _ caller) {
	list, err := h.store.RecentDeliveries(r.Context(), h.workspaceID, recentMessages)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]recentDeliveryJSON, 0, len(list))
	for _, md := range list {
		j := recentDeliveryJSON{ID: md.ID, Topic: md.Topic, Time: md.Time, Counts: md.Counts, NotReceived: []notReceivedJSON{},
			Grouped: md.Grouped, Updates: md.Updates}
		if g := md.Group; g != nil {
			j.Group = &recentGroupJSON{Seq: g.Seq, Count: g.Count, First: g.First, Last: g.Last}
			j.Deliveries = groupDeliveries(md)
		}
		for _, n := range md.Counts {
			j.Total += n
		}
		for _, d := range md.NotReceived {
			j.NotReceived = append(j.NotReceived, notReceivedJSON{User: d.Username, Device: d.DeviceLabel, Platform: d.Platform, Status: d.Status, Reason: d.Reason})
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, out)
}

// groupDeliveries is a group's deliveries by status as the deliveries
// check counts them: a failure Skirl stopped because the person may no
// longer read the topic is "stopped", not "failed".
func groupDeliveries(md store.MessageDeliveries) map[string]int {
	out := map[string]int{}
	for st, n := range md.Deliveries {
		out[st] = n
	}
	for reason, n := range md.Failures {
		if push.FailureKind(reason) == push.FailNoAccess {
			out[store.DeliveryFailed] -= n
			out["stopped"] += n
		}
	}
	if out[store.DeliveryFailed] == 0 {
		delete(out, store.DeliveryFailed)
	}
	return out
}

type clientSeenRequest struct {
	Platform  string `json:"platform"`
	Installed bool   `json:"installed"`
	Push      string `json:"push"`
}

// clientSeen keeps what one of the caller's browsers can do about
// notifications, at most one write a day per browser unless it changed.
func (h *Handler) clientSeen(w http.ResponseWriter, r *http.Request, c caller) {
	var in clientSeenRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if !diagnostics.ValidPlatform(in.Platform) || !diagnostics.ValidPush(in.Push) {
		h.fail(w, r, errClientInvalid)
		return
	}
	if _, err := h.store.SeeClient(r.Context(), store.ClientSeen{WorkspaceID: h.workspaceID, UserID: c.id.UserID(),
		Platform: in.Platform, Installed: in.Installed, Push: in.Push, SeenAt: h.now().Unix()}, clientSeenEvery); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
