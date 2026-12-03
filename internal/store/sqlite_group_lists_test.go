// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"fmt"
	"testing"
)

// Groups in the lists and counts (RC7): a group is one row, its newest
// message; a search shows every message; counts take a group once; each
// message stays a message of its own.

const wazuhTitle = "Integrity checksum changed."

// burst stores n repeats in topic, 6 s apart from groupT0 (375 take 37.5
// minutes, all within one group), and returns them oldest first.
func (f inboxFixture) burst(t *testing.T, topic Topic, n int) []*Message {
	t.Helper()
	out := make([]*Message, n)
	for i := range n {
		out[i] = f.rep(t, topic, fmt.Sprintf("w%04d", i), groupT0+int64(i)*6, wazuhTitle, fmt.Sprintf("File /etc/f%d modified", i), 3, "t1")
	}
	return out
}

func (f inboxFixture) page(t *testing.T, q InboxQuery) []InboxMessage {
	t.Helper()
	if q.UserID == 0 {
		q.UserID = f.u.ID
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	q.Now = groupT0
	p, err := f.s.ListInboxPage(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return p.Messages
}

// 375 repeats are one row with count 375 and the newest text, in the
// inbox and in the topic's list; every other message keeps its own row;
// paging never shows the group's older messages.
func TestRepeatsAreOneRowInTheLists(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	other := f.rep(t, f.t1, "other1", groupT0+100, "Door open", "front", 3, "t1")
	ws := f.burst(t, f.t1, 375)
	later := f.rep(t, f.t2, "other2", groupT0+3000, "", "nas01 disk full", 4, "a")
	for _, tp := range []Topic{f.t1, f.t2} {
		if _, err := f.s.Subscribe(ctx, f.u.ID, tp.ID, true, 1); err != nil {
			t.Fatal(err)
		}
	}
	newest := ws[374]
	rows := f.page(t, InboxQuery{Topics: f.topics(t)})
	if len(rows) != 3 || rows[0].ID != later.ID || rows[1].ID != newest.ID || rows[2].ID != other.ID {
		t.Fatalf("inbox: %v", ids(messagesOf(rows)))
	}
	g := rows[1].Group
	if g == nil || g.Seq != ws[0].Seq || g.Count != 375 || g.First != ws[0].Time || g.Last != newest.Time ||
		rows[1].Body != "File /etc/f374 modified" || rows[1].Read {
		t.Fatalf("the group's row: %+v %+v", rows[1].Message, g)
	}
	if rows[0].Group == nil || rows[0].Group.Count != 1 || rows[2].Group == nil || rows[2].Group.Count != 1 {
		t.Fatal("a message alone is a group of one")
	}
	if one := f.page(t, InboxQuery{Topics: f.topics(t)[:1]}); len(one) != 2 || one[0].ID != newest.ID {
		t.Fatalf("the topic's list: %v", ids(messagesOf(one)))
	}
	if urgent := f.page(t, InboxQuery{Topics: f.topics(t), MinPriority: 4}); len(urgent) != 1 || urgent[0].ID != later.ID {
		t.Fatalf("urgent: %v", ids(messagesOf(urgent)))
	}
	// A page at a time: each row once, none of the group's older ones.
	var seen []string
	before := int64(0)
	for {
		p := f.page(t, InboxQuery{Topics: f.topics(t), Limit: 1, Before: before})
		if len(p) == 0 {
			break
		}
		seen = append(seen, p[0].ID)
		before = p[0].Seq
	}
	if len(seen) != 3 {
		t.Fatalf("paged: %v", seen)
	}
	// Unread: the row is unread while its newest is.
	if unread := f.page(t, InboxQuery{Topics: f.topics(t), Unread: true}); len(unread) != 3 {
		t.Fatalf("unread: %v", ids(messagesOf(unread)))
	}
}

func messagesOf(rows []InboxMessage) []*Message {
	out := make([]*Message, len(rows))
	for i, r := range rows {
		out[i] = r.Message
	}
	return out
}

// Search does not collapse: every one of the 375 is found, each with its
// group.
func TestSearchFindsEveryRepeat(t *testing.T) {
	f := newInboxFixture(t)
	f.burst(t, f.t1, 375)
	topics := []InboxTopic{{ID: f.t1.ID, ReadThrough: NotSubscribed}}
	found := map[string]bool{}
	before := int64(0)
	for {
		p := f.page(t, InboxQuery{Topics: topics, Search: []string{"integrity"}, Limit: 100, Before: before})
		if len(p) == 0 {
			break
		}
		for _, m := range p {
			if m.Group == nil || m.Group.Count != 375 {
				t.Fatalf("%s: group %+v", m.ID, m.Group)
			}
			found[m.ID] = true
		}
		before = p[len(p)-1].Seq
	}
	if len(found) != 375 {
		t.Fatalf("search found %d of 375", len(found))
	}
	if p := f.page(t, InboxQuery{Topics: topics, Search: []string{"f123"}}); len(p) != 1 || p[0].ID != "w0123" {
		t.Fatalf("one file's message: %v", ids(messagesOf(p)))
	}
}

// Each message of a group opens on its own and can be deleted on its own;
// the row then counts what is left, and shows the newest left.
func TestEachRepeatOpensAndGoesOnItsOwn(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	ws := f.burst(t, f.t1, 375)
	for _, w := range ws {
		m, err := f.s.MessageByID(ctx, f.ws, w.ID, groupT0)
		if err != nil || m.Body != w.Body || m.Group == nil || m.Group.Seq != ws[0].Seq || m.Group.Count != 375 {
			t.Fatalf("%s: %+v %v", w.ID, m, err)
		}
	}
	topics := []InboxTopic{{ID: f.t1.ID, ReadThrough: NotSubscribed}}
	if _, err := f.s.DeleteSequence(ctx, f.t1.ID, ws[374].ID, groupT0); err != nil {
		t.Fatal(err)
	}
	if rows := f.page(t, InboxQuery{Topics: topics}); len(rows) != 1 || rows[0].ID != ws[373].ID || rows[0].Group.Count != 374 {
		t.Fatalf("after the newest went: %v %+v", ids(messagesOf(rows)), rows[0].Group)
	}
	if _, err := f.s.DeleteSequence(ctx, f.t1.ID, ws[0].ID, groupT0); err != nil {
		t.Fatal(err)
	}
	rows := f.page(t, InboxQuery{Topics: topics})
	if len(rows) != 1 || rows[0].Group.Count != 373 || rows[0].Group.Seq != ws[0].Seq || rows[0].Group.First != ws[1].Time {
		t.Fatalf("after the first went: %+v", rows[0].Group)
	}
	// An update sent under a grouped message's id takes its place in the
	// list; the rest of its group stays one row.
	upd := &Message{ID: "upd1", WorkspaceID: f.ws, TopicID: f.t1.ID, Time: groupT0 + 3000, Expires: later, SequenceID: ws[373].ID,
		Title: wazuhTitle, Body: "checked again", GroupSender: "t1"}
	if err := f.s.InsertMessage(ctx, upd); err != nil {
		t.Fatal(err)
	}
	rows = f.page(t, InboxQuery{Topics: topics})
	if len(rows) != 2 || rows[0].ID != "upd1" || rows[1].ID != ws[372].ID || rows[1].Group.Count != 372 {
		t.Fatalf("after an update of the newest: %v", ids(messagesOf(rows)))
	}
}

// Unread counts take a group once, as its newest message; marking the
// group read marks every message of it, for that person only.
func TestUnreadCountsAGroupOnce(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	bob := newUser(t, f.s, f.ws, "bob", RoleMember)
	f.rep(t, f.t1, "alone", groupT0, "Door open", "front", 5, "t1")
	ws := f.burst(t, f.t1, 375)
	for _, u := range []int64{f.u.ID, bob.ID} {
		if _, err := f.s.Subscribe(ctx, u, f.t1.ID, true, 1); err != nil {
			t.Fatal(err)
		}
	}
	stats := func(u int64) TopicStats {
		t.Helper()
		st, err := f.s.TopicStats(ctx, u, []int64{f.t1.ID}, groupT0)
		if err != nil {
			t.Fatal(err)
		}
		return st[f.t1.ID]
	}
	if st := stats(f.u.ID); st.Unread != 2 || st.UnreadUrgent != 1 {
		t.Fatalf("unread %d urgent %d, want 2 and 1", st.Unread, st.UnreadUrgent)
	}
	if err := f.s.SetGroupRead(ctx, f.u.ID, f.t1.ID, ws[0].Seq, true, groupT0); err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		if read, err := f.s.IsRead(ctx, f.u.ID, w); err != nil || !read {
			t.Fatalf("%s read %v %v", w.ID, read, err)
		}
	}
	if st := stats(f.u.ID); st.Unread != 1 {
		t.Fatalf("after opening the group: unread %d, want 1", st.Unread)
	}
	if st := stats(bob.ID); st.Unread != 2 {
		t.Fatalf("bob's unread %d: another person's reading changed his", st.Unread)
	}
	// Read through the high-water mark, the marks go: unread again needs
	// marks, read again none.
	if err := f.s.MarkAllRead(ctx, f.u.ID, []int64{f.t1.ID}, ws[374].Seq); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetGroupRead(ctx, f.u.ID, f.t1.ID, ws[0].Seq, false, groupT0); err != nil {
		t.Fatal(err)
	}
	if st := stats(f.u.ID); st.Unread != 1 || f.marks(t) != 375 {
		t.Fatalf("unread again: %d, %d marks", st.Unread, f.marks(t))
	}
	if err := f.s.SetGroupRead(ctx, f.u.ID, f.t1.ID, ws[0].Seq, true, groupT0); err != nil {
		t.Fatal(err)
	}
	if st := stats(f.u.ID); st.Unread != 0 || f.marks(t) != 0 {
		t.Fatalf("read again: %d, %d marks", st.Unread, f.marks(t))
	}
}

// The group's own page: its messages, newest first, a page at a time,
// only in the topic asked for.
func TestAGroupsOwnPage(t *testing.T) {
	f := newInboxFixture(t)
	ws := f.burst(t, f.t1, 375)
	topics := []InboxTopic{{ID: f.t1.ID, ReadThrough: NotSubscribed}}
	var got []*Message
	before := int64(0)
	for {
		p := f.page(t, InboxQuery{Topics: topics, Group: ws[0].Seq, Limit: 100, Before: before})
		if len(p) == 0 {
			break
		}
		got = append(got, messagesOf(p)...)
		before = p[len(p)-1].Seq
	}
	if len(got) != 375 || got[0].ID != ws[374].ID || got[374].ID != ws[0].ID {
		t.Fatalf("%d messages", len(got))
	}
	if p := f.page(t, InboxQuery{Topics: []InboxTopic{{ID: f.t2.ID}}, Group: ws[0].Seq}); len(p) != 0 {
		t.Fatalf("the group through another topic: %d", len(p))
	}
}
