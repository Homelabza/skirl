// SPDX-License-Identifier: AGPL-3.0-only

package store

import "context"

// Notification states a browser reports (POST /api/v1/clients/seen).
const (
	PushOn           = "on"
	PushOff          = "off"
	PushBlocked      = "blocked"
	PushUnsupported  = "unsupported"
	PushNotInstalled = "not_installed"
	PushInsecure     = "insecure"
)

// ClientSeen is what one of a user's browsers last reported.
type ClientSeen struct {
	WorkspaceID int64
	UserID      int64
	Platform    string
	Installed   bool
	Push        string
	SeenAt      int64
}

// AdminDevice is a device with its owner, for the admin's list.
type AdminDevice struct {
	Device
	Username    string
	DisplayName string
	// Waiting counts this device's deliveries the push service accepted
	// that have no receipt yet.
	Waiting int
}

// MessageDeliveries is one message's delivery log, summed up.
type MessageDeliveries struct {
	Seq    int64
	ID     string
	Topic  string
	Time   int64
	Counts map[string]int // by status
	// NotReceived lists the deliveries that did not arrive, with their
	// device and owner.
	NotReceived []DeliveryDetail
	// Group is the message's repeats group (RC7), nil for none and for a
	// group of one, which reads as any message. Then the item is the whole
	// group, by its newest message that has deliveries: Counts and
	// NotReceived are by device (what the group came to on each: its best
	// push, else why it was skipped); Deliveries counts its deliveries by
	// status, as the deliveries check counts them (the repeats grouped
	// left out), and Failures its failed ones by reason; Grouped counts
	// the repeats not pushed to a device already alerted, Updates those
	// pushed to one as a quiet update.
	Group                *Group
	Deliveries, Failures map[string]int
	Grouped, Updates     int
}

// DeliveryDetail is one delivery that did not arrive.
type DeliveryDetail struct {
	Username    string
	DeviceLabel string
	Platform    string
	Status      string
	Reason      string
}

// DiagnosticsStore answers the Diagnostics page.
type DiagnosticsStore interface {
	// SeeClient stores what a browser reported. An unchanged row is
	// written again only when its last write is at least minAge seconds
	// old; written says whether this call wrote.
	SeeClient(ctx context.Context, c ClientSeen, minAge int64) (written bool, err error)
	// ClientsSeen lists every row of the workspace, newest first.
	ClientsSeen(ctx context.Context, workspaceID int64) ([]ClientSeen, error)
	// AllDevices lists every user's devices, by owner then newest first.
	AllDevices(ctx context.Context, workspaceID int64) ([]AdminDevice, error)
	// DeviceInWorkspace returns any user's device; ErrNotFound otherwise.
	DeviceInWorkspace(ctx context.Context, workspaceID, id int64) (Device, error)
	// RecentDeliveries sums up the newest messages that have deliveries.
	RecentDeliveries(ctx context.Context, workspaceID int64, limit int) ([]MessageDeliveries, error)
	// DeliveryCounts counts deliveries created at or after since, by
	// status, test notifications included (docs/specs/T4.md, item 5).
	DeliveryCounts(ctx context.Context, workspaceID, since int64) (map[string]int, error)
	// TestsSince counts the test notifications (deliveries that belong
	// to no message) created at or after since that went out: queued,
	// sent, received or failed. Recent deliveries lists messages only, so
	// the Deliveries card says how many of its notifications were tests.
	TestsSince(ctx context.Context, workspaceID, since int64) (int, error)
	// FailedDevices lists the devices with deliveries created at or after
	// since that failed, tests included, one line per device and reason
	// (SEC3 E3), the most failures first.
	FailedDevices(ctx context.Context, workspaceID, since int64) ([]FailedDevice, error)
	// MessagesSince counts the messages published at or after since: the
	// ones readers see, not those waiting for their time.
	MessagesSince(ctx context.Context, workspaceID, since int64) (int, error)
}

// FailedDevice is a device that notifications failed to reach, with its
// owner, the reason they failed and how many failed for it.
type FailedDevice struct {
	DeviceID int64
	Label    string
	Username string
	Reason   string
	// Answer is what the push service said, when it said something (T6).
	Answer string
	Failed int
}
