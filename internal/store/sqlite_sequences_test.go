// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
	"testing"
)

func TestSequences(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	if _, err := f.s.Subscribe(ctx, f.u.ID, f.t1.ID, true, 1); err != nil {
		t.Fatal(err)
	}
	put := func(id, sid string, topic Topic, mod func(*Message)) *Message {
		t.Helper()
		m := &Message{ID: id, WorkspaceID: f.ws, TopicID: topic.ID, Time: 100, Expires: later, Body: id, SequenceID: sid}
		if mod != nil {
			mod(m)
		}
		if err := f.s.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	put("a1", "", f.t1, nil)
	put("a2", "a1", f.t1, nil) // an update of a1, by its id
	put("b1", "job", f.t1, nil)
	put("b2", "job", f.t1, nil)
	put("b3", "job", f.t1, func(m *Message) { m.Scheduled = true }) // not due: not the newest yet
	put("x1", "", f.t1, nil)
	put("c1", "job", f.t2, nil)                                       // another topic's "job"
	put("e1", "job", f.t1, func(m *Message) { m.Event = EventClear }) // an event is no version
	if got := f.list(t, InboxQuery{Topics: f.topics(t)}); got != "x1*,b2*,a2*" {
		t.Fatalf("inbox %q", got)
	}
	ms, err := f.s.ListInbox(ctx, InboxQuery{UserID: f.u.ID, Topics: f.topics(t), Limit: 10, Now: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if want := map[string]int{"x1": 0, "b2": 1, "a2": 1}[m.ID]; m.Updates != want {
			t.Errorf("%s: %d updates, want %d", m.ID, m.Updates, want)
		}
	}
	if st := f.stats(t, f.t1.ID)[f.t1.ID]; st.Unread != 3 {
		t.Errorf("unread %d", st.Unread)
	}
	// An earlier version still opens by its id.
	if m, err := f.s.MessageByID(ctx, f.ws, "b1", 200); err != nil || m.Sequence() != "job" {
		t.Fatalf("b1: %v %v", m, err)
	}
	vs, err := f.s.SequenceVersions(ctx, f.t1.ID, "job", 200)
	if err != nil || ids(vs) != "b2,b1" {
		t.Fatalf("versions %q %v", ids(vs), err)
	}
	if vs, _ := f.s.SequenceVersions(ctx, f.t1.ID, "a1", 200); ids(vs) != "a2,a1" {
		t.Fatalf("versions of a1 %q", ids(vs))
	}
	// A file of a version expires with the delete.
	if err := f.s.InsertFile(ctx, File{ID: "f1", WorkspaceID: f.ws, MessageID: "b1", Cached: true, Owner: "u1", Name: "x", Type: "text/plain",
		Size: 5, Expires: later, CreatedAt: 100}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.DeleteScheduledSequence(ctx, f.t1.ID, "job"); err != nil || n != 1 {
		t.Fatalf("scheduled: %d %v", n, err)
	}
	if n, err := f.s.DeleteSequence(ctx, f.t1.ID, "job", 150); err != nil || n != 2 {
		t.Fatalf("delete: %d %v", n, err)
	}
	if _, err := f.s.FileByID(ctx, f.ws, "f1", 120); !errors.Is(err, ErrNotFound) {
		t.Fatalf("file: %v", err)
	}
	if v, total, _ := f.s.FileUsage(ctx, f.ws, "u1", 200); v != 0 || total != 0 {
		t.Fatalf("usage %d %d", v, total)
	}
	if got := f.list(t, InboxQuery{Topics: f.topics(t)}); got != "x1*,a2*" {
		t.Fatalf("after delete %q", got)
	}
	// The other topic's sequence and the stored event stay.
	if vs, _ := f.s.SequenceVersions(ctx, f.t2.ID, "job", 200); ids(vs) != "c1" {
		t.Fatalf("other topic %q", ids(vs))
	}
	if subs, err := f.s.SubscriberIDs(ctx, f.t1.ID); err != nil || len(subs) != 1 || subs[0] != f.u.ID {
		t.Fatalf("subscribers %v %v", subs, err)
	}
}
