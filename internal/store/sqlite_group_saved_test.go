// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"testing"
)

// upsertDeliveryGroup writes a delivery's delivery_groups row as the push
// side does (its CreateDeliveries may already have written it from
// Delivery.Grouped: then this keeps it).
const upsertDeliveryGroup = `INSERT INTO delivery_groups (delivery_id, grouped) VALUES ($1, $2)
	ON CONFLICT (delivery_id) DO UPDATE SET grouped = excluded.grouped`

// What grouping saved (RC7, grouping_24h): repeats are the messages that
// joined a group in the window; saved, their deliveries made in the
// window that did not alert (delivery_groups.grouped = 1, written by the
// push side: directly here). Of the workspace, a topic, or one person's
// devices.
func TestGroupingSavedCountsTheLastDay(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	bob := newUser(t, f.s, f.ws, "bob", RoleMember)
	annPhone := f.device(t, f.u, "https://fcm.googleapis.com/fcm/send/ann")
	bobPhone := f.device(t, bob, "https://fcm.googleapis.com/fcm/send/bob")
	day := int64(24 * 3600)
	since := groupT0 + day
	// Yesterday's group: a first and a repeat, outside the window.
	old := f.rep(t, f.t1, "old1", groupT0, "Disk full", "a", 3, "a")
	oldRepeat := f.rep(t, f.t1, "old2", groupT0+60, "Disk full", "b", 3, "a")
	// Today: a group of three in t1, of two in t2, and a message alone.
	first := f.rep(t, f.t1, "new1", since+10, "Disk full", "c", 3, "a")
	r1 := f.rep(t, f.t1, "new2", since+20, "Disk full", "d", 3, "a")
	r2 := f.rep(t, f.t1, "new3", since+30, "Disk full", "e", 3, "a")
	f.rep(t, f.t1, "alone", since+40, "Door open", "front", 3, "a")
	f.rep(t, f.t2, "t2a", since+50, "CPU high", "92%", 3, "a")
	t2r := f.rep(t, f.t2, "t2b", since+60, "CPU high", "93%", 3, "a")

	grouped := func(m *Message, dev *Device, created int64, g int) {
		t.Helper()
		d := &Delivery{MessageSeq: m.Seq, DeviceID: dev.ID, Status: DeliverySkipped, Reason: "grouped", CreatedAt: created, Grouped: g == 1}
		if err := f.s.CreateDeliveries(ctx, []*Delivery{d}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.writer.Exec(upsertDeliveryGroup, d.ID, g); err != nil {
			t.Fatal(err)
		}
	}
	grouped(old, annPhone, groupT0, 0)
	grouped(oldRepeat, annPhone, groupT0+60, 1) // yesterday
	grouped(first, annPhone, since+10, 0)       // the alert itself
	grouped(first, bobPhone, since+10, 0)
	grouped(r1, annPhone, since+20, 1)
	grouped(r1, bobPhone, since+20, 1)
	grouped(r2, annPhone, since+30, 1)
	grouped(r2, bobPhone, since+30, 0) // bob's first was skipped: r2 alerted him
	grouped(t2r, bobPhone, since+60, 1)

	for name, c := range map[string]struct {
		q    GroupingQuery
		want GroupingSaved
	}{
		"workspace":           {GroupingQuery{WorkspaceID: f.ws, Since: since}, GroupingSaved{Repeats: 3, Saved: 4}},
		"topic":               {GroupingQuery{WorkspaceID: f.ws, TopicID: f.t1.ID, Since: since}, GroupingSaved{Repeats: 2, Saved: 3}},
		"topic, ann's phones": {GroupingQuery{WorkspaceID: f.ws, TopicID: f.t1.ID, UserID: f.u.ID, Since: since}, GroupingSaved{Repeats: 2, Saved: 2}},
		"topic, bob's phones": {GroupingQuery{WorkspaceID: f.ws, TopicID: f.t1.ID, UserID: bob.ID, Since: since}, GroupingSaved{Repeats: 2, Saved: 1}},
		"two days":            {GroupingQuery{WorkspaceID: f.ws, Since: groupT0}, GroupingSaved{Repeats: 4, Saved: 5}},
		"another workspace":   {GroupingQuery{WorkspaceID: f.ws + 1, Since: groupT0}, GroupingSaved{}},
	} {
		got, err := f.s.GroupingSaved(ctx, c.q)
		if err != nil || got != c.want {
			t.Errorf("%s: %+v %v, want %+v", name, got, err, c.want)
		}
	}
	// A repeat deleted takes its count and its deliveries with it.
	if _, err := f.s.DeleteSequence(ctx, f.t1.ID, r1.ID, since); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.GroupingSaved(ctx, GroupingQuery{WorkspaceID: f.ws, TopicID: f.t1.ID, Since: since}); got != (GroupingSaved{Repeats: 1, Saved: 1}) {
		t.Errorf("after a repeat went: %+v", got)
	}
}
