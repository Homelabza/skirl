// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// Migration 0014 (ids never reused): its upgrade fill and check, and what
// the rebuild must keep.

// goneAt14 is what fill 14 deleted, per database built: the newest person
// and the newest message, whose ids must never come back.
var goneAt14 = map[*upgradeData][2]int64{}

// fillIDsNeverReused deletes the newest person and the newest message, as
// a server at schema 14 would.
func fillIDsNeverReused(t *testing.T, db *sql.DB, d *upgradeData) {
	var user, seq int64
	if err := db.QueryRow(fmt.Sprintf(`INSERT INTO users (workspace_id, username, password_hash, role, created_at)
		VALUES (%d, 'gone14', 'h', 'member', %d) RETURNING id`, d.ws, d.now)).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(fmt.Sprintf(`INSERT INTO messages (id, workspace_id, topic_id, time, expires, body)
		VALUES ('upgrademsg14', %d, %d, %d, %d, 'gone') RETURNING seq`, d.ws, d.alerts, d.now, d.exp)).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	execAll(t, db, fmt.Sprintf(`DELETE FROM users WHERE id = %d`, user), fmt.Sprintf(`DELETE FROM messages WHERE seq = %d`, seq))
	goneAt14[d] = [2]int64{user, seq}
}

// checkIDsNeverReused: later migrations keep the ids SQLite will not give again.
func checkIDsNeverReused(t *testing.T, s *SQLite, d *upgradeData) {
	gone := goneAt14[d]
	for i, table := range []string{"users", "messages"} {
		var seq int64
		if err := s.reader.QueryRow(`SELECT seq FROM sqlite_sequence WHERE name = $1`, table).Scan(&seq); err != nil || seq < gone[i] {
			t.Errorf("%s: sqlite_sequence %d (%v), below %d, which was given before", table, seq, err, gone[i])
		}
	}
}

// dumpTables is every row of every table but the bookkeeping ones, with its
// columns in order, as text.
func dumpTables(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'messages_fts%' AND name <> 'schema_migrations'`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		names = append(names, n)
	}
	_ = rows.Close()
	out := map[string]string{}
	for _, n := range names {
		r, err := db.Query(`SELECT * FROM "` + n + `" ORDER BY rowid`)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := r.Columns()
		var b strings.Builder
		b.WriteString(strings.Join(cols, ",") + "\n")
		for r.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := r.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "%v\n", vals)
		}
		_ = r.Close()
		out[n] = b.String()
	}
	return out
}

// Upgrading a database at schema 13 (1.0.0-test.8) whose newest rows were
// deleted keeps every row and every id, columns in their order, the search
// index, and gives none of the deleted ids again.
func TestUpgradeTo14KeepsEveryIDAndGivesNoneAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skirl.db")
	d := buildAtSchema(t, path, 13)
	db, err := sql.Open("sqlite", sqliteDSN(path, "foreign_keys(1)"))
	if err != nil {
		t.Fatal(err)
	}
	ret := func(q string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow(q).Scan(&id); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return id
	}
	// What a server at 1.0.0-test.8 leaves behind. Ann read through the
	// newest message, which then went; Bob, the newest person, was deleted
	// as T3 does it (his file stays, owned by deleted:u<id>). Those two are
	// what the database still remembers of ids it gave; of the other tables
	// a deleted newest row leaves no trace.
	gone := map[string]int64{"users": d.bob}
	gone["messages"] = ret(fmt.Sprintf(`INSERT INTO messages (id, workspace_id, topic_id, time, expires, body) VALUES ('upgradegone1', %d, %d, %d, %d, 'gone') RETURNING seq`,
		d.ws, d.alerts, d.now, d.exp))
	execAll(t, db, fmt.Sprintf(`UPDATE subscriptions SET read_through_seq = %d WHERE user_id = %d`, gone["messages"], d.ann),
		fmt.Sprintf(`DELETE FROM messages WHERE seq = %d`, gone["messages"]),
		fmt.Sprintf(`UPDATE attachments SET owner = 'deleted:' || owner WHERE user_id = %d`, d.bob),
		fmt.Sprintf(`DELETE FROM users WHERE id = %d`, d.bob),
		// 0015 renames these (its own fill and check cover that); here
		// every row must come through unchanged.
		`DELETE FROM templates WHERE name IN ('auto', 'forgejo')`)
	before := dumpTables(t, db)
	_ = db.Close()

	s, err := OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	after := dumpTables(t, s.writer)
	// Settings later migrations add for an install that was set up: the
	// setup step closed (0024) and the trusted list it was using (0025).
	var kept []string
	for _, line := range strings.SplitAfter(after["settings"], "\n") {
		if !strings.Contains(line, " setup.closed_at ") && !strings.Contains(line, " proxy.trusted ") {
			kept = append(kept, line)
		}
	}
	after["settings"] = strings.Join(kept, "")
	for table, rows := range before {
		if table == "attachments" || table == "messages" {
			rows = keyed(rows, []string{"upgradefile1", "upgradefile2"}) // migration 0023: a file's key, not its id
		}
		if after[table] != rows {
			t.Errorf("%s changed:\nbefore %s\nafter  %s", table, rows, after[table])
		}
	}
	// Later migrations may add tables (these); none goes.
	later := map[string]bool{"deleted_messages": true, "device_workers": true, "delivery_handlers": true, "sequence_owners": true,
		"session_state": true, "device_sessions": true, "sign_in_prefs": true, "token_origins": true, "topic_senders": true,
		"access_epoch":     true, // 0034
		"delivery_answers": true, // 0035 (T6)
		"device_histories": true, "device_links": true, "device_events": true, "device_push_keys": true}
	later["topics_taken_over"], later["attachment_topics"] = true, true                           // 0032 (SEC3)
	later["message_groups"], later["topic_grouping"], later["delivery_groups"] = true, true, true // 0036 (RC7)
	for table := range after {
		if _, ok := before[table]; !ok && !later[table] {
			t.Errorf("table %s appeared", table)
		}
	}
	// The search index still finds what was there (its rowid is seq).
	if got, err := s.ListInbox(context.Background(), InboxQuery{UserID: d.ann, Topics: []InboxTopic{{ID: d.alerts}}, Search: []string{"disk"}, Limit: 10, Now: d.now}); err != nil || len(got) != 1 || got[0].ID != "upgrademsg01" {
		t.Errorf("search for what was there: %d results, %v", len(got), err)
	}
	var fk int
	if err := s.writer.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Errorf("the writer's foreign keys are %d after migrating (%v)", fk, err)
	}

	// Nothing deleted, before the upgrade or after, is given again.
	added := map[string]string{
		"workspaces":      `INSERT INTO workspaces (name, created_at) VALUES ('new', 1) RETURNING id`,
		"topics":          fmt.Sprintf(`INSERT INTO topics (workspace_id, name, created_at) VALUES (%d, 'new', 1) RETURNING id`, d.ws),
		"users":           fmt.Sprintf(`INSERT INTO users (workspace_id, username, password_hash, role, created_at) VALUES (%d, 'new', 'h', 'member', 1) RETURNING id`, d.ws),
		"tokens":          fmt.Sprintf(`INSERT INTO tokens (workspace_id, user_id, name, token_hash, display_prefix, can_read, can_publish, created_at) VALUES (%d, %d, 'n', 'new-hash', 'x', 1, 0, 1) RETURNING id`, d.ws, d.ann),
		"messages":        fmt.Sprintf(`INSERT INTO messages (id, workspace_id, topic_id, time, expires, body) VALUES ('upgradenew01', %d, %d, %d, %d, 'new') RETURNING seq`, d.ws, d.alerts, d.now, d.exp),
		"devices":         fmt.Sprintf(`INSERT INTO devices (workspace_id, user_id, origin, push_endpoint, push_p256dh, push_auth, created_at, last_seen_at) VALUES (%d, %d, 'o', 'https://push.example.invalid/new', 'p', 'a', 1, 1) RETURNING id`, d.ws, d.ann),
		"deliveries":      fmt.Sprintf(`INSERT INTO deliveries (device_id, status, created_at) VALUES (%d, 'sent', 1) RETURNING id`, d.device),
		"captured_bodies": fmt.Sprintf(`INSERT INTO captured_bodies (topic_id, received_at, body) VALUES (%d, 1, CAST('y' AS BLOB)) RETURNING id`, d.alerts),
	}
	for table, q := range added {
		var first, second int64
		if err := s.writer.QueryRow(q).Scan(&first); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		if first <= gone[table] {
			t.Errorf("%s: id %d was given again (deleted before the upgrade)", table, first)
		}
		key := "id"
		if table == "messages" {
			key = "seq"
		}
		if _, err := s.writer.Exec(fmt.Sprintf(`DELETE FROM %s WHERE %s = %d`, table, key, first)); err != nil {
			t.Fatal(err)
		}
		if err := s.writer.QueryRow(q).Scan(&second); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		if second <= first {
			t.Errorf("%s: id %d was given again (deleted after the upgrade)", table, second)
		}
	}
	// The new message is found by search: the triggers came back.
	got, err := s.ListInbox(context.Background(), InboxQuery{UserID: d.ann, Topics: []InboxTopic{{ID: d.alerts}}, Search: []string{"new"}, Limit: 10, Now: d.now})
	if err != nil || len(got) != 1 || got[0].ID != "upgradenew01" {
		t.Errorf("search after the upgrade: %d results, %v", len(got), err)
	}
	// And it is unread: Ann's read-through was the seq of the one that went.
	if m, _ := s.MessageByID(context.Background(), d.ws, "upgradenew01", d.now); m != nil {
		if read, err := s.IsRead(context.Background(), d.ann, m); err != nil || read {
			t.Errorf("the first message after the upgrade is read = %v (%v)", read, err)
		}
	}
}

// test.8's Mark all read stored any through it was sent. A read-through no
// deleted messages could explain does not seed the message sequence: the
// next message still gets a seq the web app reads exactly.
func TestUpgradeTo14LeavesOutAnImpossibleReadThrough(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skirl.db")
	d := buildAtSchema(t, path, 13)
	db, err := sql.Open("sqlite", sqliteDSN(path, "foreign_keys(1)"))
	if err != nil {
		t.Fatal(err)
	}
	execAll(t, db, fmt.Sprintf(`UPDATE subscriptions SET read_through_seq = 9223372036854775807 WHERE user_id = %d`, d.ann))
	_ = db.Close()
	s, err := OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	var newest, seq int64
	if err := s.writer.QueryRow(`SELECT max(seq) FROM messages`).Scan(&newest); err != nil {
		t.Fatal(err)
	}
	if err := s.writer.QueryRow(fmt.Sprintf(`INSERT INTO messages (id, workspace_id, topic_id, time, expires, body)
		VALUES ('upgradeplant1', %d, %d, %d, %d, 'x') RETURNING seq`, d.ws, d.alerts, d.now, d.exp)).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	if seq != newest+1 {
		t.Errorf("the next message got seq %d after a planted read-through; want %d", seq, newest+1)
	}
}

// The run checks every foreign key before it commits: a row that refers
// to nothing fails it, naming the table, and changes nothing; the
// connection gets its foreign keys back either way.
func TestMigrationsCheckForeignKeysAndRestoreThem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skirl.db")
	buildAtSchema(t, path, 2)
	db, err := sql.Open("sqlite", sqliteDSN(path, "foreign_keys(1)"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1) // as the writer: the one connection must come back as it was
	all, _ := embeddedMigrations()
	files := fstest.MapFS{}
	for _, m := range all[:2] {
		files[m.name] = &fstest.MapFile{Data: []byte(m.sql)}
	}
	files["0003_orphan.sql"] = &fstest.MapFile{Data: []byte(`INSERT INTO topic_access (topic_id, user_id, can_read, can_publish) VALUES (999, 999, 1, 0);`)}
	err = migrate(context.Background(), db, fs.FS(files), time.Now().Unix())
	if err == nil || !strings.Contains(err.Error(), "0003_orphan.sql") || !strings.Contains(err.Error(), "topic_access") || !strings.Contains(err.Error(), "unchanged") {
		t.Fatalf("err = %v", err)
	}
	var n, fk int
	_ = db.QueryRow(`SELECT count(*) FROM topic_access`).Scan(&n)
	if v, _ := InspectDatabase(context.Background(), path); v != 2 || n != 1 {
		t.Errorf("schema %d with %d grants; want 2 and the one there was", v, n)
	}
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Errorf("foreign keys %d after a failed run (%v), want 1", fk, err)
	}
	delete(files, "0003_orphan.sql")
	files["0003_fine.sql"] = &fstest.MapFile{Data: []byte(`CREATE TABLE fine (x INTEGER);`)}
	if err := migrate(context.Background(), db, fs.FS(files), time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Errorf("foreign keys %d after a run (%v), want 1", fk, err)
	}
}
