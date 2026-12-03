// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// Migration 0036 (RC7): repeat groups. A server at schema 36 holds a
// topic's own grouping, a group of two messages and a delivery that was a
// repeat; the upgrade tests read them back (upgradeFills, upgradeChecks).

func fillRepeatGroups(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO topic_grouping (topic_id, repeats, quiet_minutes) VALUES (%d, 0, 30)`, d.news),
		msgSQL(d, "upgrademsg36", "Integrity checksum changed.", "File /etc/a", "", "", 3),
		msgSQL(d, "upgrademsg37", "Integrity checksum changed.", "File /etc/b", "", "", 3))
	var first, second int64
	_ = db.QueryRow(`SELECT seq FROM messages WHERE id = 'upgrademsg36'`).Scan(&first)
	_ = db.QueryRow(`SELECT seq FROM messages WHERE id = 'upgrademsg37'`).Scan(&second)
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO message_groups (seq, key, group_seq, began) VALUES (%d, 'upgradekey36', %d, %d), (%d, 'upgradekey36', %d, %d)`,
			first, first, d.now, second, first, d.now),
		fmt.Sprintf(`INSERT INTO delivery_groups (delivery_id, grouped, closed_at) SELECT id, 1, %d FROM deliveries ORDER BY id LIMIT 1`, d.now))
}

func checkRepeatGroups(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	if tp, err := s.TopicByName(ctx, d.ws, "news"); err != nil || tp.Grouping != (Grouping{Repeats: false, QuietMinutes: 30}) {
		t.Errorf("news's grouping: %+v %v", tp.Grouping, err)
	}
	m, err := s.MessageByID(ctx, d.ws, "upgrademsg37", d.now)
	if err != nil || m.Group == nil || m.Group.Seq != d.seq["upgrademsg36"] || m.Group.Count != 2 {
		t.Errorf("the group: %+v %v", m, err)
	}
	var grouped, closed int64
	if err := s.reader.QueryRow(`SELECT grouped, closed_at FROM delivery_groups`).Scan(&grouped, &closed); err != nil || grouped != 1 || closed != d.now {
		t.Errorf("the delivery's group row: %d %d %v", grouped, closed, err)
	}
}

// Messages stored by 1.0.0-rc.6 show after the upgrade exactly as before:
// each its own row, in no group, each counted; repeats stored from then
// on group, never with the old ones.
func TestMessagesFromBeforeTheUpgradeShowAsTheyWere(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "skirl.db")
	d := buildAtSchema(t, path, 35) // 1.0.0-rc.6's newest migration
	db := rawOpen(t, path)
	var old []string
	for i := range 3 {
		id := fmt.Sprintf("rc6repeat%03d", i)
		old = append(old, id)
		execAll(t, db, msgSQL(d, id, "Integrity checksum changed.", fmt.Sprintf("File /etc/old%d", i), "", "", 3))
	}
	_ = db.Close()
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	topics := []InboxTopic{{ID: d.alerts, ReadThrough: NotSubscribed}}
	list := func() []InboxMessage {
		t.Helper()
		p, err := s.ListInboxPage(ctx, InboxQuery{UserID: d.ann, Topics: topics, Limit: 100, Now: d.now})
		if err != nil {
			t.Fatal(err)
		}
		return p.Messages
	}
	before := list()
	rows := map[string]InboxMessage{}
	for _, m := range before {
		rows[m.ID] = m
	}
	for _, id := range old {
		if m, ok := rows[id]; !ok || m.Group != nil {
			t.Fatalf("%s after the upgrade: %+v (shown %v)", id, m.Message, ok)
		}
	}
	a, _ := s.TopicStats(ctx, d.ann, []int64{d.alerts}, d.now)
	// Repeats from now on group, by themselves.
	for i := range 2 {
		m := &Message{ID: fmt.Sprintf("rc7repeat%03d", i), WorkspaceID: d.ws, TopicID: d.alerts, Time: d.now + 10, Expires: d.exp,
			Title: "Integrity checksum changed.", Body: fmt.Sprintf("File /etc/new%d", i), Priority: 3, GroupSender: "a"}
		if err := s.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		if m.Group == nil || m.Group.Count != i+1 {
			t.Fatalf("a repeat after the upgrade: %+v", m.Group)
		}
	}
	after := list()
	if len(after) != len(before)+1 || after[0].ID != "rc7repeat001" || after[0].Group.Count != 2 {
		t.Fatalf("%d rows after two new repeats (%d before), newest %s %+v", len(after), len(before), after[0].ID, after[0].Group)
	}
	for _, m := range after[1:] {
		if m.Group != nil {
			t.Errorf("%s grouped: %+v", m.ID, m.Group)
		}
	}
	if b, _ := s.TopicStats(ctx, d.ann, []int64{d.alerts}, d.now); b[d.alerts].Unread != a[d.alerts].Unread+1 {
		t.Errorf("unread %d after two repeats, %d before", b[d.alerts].Unread, a[d.alerts].Unread)
	}
}
