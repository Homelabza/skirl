// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// Repeats on Diagnostics (RC7): the deliveries check and Recent deliveries
// explain a group instead of counting its repeats as skips, and no device
// turns waiting or failing because repeats were not confirmed one by one.
// Each fails on rc.6, which called a grouped repeat a skip ("muted, quiet
// hours, below a topic's minimum…") and listed each repeat on its own.

// grouped stores n repeats, an hour ago, which the store groups as it
// stores them: the first alerts the device and is confirmed, the ones
// between are grouped (not pushed), the last is a quiet update the device
// confirmed.
func (f *deliveryFixture) grouped(t *testing.T, d *store.Device, n int) []*store.Message {
	t.Helper()
	ctx := context.Background()
	var out []*store.Message
	for i := range n {
		f.n++
		m := &store.Message{ID: fmt.Sprintf("rep%09d", f.n), WorkspaceID: f.ws, TopicID: f.topic.ID, Time: f.now.Unix() - 3600 + int64(i),
			Expires: f.now.Unix() + 3600, Title: "Integrity checksum changed.", Body: fmt.Sprintf("file %d", i)}
		if err := f.st.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		if m.Group == nil || m.Group.Count != i+1 || (i > 0 && m.Group.Seq != out[0].Seq) {
			t.Fatalf("repeat %d: the store grouped it as %+v", i+1, m.Group)
		}
		row := &store.Delivery{MessageSeq: m.Seq, DeviceID: d.ID, CreatedAt: m.Time}
		switch i {
		case 0:
			row.Status, row.ReceiptHash = store.DeliverySent, fmt.Sprintf("alert%d", f.n)
		case n - 1:
			row.Status, row.ReceiptHash, row.Grouped = store.DeliverySent, fmt.Sprintf("update%d", f.n), true
		default:
			row.Status, row.Reason, row.Grouped = store.DeliverySkipped, "grouped", true
		}
		if err := f.st.CreateDeliveries(ctx, []*store.Delivery{row}); err != nil {
			t.Fatal(err)
		}
		if row.ReceiptHash != "" {
			if _, err := f.st.ReceiveDelivery(ctx, row.ReceiptHash, m.Time, ""); err != nil {
				t.Fatal(err)
			}
		}
		out = append(out, m)
	}
	return out
}

func TestDeliveriesExplainARepeatedMessage(t *testing.T) {
	f := newDeliveryFixture(t)
	ann := f.user(t, "ann")
	phone := f.device(t, ann, "Pixel 8")
	ms := f.grouped(t, phone, 375)
	c := f.check(t)
	if c.Status != Pass || c.Counts[store.DeliverySkipped] != 0 || c.Counts["grouped"] != 373 || c.Counts["updates"] != 1 {
		t.Fatalf("%s: %q, counts %v", c.Status, c.Found, c.Counts)
	}
	for _, want := range []string{
		"In the last 24 hours 2 notifications were sent, and all were received.",
		"One of them was a quiet update: the count of a repeated message, on the notification already on the device.",
		"373 repeats were grouped with the notification already on their device instead of alerting again: as it should be.",
	} {
		if !strings.Contains(c.Found, want) {
			t.Errorf("found %q, want %q in it", c.Found, want)
		}
	}
	if strings.Contains(c.Found, "muted") || strings.Contains(c.Found, "skipped") {
		t.Errorf("repeats explained as skips: %q", c.Found)
	}

	// Recent deliveries: the group once, by its newest message, by device.
	recent, err := f.st.RecentDeliveries(context.Background(), f.ws, 20)
	if err != nil || len(recent) != 1 {
		t.Fatalf("%d items, %v", len(recent), err)
	}
	r := recent[0]
	if r.ID != ms[374].ID || r.Group == nil || r.Group.Count != 375 || r.Grouped != 373 || r.Updates != 1 ||
		r.Counts[store.DeliveryReceived] != 1 || len(r.Counts) != 1 || len(r.NotReceived) != 0 {
		t.Fatalf("the group's item: %+v (group %+v)", r, r.Group)
	}

	// The device is receiving, waits for nothing and asks for nothing.
	devs, err := f.st.AllDevices(context.Background(), f.ws)
	if err != nil || len(devs) != 1 || devs[0].State != store.DeviceReceiving || devs[0].Waiting != 0 || devs[0].Attention(f.now.Unix()) != "" {
		t.Fatalf("the device: %+v, %v", devs, err)
	}
	all := byID(must(f.runner().Run(context.Background(), Asked)))
	if d := all["devices"]; d.Status != Pass || !strings.HasPrefix(d.Found, "1 device receiving, 0 waiting, 0 failing.") {
		t.Fatalf("devices check: %s %q", d.Status, d.Found)
	}
}

// A group of one beside a group: the group of one reads as any message
// (DESIGN 6), each is its own item, and a device whose repeats were all
// grouped reads as reached once, its deliveries counted as the check
// counts them.
func TestRecentDeliveriesBesideAGroup(t *testing.T) {
	f := newDeliveryFixture(t)
	ann := f.user(t, "ann")
	phone := f.device(t, ann, "iPhone")
	f.grouped(t, phone, 3)
	single := f.message(t, 10)
	if single.Group == nil || single.Group.Count != 1 {
		t.Fatalf("the single message: the store grouped it as %+v, want a group of one", single.Group)
	}
	f.deliver(t, single, phone, store.DeliverySent, 10)
	recent, err := f.st.RecentDeliveries(context.Background(), f.ws, 20)
	if err != nil || len(recent) != 2 {
		t.Fatalf("%d items, %v", len(recent), err)
	}
	if recent[0].ID != single.ID || recent[0].Group != nil || recent[0].Counts[store.DeliverySent] != 1 {
		t.Fatalf("the single message: %+v", recent[0])
	}
	if g := recent[1]; g.Group == nil || g.Group.Count != 3 || g.Grouped != 1 || g.Updates != 1 || g.Counts[store.DeliveryReceived] != 1 ||
		g.Deliveries[store.DeliveryReceived] != 2 || len(g.Deliveries) != 1 {
		t.Fatalf("the group: %+v", g)
	}
}
