// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Row states beyond the stored device states (docs/SPEC.md, section 9.5).
const (
	StateNotInstalled = "not_installed"
	StateBlocked      = "blocked"
	StateOff          = "off"
	StateUnsupported  = "unsupported"
	StateInsecure     = "insecure"
	StateNever        = "never"
)

// Row is one line of the admin's device list: a device, or for someone
// with no receiving device, what their browser last reported.
type Row struct {
	UserID      int64  `json:"user_id"`
	User        string `json:"user"`
	DisplayName string `json:"display_name"`
	// DeviceID is 0 for a row from a browser's report.
	DeviceID       int64  `json:"device_id,omitempty"`
	Label          string `json:"label"`
	State          string `json:"state"`
	Reason         string `json:"reason"`
	LastReceivedAt int64  `json:"last_received_at"`
	SeenAt         int64  `json:"seen_at,omitempty"`
	// WorkerBuild is the build of the device's service worker as it last
	// reported it ("" if it never did); NeedsUpdate: the device was sent a
	// push and its worker has not named the server's build
	// (store.Device.NeedsUpdate). LastError is the last step of its push
	// handler that failed (docs/specs/T5.md, section 2).
	WorkerBuild string        `json:"worker_build"`
	NeedsUpdate bool          `json:"needs_update"`
	LastError   *HandlerError `json:"last_error,omitempty"`
	// SEC3 A2: why it asks for a fresh confirmation ("" when it does not:
	// store.Device.Attention), the failure's reason when that is "failed",
	// and its history, newest first. Waiting counts the notifications the
	// push service took that it has not confirmed yet (it is off, asleep,
	// or its browser closed). SEC3 B6: Untied, set up before 1.0.0-test.12
	// and not tied to a sign-in yet. SEC3 DEV3: Moving, on the push key
	// that was replaced.
	Attention    string  `json:"attention,omitempty"`
	FailedReason string  `json:"failed_reason,omitempty"`
	History      []Event `json:"history,omitempty"`
	Waiting      int     `json:"waiting,omitempty"`
	Untied       bool    `json:"untied,omitempty"`
	Moving       bool    `json:"moving,omitempty"`
}

// Event is a line of a device's history (store.DeviceEvent): when, what
// ("confirmed", "failed", "build", "returned", "new_subscription"), and its
// detail (the build, the reason). The API's device answers use it too.
type Event struct {
	At     int64  `json:"at"`
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// EventsOf is a device's history for an answer.
func EventsOf(es []store.DeviceEvent) []Event {
	out := make([]Event, 0, len(es))
	for _, e := range es {
		out = append(out, Event{At: e.At, Kind: e.Kind, Detail: e.Detail})
	}
	return out
}

// HandlerError is a step of a device's push handler that failed, as its
// service worker reported it: the step, the error's name, its message, and
// when the server heard of it. The API's device and delivery answers use
// it too.
type HandlerError struct {
	Step    string `json:"step"`
	Error   string `json:"error"`
	Message string `json:"message"`
	At      int64  `json:"at"`
}

// HandlerErrorOf is e for an answer: nil when nothing was reported.
func HandlerErrorOf(e store.WorkerError) *HandlerError {
	if e.At == 0 {
		return nil
	}
	return &HandlerError{Step: e.Step, Error: e.Error, Message: e.Message, At: e.At}
}

// Summary is the device list and its counts.
type Summary struct {
	Rows []Row `json:"rows"`
	// Devices counts stored devices; People active users; NotReceiving
	// the active users with no receiving device.
	Devices      int            `json:"devices"`
	People       int            `json:"people"`
	NotReceiving int            `json:"not_receiving"`
	ByState      map[string]int `json:"by_state"`
}

// Summarise is SummariseAt now, with no push key replaced.
func Summarise(ctx context.Context, st store.Store, ws int64, workerBuild string) (Summary, error) {
	return SummariseAt(ctx, st, ws, workerBuild, time.Now().Unix(), "")
}

// SummariseAt lists every active user's devices and, for each user with no
// receiving device, their browser's last report (or "No sign-in yet").
// workerBuild is the server's build of the service worker ("" when it is
// not known), which says whether a device needs an update; now decides
// which confirmations are old (store.Device.Attention); previousKey is the
// push key that was replaced, while devices are on it ("" for none).
func SummariseAt(ctx context.Context, st store.Store, ws int64, workerBuild string, now int64, previousKey string) (Summary, error) {
	users, err := st.ListUsers(ctx, ws)
	if err != nil {
		return Summary{}, err
	}
	devices, err := st.AllDevices(ctx, ws)
	if err != nil {
		return Summary{}, err
	}
	seen, err := st.ClientsSeen(ctx, ws)
	if err != nil {
		return Summary{}, err
	}
	newest := map[int64]store.ClientSeen{} // ClientsSeen is newest first
	for _, c := range seen {
		if _, ok := newest[c.UserID]; !ok {
			newest[c.UserID] = c
		}
	}
	byUser := map[int64][]store.AdminDevice{}
	sum := Summary{ByState: map[string]int{}}
	ids := make([]int64, 0, len(devices))
	for _, d := range devices {
		byUser[d.UserID] = append(byUser[d.UserID], d)
		ids = append(ids, d.ID)
	}
	histories, err := st.DeviceHistories(ctx, ids)
	if err != nil {
		return Summary{}, err
	}
	for _, u := range users {
		if !u.Active() {
			continue
		}
		sum.People++
		receiving := false
		for _, d := range byUser[u.ID] {
			sum.Devices++
			sum.ByState[d.State]++
			receiving = receiving || d.State == store.DeviceReceiving
			r := deviceRow(u, d, workerBuild, now)
			r.History = EventsOf(histories[d.ID])
			r.Moving = previousKey != "" && d.VAPIDKey == previousKey && d.State != store.DeviceFailing
			sum.Rows = append(sum.Rows, r)
		}
		if receiving {
			continue
		}
		sum.NotReceiving++
		c, ok := newest[u.ID]
		switch {
		case !ok && len(byUser[u.ID]) == 0 && u.LastLoginAt > 0:
			// Signed in, but nowhere that reported or registered a device:
			// a shared computer gets no notifications, and reports nothing.
			sum.Rows = append(sum.Rows, Row{UserID: u.ID, User: u.Username, DisplayName: u.DisplayName,
				Label: "No device yet", State: StateOff,
				Reason: "Signed in, but notifications are not on in any browser yet. A sign-in on a shared computer never gets them."})
		case !ok && len(byUser[u.ID]) == 0:
			sum.Rows = append(sum.Rows, Row{UserID: u.ID, User: u.Username, DisplayName: u.DisplayName,
				Label: "No browser yet", State: StateNever, Reason: "No sign-in yet."})
		case ok && (c.Push != store.PushOn || len(byUser[u.ID]) == 0):
			// A device row already tells an "on" browser's story.
			label, state, reason := ClientState(c)
			sum.Rows = append(sum.Rows, Row{UserID: u.ID, User: u.Username, DisplayName: u.DisplayName,
				Label: label, State: state, Reason: reason, SeenAt: c.SeenAt})
		}
	}
	return sum, nil
}

func deviceRow(u store.User, d store.AdminDevice, workerBuild string, now int64) Row {
	r := Row{UserID: u.ID, User: u.Username, DisplayName: u.DisplayName, DeviceID: d.ID, Label: d.Label,
		State: d.State, LastReceivedAt: d.LastReceivedAt, WorkerBuild: d.WorkerBuild,
		NeedsUpdate: d.NeedsUpdate(workerBuild), LastError: HandlerErrorOf(d.LastError),
		Attention: d.Attention(now), Waiting: d.Waiting, Untied: d.SessionHash == ""}
	if r.Attention == store.AttentionFailed {
		r.FailedReason = d.FailedReason
	}
	switch d.State {
	case store.DeviceWaiting:
		switch {
		case d.Waiting == 1:
			r.Reason = "1 message is waiting. It arrives when the browser is running."
		case d.Waiting > 1:
			r.Reason = fmt.Sprintf("%d messages are waiting. They arrive when the browser is running.", d.Waiting)
		default:
			r.Reason = "No notification has arrived yet."
		}
	case store.DeviceFailing:
		r.Reason = capitalise(d.StateReason)
		if r.Reason != "" && !strings.HasSuffix(r.Reason, ".") {
			r.Reason += "."
		}
	}
	return r
}

// Browsers and systems as the web app names them (web/src/push/state.ts).
var (
	browsers  = `Edge|Firefox|Samsung Internet|Chrome|Safari|Browser`
	systems   = `iOS|iPadOS|Android|Windows|macOS|ChromeOS|Linux|Unknown`
	platforms = regexp.MustCompile(`^(` + browsers + `) on (` + systems + `)$`)
)

// ValidPlatform reports whether p is "<browser> on <system>" as the web
// app reports it.
func ValidPlatform(p string) bool { return platforms.MatchString(p) }

// ValidPush reports whether s is a state a browser may report.
func ValidPush(s string) bool {
	switch s {
	case store.PushOn, store.PushOff, store.PushBlocked, store.PushUnsupported, store.PushNotInstalled, store.PushInsecure:
		return true
	}
	return false
}

// ClientState turns a browser's report into a row's label, state and
// reason (docs/SPEC.md, section 9.5). The reason is about the browser the
// label names, whoever reads it: the list is every person's, and neither
// the server nor the reader's page can tell which report, if any, came
// from the reader's own browser (a report names a platform, not a
// browser), so it never says "this browser" or "here" (RC1, item 7).
func ClientState(c store.ClientSeen) (label, state, reason string) {
	m := platforms.FindStringSubmatch(c.Platform)
	browser, system := "Browser", "Unknown"
	if m != nil {
		browser, system = m[1], m[2]
	}
	apple := map[string]string{"iOS": "iPhone", "iPadOS": "iPad"}[system]
	switch {
	case apple != "" && c.Installed:
		label = apple + ", Home Screen app"
	case apple != "":
		label = apple + ", " + browser + " tab"
	case c.Installed:
		label = browser + " on " + system + ", installed"
	default:
		label = browser + " on " + system
	}
	switch c.Push {
	case store.PushNotInstalled:
		device := "iPhones"
		if apple == "iPad" {
			device = "iPads"
		}
		return label, StateNotInstalled, device + " only get notifications from the Home Screen app, not from a " + browser + " tab."
	case store.PushBlocked:
		return label, StateBlocked, "Notifications are blocked in that browser."
	case store.PushUnsupported:
		return label, StateUnsupported, "That browser cannot receive notifications."
	case store.PushInsecure:
		return label, StateInsecure, "Skirl was opened in that browser over plain HTTP; notifications need HTTPS."
	case store.PushOn:
		return label, store.DeviceWaiting, "Notifications are on, but none has arrived yet."
	}
	return label, StateOff, "Notifications are not turned on in that browser."
}
