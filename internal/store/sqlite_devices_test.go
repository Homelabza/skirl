// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func (f inboxFixture) device(t *testing.T, u User, endpoint string) *Device {
	t.Helper()
	d := &Device{WorkspaceID: f.ws, UserID: u.ID, Label: "Chrome on Mac", Platform: "macOS", Origin: "https://notify.example.com",
		Endpoint: endpoint, P256dh: "p-" + endpoint, Auth: "a-" + endpoint, CreatedAt: 10, LastSeenAt: 10}
	if _, err := f.s.RegisterDevice(context.Background(), d, 20); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRegisterDevice(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	bob := newUser(t, f.s, f.ws, "bob", RoleMember)
	d := f.device(t, f.u, "https://fcm.googleapis.com/fcm/send/one")
	if d.ID == 0 || d.State != DeviceWaiting {
		t.Fatalf("new device %+v", d)
	}

	// The same endpoint again: the same row, new keys; a failing device
	// starts waiting again.
	_ = f.s.SetDeviceState(ctx, d.ID, DeviceFailing, "gone")
	again := &Device{WorkspaceID: f.ws, UserID: f.u.ID, Label: "Renamed", Origin: d.Origin, Endpoint: d.Endpoint,
		P256dh: "p2", Auth: "a2", CreatedAt: 20, LastSeenAt: 20}
	if moved, err := f.s.RegisterDevice(ctx, again, 20); err != nil || moved || again.ID != d.ID {
		t.Fatalf("re-register: moved %v err %v id %d (was %d)", moved, err, again.ID, d.ID)
	}
	got, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID)
	if got.P256dh != "p2" || got.Label != "Renamed" || got.State != DeviceWaiting || got.CreatedAt != 10 || got.LastSeenAt != 20 {
		t.Fatalf("after re-register %+v", got)
	}

	// The same browser, another sign-in: the endpoint moves, deliveries go.
	// It is the same subscription, so it comes with the same keys (SEC3 A2:
	// with other keys it is someone who learned the endpoint, and refused,
	// TestDeviceHistoryNeedsTheSameSubscription).
	m := f.add(t, f.t1, "m1", "", "x", 0)
	del := &Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "h1", CreatedAt: 30}
	if err := f.s.CreateDeliveries(ctx, []*Delivery{del}); err != nil {
		t.Fatal(err)
	}
	theirs := &Device{WorkspaceID: f.ws, UserID: bob.ID, Origin: d.Origin, Endpoint: d.Endpoint, P256dh: "p2", Auth: "a2", CreatedAt: 40, LastSeenAt: 40}
	if moved, err := f.s.RegisterDevice(ctx, theirs, 20); err != nil || !moved {
		t.Fatalf("move: moved %v err %v", moved, err)
	}
	if list, _ := f.s.ListDevices(ctx, f.ws, f.u.ID); len(list) != 0 {
		t.Fatalf("ann still has %+v", list)
	}
	if _, err := f.s.DeliveryByID(ctx, del.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old row's delivery: %v", err)
	}
	if list, _ := f.s.ListDevices(ctx, f.ws, bob.ID); len(list) != 1 || list[0].ID != theirs.ID {
		t.Fatalf("bob's devices %+v", list)
	}

	// Rename, delete, and other users' devices are not reachable.
	if _, err := f.s.RenameDevice(ctx, f.ws, f.u.ID, theirs.ID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename someone else's: %v", err)
	}
	if r, err := f.s.RenameDevice(ctx, f.ws, bob.ID, theirs.ID, "Phone"); err != nil || r.Label != "Phone" {
		t.Fatalf("rename: %+v %v", r, err)
	}
	if err := f.s.DeleteDevice(ctx, f.ws, f.u.ID, theirs.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete someone else's: %v", err)
	}
	if err := f.s.DeleteDevice(ctx, f.ws, bob.ID, theirs.ID); err != nil {
		t.Fatal(err)
	}
}

func TestDeviceCap(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		d := &Device{WorkspaceID: f.ws, UserID: f.u.ID, Origin: "o", Endpoint: fmt.Sprintf("e%d", i), P256dh: "p", Auth: "a"}
		if _, err := f.s.RegisterDevice(ctx, d, 3); err != nil {
			t.Fatal(err)
		}
	}
	d := &Device{WorkspaceID: f.ws, UserID: f.u.ID, Origin: "o", Endpoint: "e3", P256dh: "p", Auth: "a"}
	if _, err := f.s.RegisterDevice(ctx, d, 3); !errors.Is(err, ErrLimit) {
		t.Fatalf("fourth device: %v", err)
	}
	// Re-registering one of the three is fine at the cap.
	d = &Device{WorkspaceID: f.ws, UserID: f.u.ID, Origin: "o", Endpoint: "e1", P256dh: "p", Auth: "a"}
	if _, err := f.s.RegisterDevice(ctx, d, 3); err != nil {
		t.Fatalf("re-register at the cap: %v", err)
	}
}

func TestDeliveryLifecycle(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	d := f.device(t, f.u, "e1")
	m := f.add(t, f.t1, "m1", "", "x", 5)
	q := &Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "r1", CreatedAt: 100}
	sk := &Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: DeliverySkipped, Reason: "muted", CreatedAt: 100}
	test := &Delivery{DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "r-test", CreatedAt: 100}
	if err := f.s.CreateDeliveries(ctx, []*Delivery{q, sk, test}); err != nil {
		t.Fatal(err)
	}

	// Sent, then the receipt: received, device receiving.
	q.Attempts = 1
	if err := f.s.DeliverySent(ctx, q, 110); err != nil || q.Status != DeliverySent {
		t.Fatalf("sent: %v %s", err, q.Status)
	}
	dev, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID)
	if dev.State != DeviceWaiting || dev.LastSentAt != 110 {
		t.Fatalf("device after send %+v", dev)
	}
	if uid, err := f.s.ReceiveDelivery(ctx, "r1", 120, ""); uid != f.u.ID || err != nil {
		t.Fatalf("receive: user %d, %v", uid, err)
	}
	if uid, _ := f.s.ReceiveDelivery(ctx, "nope", 120, ""); uid != 0 {
		t.Fatal("unknown receipt found")
	}
	dev, _ = f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID)
	if dev.State != DeviceReceiving || dev.LastReceivedAt != 120 {
		t.Fatalf("device after receipt %+v", dev)
	}

	// The receipt beats the push service's answer: still received, and the
	// device stays receiving.
	if uid, _ := f.s.ReceiveDelivery(ctx, "r-test", 130, ""); uid == 0 {
		t.Fatal("test receipt")
	}
	test.Attempts = 1
	if err := f.s.DeliverySent(ctx, test, 131); err != nil || test.Status != DeliveryReceived {
		t.Fatalf("late answer: %v %s", err, test.Status)
	}
	if dev, _ = f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); dev.State != DeviceReceiving {
		t.Fatalf("late answer flipped the device to %s", dev.State)
	}

	views, err := f.s.DeliveriesForMessage(ctx, f.u.ID, m.Seq)
	if err != nil || len(views) != 2 || views[0].DeviceLabel != "Chrome on Mac" {
		t.Fatalf("views %+v %v", views, err)
	}
	other := newUser(t, f.s, f.ws, "eve", RoleMember)
	if views, _ := f.s.DeliveriesForMessage(ctx, other.ID, m.Seq); len(views) != 0 {
		t.Fatalf("someone else's deliveries: %+v", views)
	}

	// Removed with their message; test deliveries by age.
	if _, err := f.s.DeleteExpired(ctx, later+1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.DeliveryByID(ctx, q.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delivery outlived its message: %v", err)
	}
	if n, _ := f.s.DeleteTestDeliveries(ctx, 101); n != 1 {
		t.Fatalf("test deliveries removed: %d", n)
	}
}

func TestPendingAndRestart(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	d := f.device(t, f.u, "e1")
	m := f.add(t, f.t1, "m1", "Title", "x", 4)
	old := &Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "a", CreatedAt: 100}
	fresh := &Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "b", CreatedAt: 1000, Attempts: 1}
	test := &Delivery{DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "c", CreatedAt: 1000}
	_ = f.s.CreateDeliveries(ctx, []*Delivery{old, fresh, test})
	if n, err := f.s.FailQueuedBefore(ctx, 500, "server restarted"); n != 1 || err != nil {
		t.Fatalf("failed %d %v", n, err)
	}
	got, _ := f.s.DeliveryByID(ctx, old.ID)
	if got.Status != DeliveryFailed || got.Reason != "server restarted" {
		t.Fatalf("old %+v", got)
	}
	ps, err := f.s.PendingDeliveries(ctx, 500)
	if err != nil || len(ps) != 2 {
		t.Fatalf("pending %+v %v", ps, err)
	}
	if ps[0].ID != fresh.ID || ps[0].Message == nil || ps[0].Message.Title != "Title" || ps[0].Device.Endpoint != "e1" || ps[0].Attempts != 1 {
		t.Fatalf("pending message delivery %+v", ps[0])
	}
	if ps[1].ID != test.ID || ps[1].Message != nil {
		t.Fatalf("pending test delivery %+v", ps[1])
	}
}

func TestPushTargetsAndSettings(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	bob := newUser(t, f.s, f.ws, "bob", RoleMember)
	_ = f.s.SetGrant(ctx, f.t1.ID, f.u.ID, Grant{CanRead: true})
	_ = f.s.SetGrant(ctx, f.t1.ID, bob.ID, Grant{CanRead: true, CanPublish: true})
	f.device(t, f.u, "a1")
	f.device(t, f.u, "a2")
	if err := f.s.SetSubscriptionPush(ctx, bob.ID, f.t1.ID, MutedForever, 4); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetSubscriptionPush(ctx, bob.ID, f.t2.ID, 0, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("not subscribed: %v", err)
	}
	ts, err := f.s.PushTargets(ctx, f.ws, f.t1.ID)
	if err != nil || len(ts) != 2 {
		t.Fatalf("targets %+v %v", ts, err)
	}
	ann, b := ts[0], ts[1]
	if ann.User.ID != f.u.ID || len(ann.Devices) != 2 || !ann.Grant.CanRead || ann.MinPriority != 1 || ann.MutedUntil != 0 {
		t.Fatalf("ann %+v", ann)
	}
	if b.User.ID != bob.ID || len(b.Devices) != 0 || b.MutedUntil != MutedForever || b.MinPriority != 4 || !b.Grant.CanPublish {
		t.Fatalf("bob %+v", b)
	}
	st, _ := f.s.TopicStats(ctx, bob.ID, []int64{f.t1.ID, f.t2.ID}, 1)
	if st[f.t1.ID].MutedUntil != MutedForever || st[f.t1.ID].MinPriority != 4 || st[f.t2.ID].MinPriority != 1 {
		t.Fatalf("stats %+v", st)
	}
	if err := f.s.SetSubscriptionPush(ctx, bob.ID, f.t1.ID, 0, 9); err == nil {
		t.Fatal("min priority 9 stored")
	}
}
