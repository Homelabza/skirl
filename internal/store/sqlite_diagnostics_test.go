// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
	"testing"
)

func TestSeeClient(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	c := ClientSeen{WorkspaceID: f.ws, UserID: f.u.ID, Platform: "Safari on iOS", Push: PushNotInstalled, SeenAt: 1000}
	see := func(c ClientSeen) bool {
		t.Helper()
		w, err := f.s.SeeClient(ctx, c, 86400)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	if !see(c) {
		t.Fatal("first report not written")
	}
	c.SeenAt = 2000
	if see(c) {
		t.Fatal("unchanged report written again within a day")
	}
	c.Push = PushBlocked
	if !see(c) {
		t.Fatal("changed report not written")
	}
	c.SeenAt = 2000 + 86400
	if !see(c) {
		t.Fatal("unchanged report not written after a day")
	}
	// Installed is another row.
	see(ClientSeen{WorkspaceID: f.ws, UserID: f.u.ID, Platform: "Safari on iOS", Installed: true, Push: PushOn, SeenAt: 5})
	rows, err := f.s.ClientsSeen(ctx, f.ws)
	if err != nil || len(rows) != 2 || rows[0].Push != PushBlocked || rows[0].SeenAt != 88400 || !rows[1].Installed {
		t.Fatalf("rows %+v %v", rows, err)
	}
	if _, err := f.s.SeeClient(ctx, ClientSeen{WorkspaceID: f.ws, UserID: f.u.ID, Platform: "x", Push: "maybe", SeenAt: 1}, 0); err == nil {
		t.Fatal("unknown push state stored")
	}
}

func TestAdminDeviceListsAndDeliveries(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	bob := newUser(t, f.s, f.ws, "bob", RoleMember)
	annPhone := f.device(t, f.u, "https://web.push.apple.com/ann")
	bobLaptop := f.device(t, bob, "https://fcm.googleapis.com/fcm/send/bob")

	all, err := f.s.AllDevices(ctx, f.ws)
	if err != nil || len(all) != 2 || all[0].Username != "ann" || all[1].Username != "bob" {
		t.Fatalf("all %+v %v", all, err)
	}
	if got, err := f.s.DeviceInWorkspace(ctx, f.ws, bobLaptop.ID); err != nil || got.UserID != bob.ID {
		t.Fatalf("device %+v %v", got, err)
	}
	if _, err := f.s.DeviceInWorkspace(ctx, f.ws, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}

	m1 := f.add(t, f.t1, "m1", "", "one", 0)
	m2 := f.add(t, f.t1, "m2", "", "two", 0)
	_ = f.add(t, f.t1, "m3", "", "no deliveries", 0)
	ds := []*Delivery{
		{MessageSeq: m1.Seq, DeviceID: annPhone.ID, Status: DeliveryQueued, ReceiptHash: "h1", CreatedAt: 100},
		{MessageSeq: m1.Seq, DeviceID: bobLaptop.ID, Status: DeliverySkipped, Reason: "muted", CreatedAt: 100},
		{MessageSeq: m2.Seq, DeviceID: annPhone.ID, Status: DeliveryQueued, ReceiptHash: "h2", CreatedAt: 200},
		{MessageSeq: m2.Seq, DeviceID: bobLaptop.ID, Status: DeliveryQueued, ReceiptHash: "h3", CreatedAt: 200},
		{DeviceID: annPhone.ID, Status: DeliveryQueued, ReceiptHash: "test", CreatedAt: 200}, // a test notification
	}
	if err := f.s.CreateDeliveries(ctx, ds); err != nil {
		t.Fatal(err)
	}
	_ = f.s.DeliverySent(ctx, ds[0], 101)
	_, _ = f.s.ReceiveDelivery(ctx, "h1", 102, "")
	_ = f.s.DeliverySent(ctx, ds[2], 201)
	_ = f.s.DeliveryFailed(ctx, ds[3].ID, 4, "push service refused: 410")

	all, _ = f.s.AllDevices(ctx, f.ws)
	if all[0].Waiting != 1 || all[1].Waiting != 0 {
		t.Fatalf("waiting counts %d %d", all[0].Waiting, all[1].Waiting)
	}

	recent, err := f.s.RecentDeliveries(ctx, f.ws, 20)
	if err != nil || len(recent) != 2 || recent[0].ID != "m2" || recent[1].ID != "m1" {
		t.Fatalf("recent %+v %v", recent, err)
	}
	if c := recent[0].Counts; c[DeliverySent] != 1 || c[DeliveryFailed] != 1 || len(recent[0].NotReceived) != 2 {
		t.Fatalf("m2 %+v", recent[0])
	}
	if nr := recent[1].NotReceived; recent[1].Counts[DeliveryReceived] != 1 || len(nr) != 1 || nr[0].Username != "bob" || nr[0].Reason != "muted" {
		t.Fatalf("m1 %+v", recent[1])
	}
	if one, _ := f.s.RecentDeliveries(ctx, f.ws, 1); len(one) != 1 {
		t.Fatalf("limit: %d", len(one))
	}

	// The test notification counts too (docs/specs/T4.md, item 5).
	counts, err := f.s.DeliveryCounts(ctx, f.ws, 150)
	if err != nil || counts[DeliverySent] != 1 || counts[DeliveryFailed] != 1 || counts[DeliveryQueued] != 1 || len(counts) != 3 {
		t.Fatalf("counts since 150: %v %v", counts, err)
	}
	_ = f.s.DeliveryFailed(ctx, ds[4].ID, 4, "network error")
	failed, err := f.s.FailedDevices(ctx, f.ws, 150)
	if err != nil || len(failed) != 2 || failed[0].Failed != 1 || failed[0].Username != "ann" || failed[0].DeviceID != annPhone.ID ||
		failed[1].Username != "bob" || failed[1].Label != bobLaptop.Label {
		t.Fatalf("failed devices %+v %v", failed, err)
	}
	if none, _ := f.s.FailedDevices(ctx, f.ws, 300); len(none) != 0 {
		t.Fatalf("failed since 300: %+v", none)
	}
	if n, err := f.s.MessagesSince(ctx, f.ws, 0); err != nil || n != 3 {
		t.Fatalf("messages: %d %v", n, err)
	}
}
