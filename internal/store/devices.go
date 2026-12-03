// SPDX-License-Identifier: AGPL-3.0-only

package store

import "context"

// Device kinds. Native apps arrive in release 2 (docs/SPEC.md, section 9.4).
const (
	DeviceWebPush = "webpush"
	DeviceNative  = "native"
)

// Device states (docs/SPEC.md, section 9.5). not_installed is worked out
// in the browser and never stored.
const (
	DeviceReceiving = "receiving"
	DeviceWaiting   = "waiting"
	DeviceFailing   = "failing"
)

// Delivery statuses.
const (
	DeliveryQueued   = "queued"
	DeliverySent     = "sent"
	DeliveryReceived = "received"
	DeliverySkipped  = "skipped"
	DeliveryFailed   = "failed"
)

// MutedForever is muted_until for "until I turn it back on": the last
// second of year 9999, which still fits a JavaScript number exactly.
const MutedForever int64 = 253402300799

// Device is a browser that receives pushes for one user. Times are Unix
// seconds, 0 for never.
type Device struct {
	ID             int64
	WorkspaceID    int64
	UserID         int64
	Kind           string
	Label          string
	UserAgent      string
	Platform       string
	Installed      bool
	Origin         string
	Endpoint       string
	P256dh         string
	Auth           string
	State          string
	StateReason    string
	CreatedAt      int64
	LastSeenAt     int64
	LastSentAt     int64
	LastReceivedAt int64
	// WorkerBuild is the build its service worker last reported ("" if it
	// never has), at WorkerSeenAt; LastError is the last step of its push
	// handler that failed (docs/specs/T5.md, section 2).
	WorkerBuild  string
	WorkerSeenAt int64
	LastError    WorkerError
	// SessionHash is the session the device was registered from, "" for
	// one registered before 1.0.0-test.12; SessionEndsAt is when that
	// session ends for good (0 without one). The device goes when its
	// session does (migration 0020).
	SessionHash   string
	SessionEndsAt int64
	// What the server knows of this browser for its person beyond this row
	// (SEC3 A2, migration 0028), which outlives it: its history's id, the
	// build its last confirmed notification named, the last failure worth
	// a fresh test and its reason, and whether the person chose its name.
	HistoryID      int64
	ConfirmedBuild string
	FailedAt       int64
	FailedReason   string
	Renamed        bool
	// VAPIDKey is the push public key its subscription was made with
	// (SEC3 DEV3, migration 0029): the server's current one, or the one
	// before it until the device has moved to the new one.
	VAPIDKey string
	// Inputs of RegisterDevice only: the build of its service worker as
	// the page reported it ("" when it did not), and the endpoint this
	// browser had before ("" for none), so that a subscription made again
	// (a new push key, or one the push service replaced) stays the same
	// device.
	ReportedBuild    string
	PreviousEndpoint string
}

// Why a device asks for a fresh confirmation (SEC3 A2): nothing confirmed
// for 30 days, Skirl's code on it changed since it last confirmed a
// notification, or a notification to it failed since.
const (
	AttentionStale  = "stale"
	AttentionBuild  = "build"
	AttentionFailed = "failed"
)

// StaleAfter is how long a confirmation counts: a device that confirmed
// nothing for longer asks for a test.
const StaleAfter int64 = 30 * 24 * 3600

// Attention is why the device asks for a fresh confirmation, "" when it
// does not. Only a device that confirmed a notification once can: one that
// never has is waiting, and one whose registration is gone is failing. The
// first that applies wins: a failure, then a new build, then age. A new
// sign-in is never a reason: the device keeps what it confirmed.
func (d Device) Attention(now int64) string {
	if d.State == DeviceFailing || d.LastReceivedAt == 0 {
		return ""
	}
	switch {
	case d.FailedAt > 0 && d.FailedAt >= d.LastReceivedAt:
		// In the same second as a confirmation counts as after it: the
		// safe side is a test asked for once too often.
		return AttentionFailed
	case d.WorkerBuild != "" && d.WorkerBuild != d.ConfirmedBuild:
		// Every confirmation records the build the worker runs then, and
		// every report of another build since replaces WorkerBuild.
		return AttentionBuild
	case now-d.LastReceivedAt > StaleAfter:
		return AttentionStale
	}
	return ""
}

// Kinds of line in a device's history (device_events).
const (
	EventConfirmed       = "confirmed"
	EventFailed          = "failed"
	EventBuild           = "build"
	EventReturned        = "returned"
	EventNewSubscription = "new_subscription"
)

// EventsKept is how many lines of each kind a device's history keeps.
const EventsKept = 5

// DeviceEvent is a line of a device's history: when, what, and a detail
// (the build that confirmed, the reason it failed, the build it changed
// to).
type DeviceEvent struct {
	At     int64
	Kind   string
	Detail string
}

// SessionEnded reports a device whose session has ended at now but whose
// row has not been removed yet (the pruner removes ended sessions every
// few minutes): nothing is sent to it.
func (d Device) SessionEnded(now int64) bool {
	return d.SessionHash != "" && d.SessionEndsAt <= now
}

// NeedsUpdate reports whether the device should open Skirl once to update
// its service worker: the server's build is known, the device has been
// sent at least one push, and its worker has not reported that build. A
// worker that never reported counts as another build: since 1.0.0-test.10
// every receipt and report names its build, so a device that was sent
// something and named none runs an older worker, or its receipts never
// come back. Either way, opening Skirl on it is the first thing to do.
func (d Device) NeedsUpdate(serverBuild string) bool {
	return serverBuild != "" && d.LastSentAt > 0 && d.WorkerBuild != serverBuild
}

// WorkerError is a step of a device's push handler that failed, as its
// service worker reported it: the step, the error's name and its message
// (never anything the notification said). At, the server's time of the
// report, is 0 when there is none.
type WorkerError struct {
	Step    string
	Error   string
	Message string
	At      int64
}

// Delivery is one message's fate on one device. MessageSeq is 0 for a test
// notification.
type Delivery struct {
	ID          int64
	MessageSeq  int64
	DeviceID    int64
	Status      string
	Reason      string
	Attempts    int
	ReceiptHash string // empty for skipped rows
	CreatedAt   int64
	SentAt      int64
	ReceivedAt  int64
	// Handler is the newest step of the device's push handler that failed
	// for this delivery.
	Handler WorkerError
	// Answer is what the push service said when it refused it, cleaned
	// and cut short (push.AnswerText); empty when it said nothing (T6).
	Answer string
	// Grouped: a repeat on a device already alerted for its group (RC7;
	// delivery_groups): skipped with push.ReasonGrouped, or pushed
	// quietly as an update of the notification there.
	Grouped bool
	// ClosedAt is when the device said the person closed this delivery's
	// notification; 0 if not.
	ClosedAt int64
}

// DeliveryView is a delivery with what a list of them shows about its
// device, and the device's owner.
type DeliveryView struct {
	Delivery
	DeviceLabel    string
	DevicePlatform string
	UserID         int64
}

// PendingDelivery is a queued delivery with everything needed to send it
// again after a restart.
type PendingDelivery struct {
	Delivery
	Device  Device
	Message *Message // nil for a test notification
}

// PushTarget is a user subscribed to a topic, with what deciding a push for
// them needs: the account, their grant, the subscription's push settings
// and their devices.
type PushTarget struct {
	User        User
	Grant       Grant
	MutedUntil  int64
	MinPriority int
	// Quiet is the user's quiet hours (M6b).
	Quiet   QuietHours
	Devices []Device
}

// DeviceStore keeps the browsers that receive pushes.
type DeviceStore interface {
	// RegisterDevice stores d for d.UserID, keyed by endpoint. The same
	// endpoint again updates that row (keys, label unless the person
	// renamed it, platform, origin, push key, seen time; a failing device
	// starts again). An endpoint registered by another user moves to this
	// one only with the same keys (the same subscription): the old row
	// goes, and its deliveries with it; other keys are ErrConflict. A
	// subscription this user registered before (the same endpoint and
	// keys, or d.PreviousEndpoint) is the same device again: a row of it
	// takes the new subscription, or a new row gets its history back (SEC3
	// A2). ErrLimit when the user already has max devices. d.ID, d.State
	// and what the history gave back are set. d.SessionHash, when set,
	// ties the device to that session (a registration again moves it to
	// the new one).
	RegisterDevice(ctx context.Context, d *Device, max int) (moved bool, err error)
	ListDevices(ctx context.Context, workspaceID, userID int64) ([]Device, error)
	// DeviceByID returns one of the user's devices; ErrNotFound otherwise.
	DeviceByID(ctx context.Context, workspaceID, userID, id int64) (Device, error)
	RenameDevice(ctx context.Context, workspaceID, userID, id int64, label string) (Device, error)
	DeleteDevice(ctx context.Context, workspaceID, userID, id int64) error
	// SetDeviceState changes the state and its reason.
	SetDeviceState(ctx context.Context, id int64, state, reason string) error
	// DeviceGone marks a device failing, with why, when it still has the
	// subscription at endpoint: a push service refused that subscription
	// for good. It reports whether it did.
	DeviceGone(ctx context.Context, id int64, endpoint, reason string) (bool, error)
	// DeviceFailed records on the device's history a failure worth a fresh
	// test: its time and reason, and a line of history.
	DeviceFailed(ctx context.Context, id, at int64, reason string) error
	// DeviceHistories returns the lines of each device's history, by
	// device id, newest first.
	DeviceHistories(ctx context.Context, deviceIDs []int64) (map[int64][]DeviceEvent, error)
	// MoveDevice gives a device a new subscription made with the push key
	// vapidKey, keeping the row, its session and its history (SEC3 DEV3).
	// ErrConflict when another device has that endpoint.
	MoveDevice(ctx context.Context, id int64, endpoint, p256dh, auth, vapidKey string, now int64) error
}

// The push key pairs (VAPID) in the settings: the current pair, the one
// before it while devices still use it, and when the pair was last
// replaced (SEC3 DEV3).
const (
	SettingPushPrivate         = "push.vapid_private"
	SettingPushPublic          = "push.vapid_public"
	SettingPushPreviousPrivate = "push.vapid_previous_private"
	SettingPushPreviousPublic  = "push.vapid_previous_public"
	SettingPushRotatedAt       = "push.vapid_rotated_at"
)

// PushKeyStore keeps the VAPID key pairs (SEC3 DEV3): the current one, and
// the one before it while devices still use it.
type PushKeyStore interface {
	// RotatePushKeys makes the pair (private, public) the current one and
	// the current one the previous. Devices still on the previous one turn
	// failing with reason: their key is gone. It returns how many did.
	RotatePushKeys(ctx context.Context, workspaceID int64, private, public, reason string, now int64) (int, error)
	// RetirePushKey removes the previous pair once no device uses it, and
	// reports whether it did (or there was none).
	RetirePushKey(ctx context.Context, workspaceID int64) (bool, error)
	// DevicesOnKey counts the devices whose subscription was made with the
	// public key.
	DevicesOnKey(ctx context.Context, workspaceID int64, public string) (int, error)
	// DeviceByReceipt returns the delivery with this receipt hash and its
	// device; ErrNotFound otherwise.
	DeviceByReceipt(ctx context.Context, receiptHash string) (Delivery, Device, error)
}

// DeliveryStore keeps the delivery log.
type DeliveryStore interface {
	// PushTargets lists the users subscribed to a topic, with their devices.
	PushTargets(ctx context.Context, workspaceID, topicID int64) ([]PushTarget, error)
	// CreateDeliveries stores the rows and sets their IDs. ErrNotFound when
	// their message was deleted meanwhile (nothing is stored); a row whose
	// device was removed meanwhile is not stored and keeps ID 0.
	CreateDeliveries(ctx context.Context, ds []*Delivery) error
	// DeliverySent records an accepted push: the delivery sent (unless its
	// receipt already came), the device's last send and, unless this
	// delivery was already received, the device waiting for a receipt.
	DeliverySent(ctx context.Context, d *Delivery, now int64) error
	// DeliveryFailed records a delivery that will not be sent, and its
	// number of attempts.
	DeliveryFailed(ctx context.Context, id int64, attempts int, reason string) error
	// DeliveryAnswer keeps what the push service said of a delivery it
	// refused (T6); a gone delivery is no error.
	DeliveryAnswer(ctx context.Context, id int64, answer string) error
	// DeliveryAttempted records a failed attempt that will be retried.
	DeliveryAttempted(ctx context.Context, id int64, attempts int) error
	// ReceiveDelivery marks the delivery with this receipt hash received
	// and its device receiving, and returns the device's owner: 0 for an
	// unknown hash, and for a delivery already received (a receipt sent
	// again changes nothing). A build ("" for none) becomes the device's
	// worker build, seen at now.
	ReceiveDelivery(ctx context.Context, receiptHash string, now int64, build string) (userID int64, err error)
	// HandlerFailed keeps a step of the push handler that failed on the
	// delivery with this receipt hash and on its device (the newest
	// replaces the last), whatever the delivery's status (a report can
	// come before its receipt), records the build as ReceiveDelivery does,
	// and returns the device's owner: 0 for an unknown hash. The
	// delivery's status does not change.
	HandlerFailed(ctx context.Context, receiptHash string, e WorkerError, build string) (userID int64, err error)
	// AwaitedReceipt says what Skirl still waits to hear on the delivery
	// with this receipt hash: its receipt (it is queued, sent or failed,
	// not received), and a first report of a failed step (none is kept on
	// it yet). Both false for an unknown hash. It only reads.
	AwaitedReceipt(ctx context.Context, receiptHash string) (receipt, report bool, err error)
	// SetReceiptHash replaces a queued delivery's receipt hash (after a
	// restart, which loses the token itself).
	SetReceiptHash(ctx context.Context, id int64, hash string) error
	// DeliveryByID returns one delivery.
	DeliveryByID(ctx context.Context, id int64) (Delivery, error)
	// DeliveryInWorkspace returns one delivery to any user's device, with
	// the device's label, platform and owner; ErrNotFound otherwise.
	DeliveryInWorkspace(ctx context.Context, workspaceID, id int64) (DeliveryView, error)
	// DeliveriesForMessage lists the deliveries of a message to the user's
	// own devices.
	DeliveriesForMessage(ctx context.Context, userID, messageSeq int64) ([]DeliveryView, error)
	// PendingDeliveries lists queued deliveries created at or after since.
	PendingDeliveries(ctx context.Context, since int64) ([]PendingDelivery, error)
	// FailQueuedBefore marks queued deliveries created before t failed with
	// reason, and reports how many.
	FailQueuedBefore(ctx context.Context, t int64, reason string) (int64, error)
	// DeleteTestDeliveries removes test deliveries (no message) created
	// before t.
	DeleteTestDeliveries(ctx context.Context, t int64) (int64, error)
	// SetSubscriptionPush sets a subscription's mute and minimum priority;
	// ErrNotFound if the user is not subscribed.
	SetSubscriptionPush(ctx context.Context, userID, topicID, mutedUntil int64, minPriority int) error

	// Repeats groups (RC7; sqlite_group_pushes.go). CreateDeliveries
	// writes a delivery_groups row, grouped as Delivery.Grouped says, for
	// every delivery of a message in a group.

	// GroupDeliveries lists the deliveries of a group's stored messages to
	// the devices (every device when deviceIDs is nil), oldest first.
	GroupDeliveries(ctx context.Context, groupSeq int64, deviceIDs []int64) ([]GroupDelivery, error)
	// DeliveriesPushed says which of the deliveries still exist and are
	// queued, sent or received.
	DeliveriesPushed(ctx context.Context, ids []int64) (map[int64]bool, error)
	// QueueGrouped turns a repeat's delivery skipped as grouped into a
	// queued one with this receipt hash; false when it is gone or no
	// longer skipped.
	QueueGrouped(ctx context.Context, id int64, receiptHash string) (bool, error)
	// CloseDelivery records that the device's notification of the
	// delivery with this receipt hash was closed, for a delivery of a
	// message in a group not closed before; the zero value otherwise.
	CloseDelivery(ctx context.Context, receiptHash string, now int64) (ClosedDelivery, error)
	// AwaitedClose says whether CloseDelivery would record anything for
	// this receipt hash. It only reads.
	AwaitedClose(ctx context.Context, receiptHash string) (bool, error)
	// MessageWithGroup returns a stored message with its group as it is at
	// now (nil for none); ErrNotFound when it is gone.
	MessageWithGroup(ctx context.Context, seq, now int64) (*Message, error)
	// OpenGroups lists the workspace's groups whose newest stored message
	// is younger than its topic's quiet time at now.
	OpenGroups(ctx context.Context, workspaceID, now int64) ([]OpenGroup, error)
	// GroupedSince counts, by status, the workspace's deliveries created at
	// or after since that were repeats on a device already alerted.
	GroupedSince(ctx context.Context, workspaceID, since int64) (map[string]int, error)
}
