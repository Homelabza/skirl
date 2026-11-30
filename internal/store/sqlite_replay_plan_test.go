// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

// What a replay sends is fixed when it is planned, before the stream says
// "open": a message deleted afterwards does not move where it starts (the
// T4 round's review: since=<id> was looked up again by every replay query, so
// a delete in between made it replay everything).

// replayIDs plans a replay of topic and runs it, with del between the two.
func replayIDs(t *testing.T, s *SQLite, topic Topic, since Since, del func()) string {
	t.Helper()
	ctx := context.Background()
	p, err := s.PlanReplay(ctx, MessageQuery{TopicIDs: []int64{topic.ID}, Since: since, Now: 200})
	if err != nil {
		t.Fatal(err)
	}
	if del != nil {
		del()
	}
	var got []string
	if err := s.Replay(ctx, p, func(m *Message) error {
		got = append(got, m.ID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return strings.Join(got, ",")
}

func (f inboxFixture) deleteSeq(t *testing.T, topic Topic, sid string) {
	t.Helper()
	if _, err := f.s.DeleteSequence(context.Background(), topic.ID, sid, 150); err != nil {
		t.Fatal(err)
	}
}

func TestReplayIsFixedWhenPlanned(t *testing.T) {
	t.Run("since the newest, deleted after the plan", func(t *testing.T) {
		f := newInboxFixture(t)
		f.add(t, f.t1, "first", "", "older", 3)
		f.add(t, f.t1, "gone", "", "newest", 3)
		got := replayIDs(t, f.s, f.t1, Since{Kind: SinceID, ID: "gone"}, func() { f.deleteSeq(t, f.t1, "gone") })
		if got != "" {
			t.Fatalf("replayed %q after the plan said nothing comes after gone", got)
		}
	})
	t.Run("latest, deleted after the plan", func(t *testing.T) {
		f := newInboxFixture(t)
		f.add(t, f.t1, "first", "", "older", 3)
		f.add(t, f.t1, "gone", "", "newest", 3)
		got := replayIDs(t, f.s, f.t1, Since{Kind: SinceLatest}, func() { f.deleteSeq(t, f.t1, "gone") })
		if got != "" {
			t.Fatalf("since=latest replayed %q; the plan chose gone, which went", got)
		}
	})
}

// since=<id of a deleted message> starts where it was, as ntfy v2.38.2
// answers (it keeps the row): what came after it, the delete included. An
// expired id is unknown, to Skirl as to ntfy: everything is replayed.
func TestSinceADeletedMessageStartsWhereItWas(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	f.add(t, f.t1, "first", "", "older", 3)
	f.add(t, f.t1, "gone", "", "deleted", 3)
	f.add(t, f.t1, "between", "", "sent before the delete", 3)
	f.deleteSeq(t, f.t1, "gone")
	ev := &Message{ID: "delevent", WorkspaceID: f.ws, TopicID: f.t1.ID, Time: 150, Expires: later, SequenceID: "gone", Event: EventDelete}
	if err := f.s.InsertMessage(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if got := replayIDs(t, f.s, f.t1, Since{Kind: SinceID, ID: "gone"}, nil); got != "between,delevent" {
		t.Fatalf("since=gone replayed %q, want between,delevent", got)
	}
	if got := replayIDs(t, f.s, f.t1, Since{Kind: SinceID, ID: "neverseen12"}, nil); got != "first,between,delevent" {
		t.Fatalf("since=<unknown> replayed %q, want everything", got)
	}
	// The position goes when the message would have expired.
	var n int
	if _, err := f.s.DeleteExpired(ctx, later); err != nil {
		t.Fatal(err)
	}
	if err := f.s.writer.QueryRow(`SELECT count(*) FROM deleted_messages`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d positions kept past their expiry (%v)", n, err)
	}
}

// Fill and check 16 (sqlite_upgrade_test.go): a message deleted at schema
// 16 keeps its place for since=.
func fillDeletedPositions(t *testing.T, db *sql.DB, d *upgradeData) {
	var seq int64
	if err := db.QueryRow(fmt.Sprintf(`INSERT INTO messages (id, workspace_id, topic_id, time, expires, body)
		VALUES ('upgradedel01', %d, %d, %d, %d, 'deleted') RETURNING seq`, d.ws, d.alerts, d.now, d.exp)).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO deleted_messages (id, topic_id, seq, expires) VALUES ('upgradedel01', %d, %d, %d)`, d.alerts, seq, d.exp),
		`DELETE FROM messages WHERE id = 'upgradedel01'`,
		fmt.Sprintf(`INSERT INTO messages (id, workspace_id, topic_id, time, expires, body) VALUES ('upgradeaft01', %d, %d, %d, %d, 'after')`,
			d.ws, d.alerts, d.now, d.exp))
}

func checkDeletedPositions(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	p, err := s.PlanReplay(ctx, MessageQuery{TopicIDs: []int64{d.alerts}, Since: Since{Kind: SinceID, ID: "upgradedel01"}, Now: d.now})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := s.Replay(ctx, p, func(m *Message) error {
		got = append(got, m.ID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0] != "upgradeaft01" {
		t.Errorf("since the deleted upgradedel01: %v, want upgradeaft01 first and nothing older", got)
	}
}
