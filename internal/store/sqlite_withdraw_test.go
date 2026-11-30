// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// What withdrawing a deleted or cleared message's notification reads
// (docs/specs/T4.md, item 2).
func TestSequenceDevicesAndRecentEvents(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	put := func(id, sid string, topic Topic, at int64, event string) *Message {
		t.Helper()
		m := &Message{ID: id, WorkspaceID: f.ws, TopicID: topic.ID, Time: at, Expires: later, Body: id, SequenceID: sid, Event: event}
		if err := f.s.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	dev := func(name string) Device {
		t.Helper()
		d := &Device{WorkspaceID: f.ws, UserID: f.u.ID, Label: name, Origin: "https://notify.example.com",
			Endpoint: "https://push.example/" + name, P256dh: "p", Auth: "a", CreatedAt: 1, LastSeenAt: 1}
		if _, err := f.s.RegisterDevice(ctx, d, 20); err != nil {
			t.Fatal(err)
		}
		return *d
	}
	sent, received, queued, skipped, failed, other := dev("sent"), dev("received"), dev("queued"), dev("skipped"), dev("failed"), dev("other")
	v1 := put("v1", "", f.t1, 100, EventMessage)
	v2 := put("v2", "v1", f.t1, 110, EventMessage) // an update of v1, by its id
	o1 := put("o1", "v1", f.t2, 110, EventMessage) // another topic's "v1"
	for _, r := range []struct {
		m      *Message
		d      Device
		status string
	}{{v1, sent, DeliverySent}, {v2, received, DeliveryReceived}, {v2, queued, DeliveryQueued}, {v1, skipped, DeliverySkipped},
		{v2, failed, DeliveryFailed}, {o1, other, DeliverySent}, {v2, sent, DeliverySent}} {
		if err := f.s.CreateDeliveries(ctx, []*Delivery{{MessageSeq: r.m.Seq, DeviceID: r.d.ID, Status: r.status, CreatedAt: 1}}); err != nil {
			t.Fatal(err)
		}
	}
	ds, err := f.s.SequenceDevices(ctx, f.t1.ID, "v1")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range ds {
		names = append(names, d.Label)
	}
	if got := strings.Join(names, ","); got != "sent,received" {
		t.Fatalf("devices sent a version: %s", got)
	}

	// The events: newest first, one per sequence, none for a sequence sent
	// again since, none older than since, only these topics, at most limit.
	put("c1", "v1", f.t1, 120, EventClear)
	put("d1", "v1", f.t1, 130, EventDelete) // v1 cleared, then deleted: deleted
	put("e1", "job", f.t1, 125, EventDelete)
	put("job2", "job", f.t1, 126, EventMessage) // job sent again after its delete
	put("e2", "new", f.t1, 125, EventClear)
	put("e3", "old", f.t1, 50, EventDelete)
	put("e4", "elsewhere", f.t2, 140, EventDelete)
	put("e5", "own", f.t1, 128, EventDelete)
	put("own2", "", f.t1, 129, EventMessage)
	put("e6", "own2", f.t1, 135, EventClear) // a clear of own2 by its id
	put("due1", "", f.t1, 150, EventMessage) // scheduled before, due after its clear
	put("e7", "due1", f.t1, 136, EventClear)
	show := func(es []SequenceEvent) string {
		var out []string
		for _, e := range es {
			out = append(out, fmt.Sprintf("%d:%s:%s@%d", e.TopicID, e.Sequence, strings.TrimPrefix(e.Event, "message_"), e.Time))
		}
		return strings.Join(out, " ")
	}
	es, err := f.s.RecentSequenceEvents(ctx, []int64{f.t1.ID}, 100, 8)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%[1]d:own2:clear@135 %[1]d:v1:delete@130 %[1]d:own:delete@128 %[1]d:new:clear@125", f.t1.ID)
	if got := show(es); got != want {
		t.Fatalf("events\n got %s\nwant %s", got, want)
	}
	if es, _ := f.s.RecentSequenceEvents(ctx, []int64{f.t1.ID, f.t2.ID}, 100, 2); show(es) != fmt.Sprintf("%d:elsewhere:delete@140 %d:own2:clear@135", f.t2.ID, f.t1.ID) {
		t.Fatalf("limit: %s", show(es))
	}
	if es, err := f.s.RecentSequenceEvents(ctx, nil, 0, 8); err != nil || es != nil {
		t.Fatalf("no topics: %v %v", es, err)
	}
}

// Each push asks for these, so the check for a newer message finds it by
// index, never by reading the topic.
func TestSequenceEventQueriesUseIndexes(t *testing.T) {
	s, _ := openTest(t)
	_, _ = s.writer.Exec(`ANALYZE`)
	for _, line := range plan(t, s, `SELECT 1 FROM messages m WHERE m.seq = $1 AND `+notSentAgain, 1) {
		if strings.Contains(line, " v") && !strings.Contains(line, "sequence_id=?") && !strings.Contains(line, "(id=?)") {
			t.Errorf("a newer message is looked for by reading the topic: %q", line)
		}
	}
	for _, line := range plan(t, s, `SELECT m.topic_id FROM messages m WHERE m.topic_id IN ($1) AND m.time >= $2`, 1, 0) {
		if strings.HasPrefix(line, "SCAN m") {
			t.Errorf("the events are found by reading the table: %q", line)
		}
	}
}
