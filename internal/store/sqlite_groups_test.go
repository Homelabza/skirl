// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"fmt"
	"testing"
)

// Repeat groups at insert (RC7, docs/specs/RC7.md section 1): which group
// a message joins or starts.

const groupT0 = 1_764_770_000 // a time to count from

// rep stores a message of topic at tm, from sender.
func (f fixture) rep(t *testing.T, topic Topic, id string, tm int64, title, body string, prio int, sender string) *Message {
	t.Helper()
	m := &Message{ID: id, WorkspaceID: f.ws, TopicID: topic.ID, Time: tm, Expires: later,
		Title: title, Body: body, Priority: prio, GroupSender: sender}
	if err := f.s.InsertMessage(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

// wantGroup checks m's group as InsertMessage set it.
func wantGroup(t *testing.T, m *Message, seq int64, count int, first, last int64) {
	t.Helper()
	g := m.Group
	if g == nil {
		t.Fatalf("%s: in no group, want group %d of %d", m.ID, seq, count)
	}
	if g.Seq != seq || g.Count != count || g.First != first || g.Last != last {
		t.Fatalf("%s: group %+v, want {Seq:%d Count:%d First:%d Last:%d}", m.ID, *g, seq, count, first, last)
	}
}

func groupRows(t *testing.T, s *SQLite, topic Topic) int {
	t.Helper()
	var n int
	if err := s.reader.QueryRow(`SELECT count(*) FROM message_groups g JOIN messages m ON m.seq = g.seq WHERE m.topic_id = $1`,
		topic.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestGroupKeyNamesTopicPrioritySubjectAndSender(t *testing.T) {
	base := GroupKey(1, 3, "Disk full", "a")
	if len(base) != 32 {
		t.Fatalf("key %q: want 32 hex characters", base)
	}
	if GroupKey(1, 0, "Disk full", "a") != base {
		t.Error("no priority counts as 3")
	}
	for name, k := range map[string]string{
		"topic": GroupKey(2, 3, "Disk full", "a"), "priority": GroupKey(1, 4, "Disk full", "a"),
		"subject": GroupKey(1, 3, "disk full", "a"), "sender": GroupKey(1, 3, "Disk full", "u1"),
		// The parts are separated: moving bytes between them is another key.
		"boundary": GroupKey(1, 3, "Disk full\x00", ""),
	} {
		if k == base {
			t.Errorf("another %s, the same key", name)
		}
	}
	if GroupSubject("  Backup  ", "x") != "Backup" || GroupSubject(" ", " nas01 full\n") != "nas01 full" {
		t.Error("the subject is the title trimmed, else the text trimmed")
	}
}

// The same title with different texts is one group (375 "Integrity
// checksum changed." naming 375 files); each message keeps its own id and
// seq.
func TestRepeatsOfATitleGroupWhateverTheirText(t *testing.T) {
	f := newFixture(t)
	a := f.rep(t, f.t1, "a1", groupT0, "Integrity checksum changed.", "File /etc/a", 3, "t1")
	wantGroup(t, a, a.Seq, 1, groupT0, groupT0)
	b := f.rep(t, f.t1, "a2", groupT0+10, "Integrity checksum changed.", "File /etc/b", 3, "t1")
	wantGroup(t, b, a.Seq, 2, groupT0, groupT0+10)
	if b.Seq == a.Seq || b.ID == a.ID {
		t.Fatal("a repeat is a message of its own")
	}
}

// Without a title the text is the subject: the same text groups, another
// does not.
func TestRepeatsWithoutATitleGroupByTheirText(t *testing.T) {
	f := newFixture(t)
	a := f.rep(t, f.t1, "b1", groupT0, "", "nas01 disk full", 0, "a")
	b := f.rep(t, f.t1, "b2", groupT0+5, "", "  nas01 disk full\n", 0, "a")
	wantGroup(t, b, a.Seq, 2, groupT0, groupT0+5)
	c := f.rep(t, f.t1, "b3", groupT0+6, "", "nas02 disk full", 0, "a")
	wantGroup(t, c, c.Seq, 1, groupT0+6, groupT0+6)
}

// A different priority is never swallowed: the same subject at 5 after a
// run at 3 starts its own group; none counts as 3.
func TestRepeatsAtAnotherPriorityStartTheirOwnGroup(t *testing.T) {
	f := newFixture(t)
	a := f.rep(t, f.t1, "p1", groupT0, "CPU high", "92%", 3, "u1")
	f.rep(t, f.t1, "p2", groupT0+1, "CPU high", "93%", 3, "u1")
	urgent := f.rep(t, f.t1, "p3", groupT0+2, "CPU high", "99%", 5, "u1")
	wantGroup(t, urgent, urgent.Seq, 1, groupT0+2, groupT0+2)
	none := f.rep(t, f.t1, "p4", groupT0+3, "CPU high", "94%", 0, "u1")
	wantGroup(t, none, a.Seq, 3, groupT0, groupT0+3)
	again := f.rep(t, f.t1, "p5", groupT0+4, "CPU high", "99%", 5, "u1")
	wantGroup(t, again, urgent.Seq, 2, groupT0+2, groupT0+4)
}

// The quiet time closes a group: 14 min 59 s after the last joins, 15 min
// 1 s starts a new one, counted from the last message, not the first.
func TestQuietTimeClosesAGroup(t *testing.T) {
	f := newFixture(t)
	a := f.rep(t, f.t1, "q1", groupT0, "Backup failed", "job 1", 3, "a")
	b := f.rep(t, f.t1, "q2", groupT0+14*60+59, "Backup failed", "job 2", 3, "a")
	wantGroup(t, b, a.Seq, 2, a.Time, b.Time)
	c := f.rep(t, f.t1, "q3", b.Time+14*60+59, "Backup failed", "job 3", 3, "a")
	wantGroup(t, c, a.Seq, 3, a.Time, c.Time)
	d := f.rep(t, f.t1, "q4", c.Time+15*60+1, "Backup failed", "job 4", 3, "a")
	wantGroup(t, d, d.Seq, 1, d.Time, d.Time)
}

// The longest life closes a group that keeps repeating, counted from its
// first message even after that one is deleted.
func TestLongestLifeClosesAGroupThatKeepsRepeating(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	first := f.rep(t, f.t1, "l00", groupT0, "Port scan", "from 10.0.0.1", 3, "a")
	var last *Message
	for k := 1; k < 24; k++ { // every 10 minutes, up to 3 h 50 min
		last = f.rep(t, f.t1, fmt.Sprintf("l%02d", k), groupT0+int64(k)*600, "Port scan", fmt.Sprintf("from 10.0.0.%d", k), 3, "a")
	}
	wantGroup(t, last, first.Seq, 24, groupT0, groupT0+23*600)
	if _, err := f.s.DeleteSequence(ctx, f.t1.ID, first.ID, groupT0); err != nil {
		t.Fatal(err)
	}
	fresh := f.rep(t, f.t1, "l24", groupT0+4*3600, "Port scan", "from 10.0.0.24", 3, "a")
	wantGroup(t, fresh, fresh.Seq, 1, fresh.Time, fresh.Time)
	// The group the first began keeps its name without it.
	ms, err := f.s.SequenceVersions(ctx, f.t1.ID, last.ID, groupT0)
	if err != nil || len(ms) != 1 || ms[0].Group == nil || ms[0].Group.Seq != first.Seq || ms[0].Group.Count != 23 {
		t.Fatalf("the old group after its first went: %+v %v", ms, err)
	}
}

// A deleted message does not keep its group open: the next one counts its
// quiet time from the newest still stored.
func TestADeletedNewestMessageDoesNotKeepAGroupOpen(t *testing.T) {
	f := newFixture(t)
	a := f.rep(t, f.t1, "d1", groupT0, "Door open", "front", 3, "a")
	b := f.rep(t, f.t1, "d2", groupT0+600, "Door open", "front", 3, "a")
	wantGroup(t, b, a.Seq, 2, a.Time, b.Time)
	if _, err := f.s.DeleteSequence(context.Background(), f.t1.ID, b.ID, groupT0); err != nil {
		t.Fatal(err)
	}
	c := f.rep(t, f.t1, "d3", groupT0+1000, "Door open", "front", 3, "a") // 400 s after d2, 1000 s after d1
	wantGroup(t, c, c.Seq, 1, c.Time, c.Time)
}

// Never grouped: a message with a sequence id, a clear or delete event, a
// scheduled message before it is due. A scheduled message is grouped when
// it is delivered, at its time, with the sender who scheduled it.
func TestWhatIsNeverGrouped(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	add := func(m *Message) *Message {
		t.Helper()
		m.WorkspaceID, m.TopicID, m.Expires, m.Title, m.GroupSender = f.ws, f.t1.ID, later, "Deploy", "u1"
		if err := f.s.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		if m.Group != nil {
			t.Fatalf("%s grouped: %+v", m.ID, *m.Group)
		}
		return m
	}
	add(&Message{ID: "n1", Time: groupT0, SequenceID: "deploy-1", Body: "started"})
	add(&Message{ID: "n2", Time: groupT0 + 1, SequenceID: "deploy-1", Body: "finished"})
	add(&Message{ID: "n3", Time: groupT0 + 2, SequenceID: "deploy-1", Event: EventClear})
	add(&Message{ID: "n4", Time: groupT0 + 3, SequenceID: "deploy-1", Event: EventDelete})
	if n := groupRows(t, f.s, f.t1); n != 0 {
		t.Fatalf("%d group rows for sequences and their events", n)
	}
	first := f.rep(t, f.t1, "n5", groupT0+10, "Deploy", "queued", 3, "u1")
	// Scheduled by the same person (its own id claimed as a sequence at
	// publish, as the API does): not grouped while it waits.
	if _, err := f.s.ClaimSequence(ctx, f.t1.ID, "n6", SequenceOwner{Kind: OwnerUser, UserID: 1}, later, groupT0); err != nil {
		t.Fatal(err)
	}
	waiting := &Message{ID: "n6", Time: groupT0 + 60, Scheduled: true, Body: "later"}
	add(waiting)
	if n := groupRows(t, f.s, f.t1); n != 1 {
		t.Fatalf("%d group rows with one waiting, want 1", n)
	}
	due, err := f.s.DueMessages(ctx, groupT0+60, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due: %d %v", len(due), err)
	}
	if err := f.s.DeliverScheduled(ctx, due[0]); err != nil {
		t.Fatal(err)
	}
	wantGroup(t, due[0], first.Seq, 2, groupT0+10, groupT0+60)
	// Scheduled by someone else: delivered into a group of its own.
	if _, err := f.s.ClaimSequence(ctx, f.t1.ID, "n7", SequenceOwner{Kind: OwnerToken, UserID: 1, TokenID: 9}, later, groupT0); err != nil {
		t.Fatal(err)
	}
	add(&Message{ID: "n7", Time: groupT0 + 70, Scheduled: true, Body: "later"})
	due, _ = f.s.DueMessages(ctx, groupT0+70, 10)
	if len(due) != 1 {
		t.Fatalf("due: %d", len(due))
	}
	if err := f.s.DeliverScheduled(ctx, due[0]); err != nil {
		t.Fatal(err)
	}
	wantGroup(t, due[0], due[0].Seq, 1, groupT0+70, groupT0+70)
}

// A topic that does not group puts nothing in message_groups.
func TestATopicThatDoesNotGroupRecordsNothing(t *testing.T) {
	f := newFixture(t)
	if _, err := f.s.writer.Exec(`INSERT INTO topic_grouping (topic_id, repeats, quiet_minutes) VALUES ($1, 0, 15)
		ON CONFLICT (topic_id) DO UPDATE SET repeats = 0`, f.t2.ID); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if m := f.rep(t, f.t2, fmt.Sprintf("o%d", i), groupT0+int64(i), "Same", "same", 3, "a"); m.Group != nil {
			t.Fatalf("grouped in a topic that does not group: %+v", *m.Group)
		}
	}
	if n := groupRows(t, f.s, f.t2); n != 0 {
		t.Fatalf("%d group rows", n)
	}
	// The other topic groups as before.
	a := f.rep(t, f.t1, "o3", groupT0, "Same", "same", 3, "a")
	wantGroup(t, f.rep(t, f.t1, "o4", groupT0+1, "Same", "same", 3, "a"), a.Seq, 2, groupT0, groupT0+1)
}

// A flood of one subject leaves the topic's other subjects their own
// groups: grouping cannot be used to hide something.
func TestAFloodLeavesOtherSubjectsTheirOwnGroups(t *testing.T) {
	f := newFixture(t)
	var flood *Message
	seqs := map[int64]bool{}
	var door *Message
	for i := range 375 {
		m := f.rep(t, f.t1, fmt.Sprintf("f%03d", i), groupT0+int64(i)*6, "Integrity checksum changed.", fmt.Sprintf("File /etc/%d", i), 3, "t1")
		if flood == nil {
			flood = m
		}
		seqs[m.Seq] = true
		switch i {
		case 100:
			door = f.rep(t, f.t1, "door1", m.Time, "Door open", "front", 3, "t1")
			wantGroup(t, door, door.Seq, 1, m.Time, m.Time)
		case 200: // ten minutes later: the door's own group
			wantGroup(t, f.rep(t, f.t1, "door2", m.Time, "Door open", "back", 3, "t1"), door.Seq, 2, door.Time, m.Time)
		}
		if i == 374 {
			wantGroup(t, m, flood.Seq, 375, groupT0, m.Time)
		}
	}
	if len(seqs) != 375 {
		t.Fatalf("%d seqs for 375 messages", len(seqs))
	}
}

// Repeats are a sender's own (SEC2's senders): the same subject from two
// senders is two groups; from one, one.
func TestRepeatsAreTheirSendersOwn(t *testing.T) {
	f := newFixture(t)
	a := f.rep(t, f.t1, "s1", groupT0, "Integrity checksum changed.", "x", 3, "t1")
	b := f.rep(t, f.t1, "s2", groupT0+1, "Integrity checksum changed.", "x", 3, "t2")
	wantGroup(t, b, b.Seq, 1, b.Time, b.Time)
	wantGroup(t, f.rep(t, f.t1, "s3", groupT0+2, "Integrity checksum changed.", "y", 3, "t1"), a.Seq, 2, a.Time, groupT0+2)
	wantGroup(t, f.rep(t, f.t1, "s4", groupT0+3, "Integrity checksum changed.", "y", 3, "t2"), b.Seq, 2, b.Time, groupT0+3)
}
