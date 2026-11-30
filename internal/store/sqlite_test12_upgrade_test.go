// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// docs/specs/SEC3.md, ground rules: an upgrade from 1.0.0-test.12 with real
// data loses nothing. testdata/test12.db was made the way the owner's server
// came to test.12 (testdata/test12-fill.mjs): born on test.11 (a device no
// sign-in owns, sessions from before test.12, a sequence whose sender
// nobody recorded, proxy mode as test.11's "Trust this proxy" set it), then
// filled through test.12's own API, so that every table at schema 25 holds
// rows: sessions of each kind, "Lock after" for the server and for a
// person, sequences owned by a person, a full-rights token, a publish-only
// token and nobody, another sender's update and clear in sequences of their
// own, devices tied to their sessions and one gone with the session that
// set it up, a worker's build and a failed step, a scheduled message from a
// publish-only token, files kept by key, a deleted message, and the trusted
// proxies as Diagnostics' "Trust only this proxy" leaves them. Its VAPID
// keys were replaced with FIXTURE-NOT-A-KEY.
//
// It is the net for every migration after 0025. Each must keep every row of
// every table, with every value of every column the table had (a column it
// adds is not a change), the settings (it may add some, never lose one),
// and the highest id each table handed out (0014: no id is handed out
// again).

// test12Changes is what a migration after 0025 changes on purpose in the
// rows test12.db holds, at most one entry per table. An entry turns the
// table's rows before the upgrade (t12Rows's form: the columns the table had
// at schema 25, a column since dropped as "<name>=<gone>", a table since
// dropped as no rows) into the rows the migration must leave; the comment
// above it names the migration and says why. A table without an entry must
// come through unchanged, and nothing else in this test is relaxed by one.
// If a check further down reads that table, its expectation changes beside
// it, with the same migration named. For example:
//
//	// 00NN (A2): a device that answered keeps "receiving".
//	"devices": func(rows []string) []string {
//		for i, r := range rows {
//			rows[i] = strings.Replace(r, "state=waiting", "state=receiving", 1)
//		}
//		return rows
//	},
var test12Changes = map[string]func(rows []string) []string{}

// test12Tables is every table at schema 25; the fixture holds rows in each.
var test12Tables = []string{"attachments", "captured_bodies", "client_seen", "deleted_messages", "deliveries",
	"delivery_handlers", "device_sessions", "device_workers", "devices", "messages", "quiet_hours", "read_marks",
	"sequence_owners", "session_state", "sessions", "settings", "sign_in_prefs", "subscriptions", "templates",
	"tokens", "topic_access", "topic_captures", "topics", "users", "workspaces"}

func TestUpgradeFromTest12KeepsEveryRowAndID(t *testing.T) {
	ctx := context.Background()
	src, err := os.ReadFile("testdata/test12.db")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "skirl.db")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	db := rawOpen(t, path)
	var version int
	if err := db.QueryRow(`SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil || version != 25 {
		t.Fatalf("the fixture's schema: %d, %v; want 25 (1.0.0-test.12)", version, err)
	}
	if got := t12TablesOf(t, db); strings.Join(got, " ") != strings.Join(test12Tables, " ") {
		t.Fatalf("the fixture's tables:\n%v\nwant:\n%v", got, test12Tables)
	}
	columns := map[string][]string{}
	before := map[string][]string{}
	for _, tbl := range test12Tables {
		columns[tbl] = t12Columns(t, db, tbl)
		before[tbl] = t12Rows(t, db, tbl, columns[tbl])
		if len(before[tbl]) == 0 {
			t.Fatalf("the fixture has no rows in %s", tbl)
		}
	}
	highest := t12HighWater(t, db)
	_ = db.Close()

	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	for _, tbl := range test12Tables {
		got := t12Rows(t, s.reader, tbl, columns[tbl])
		want := before[tbl]
		if change, ok := test12Changes[tbl]; ok {
			want = change(append([]string(nil), want...))
			sort.Strings(want)
		}
		if tbl == "settings" {
			for _, r := range want {
				if !contains(got, r) {
					t.Errorf("settings lost or changed %q", r)
				}
			}
			continue
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s changed in the upgrade:\nwant:\n%s\nafter:\n%s", tbl, strings.Join(want, "\n"), strings.Join(got, "\n"))
		}
	}
	// No id is handed out again: carl, ann's laptop, the scratch topic and
	// the deleted message had the highest ids of their tables.
	after := t12HighWater(t, s.reader)
	for tbl, n := range highest {
		if after[tbl] < n {
			t.Errorf("%s would hand out id %d again: its highest is %d after the upgrade, %d before", tbl, after[tbl]+1, after[tbl], n)
		}
	}

	var problems int
	if err := s.reader.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&problems); err != nil || problems != 0 {
		t.Fatalf("foreign key check: %d rows, %v", problems, err)
	}
	var ok string
	if err := s.reader.QueryRow(`PRAGMA integrity_check`).Scan(&ok); err != nil || ok != "ok" {
		t.Fatalf("integrity check: %q, %v", ok, err)
	}

	// DATA1: the search finds what it found, and not the deleted message.
	for word, want := range map[string]int{"volume": 1, "zebra": 0} {
		var hits int
		if err := s.reader.QueryRow(`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH $1`, word).Scan(&hits); err != nil || hits != want {
			t.Errorf("search for %q after the upgrade: %d hits, %v; want %d", word, hits, err, want)
		}
	}

	// AUTHZ2: every sequence keeps its owner, and the owner its kind.
	t12Check(t, s.reader, "the owners of the messages' sequences", `
		SELECT m.body || ': ' || so.kind || CASE so.kind
			WHEN 'token' THEN ' ' || COALESCE(tk.name, '(gone)') || ' of ' || COALESCE(u.username, '(gone)')
			WHEN 'user' THEN ' ' || COALESCE(u.username, '(gone)') ELSE '' END
			|| CASE WHEN m.sequence_id GLOB '*-????????????' THEN ' (' || m.sequence_id || ')' ELSE '' END
		FROM messages m
		JOIN sequence_owners so ON so.topic_id = m.topic_id AND so.sequence_id = CASE WHEN m.sequence_id = '' THEN m.id ELSE m.sequence_id END
		LEFT JOIN tokens tk ON tk.id = so.token_id AND so.token_id <> 0
		LEFT JOIN users u ON u.id = so.user_id AND so.user_id <> 0
		WHERE m.event = 'message' ORDER BY m.seq`,
		// Sent on test.11: nobody recorded the sender (0018).
		"Old backup done: unknown",
		// A publish-only token.
		"Volume 2 is at 98%.: token scripts of owner",
		// A token with full rights (read and publish), its update, a
		// sequence ann cleared, and one erin's clear took nothing of.
		"Backup started: token nas of ann",
		"Backup finished: token nas of ann",
		"Job 7 running: token nas of ann",
		"Job 8 running: token nas of ann",
		// A person, with the password.
		"Checked by hand: user ann",
		// A token with full rights, whose person was since deleted.
		"Carl job queued: token (gone) of (gone)",
		// erin under ann's sequence id: a sequence of its own.
		"Backup checked by CI: token erin-ci of erin (nightly-3ob6hnj6zrtu)",
		// A person, signed in.
		"Restore test passed: user owner",
		// Nobody, on a public topic, and nobody's update.
		"Public note: anonymous",
		"Public note, corrected: anonymous",
		// The publish-only token again: a message, a scheduled one, a
		// captured body.
		"Snapshot ok: token scripts of owner",
		"Later: token scripts of owner",
		`{"status":"ok","host":"nas"}: token scripts of owner`,
		// The files: ann's, and carl's.
		"You received a file: rack.png: token nas of ann",
		"You received a file: report.pdf: token (gone) of (gone)",
	)
	t12Check(t, s.reader, "the sequences with no message left", `
		SELECT so.sequence_id || ': ' || so.kind || CASE so.kind WHEN 'token' THEN ' ' || COALESCE(tk.name, '(gone)') ELSE '' END
		FROM sequence_owners so LEFT JOIN tokens tk ON tk.id = so.token_id AND so.token_id <> 0
		WHERE NOT EXISTS (SELECT 1 FROM messages m WHERE m.topic_id = so.topic_id AND m.event = 'message'
			AND so.sequence_id = CASE WHEN m.sequence_id = '' THEN m.id ELSE m.sequence_id END)
		ORDER BY so.sequence_id`,
		"3UBFPBwaHIVL: user",               // the deleted message's (zebra)
		"job8-wenyyvdgu5fy: token erin-ci", // erin's clear under ann's id: a sequence of its own
	)

	// DEV1: each device and the sign-in it lives with; ann's laptop went
	// with the session she signed out of. And each session with its kind.
	t12Check(t, s.reader, "the devices", `
		SELECT d.label || ' of ' || u.username || ': ' || CASE WHEN ds.device_id IS NULL THEN 'no sign-in'
			WHEN s.id_hash IS NULL THEN 'a session that is gone' ELSE COALESCE(st.kind, 'a session from before test.12') END
		FROM devices d JOIN users u ON u.id = d.user_id
		LEFT JOIN device_sessions ds ON ds.device_id = d.id LEFT JOIN sessions s ON s.id_hash = ds.session_hash
		LEFT JOIN session_state st ON st.id_hash = ds.session_hash ORDER BY d.id`,
		"Dora laptop of dora: no sign-in", // registered on test.11
		"Ann phone of ann: installed",
		"Desk of owner: browser",
		"Erin tablet of erin: browser",
	)
	t12Check(t, s.reader, "the sessions", `
		SELECT u.username || ': ' || COALESCE(st.kind, 'from before test.12')
		FROM sessions s JOIN users u ON u.id = s.user_id LEFT JOIN session_state st ON st.id_hash = s.id_hash
		ORDER BY s.created_at, u.id, COALESCE(st.kind, '')`,
		"owner: from before test.12", // the setup wizard's, on test.11
		"owner: installed",           // made on test.11, used since by the installed app
		"dora: from before test.12",
		"owner: browser",
		"ann: installed",
		"bob: shared", // "This is a shared computer"
		"erin: browser",
	)

	// Lock after inactivity: the server's 8 hours, and ann's own hour.
	t12Check(t, s.reader, "lock after", `
		SELECT 'server: ' || value FROM settings WHERE key = 'signin.lock_after'
		UNION ALL SELECT u.username || ': ' || p.lock_after FROM sign_in_prefs p JOIN users u ON u.id = p.user_id
		ORDER BY 1`,
		"ann: 3600",
		"server: 28800",
	)

	// AUTH4: setup stays closed for good.
	t12Check(t, s.reader, "setup", `SELECT key FROM settings WHERE key = 'setup.closed_at'`, "setup.closed_at")
	if err := s.CreateFirstAdmin(ctx, &User{WorkspaceID: 1, Username: "mallory", PasswordHash: "x", CreatedAt: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("a first admin after the upgrade: %v; want ErrConflict", err)
	}

	// AUTH2: the trusted proxies stay as "Trust only this proxy" left them.
	t12Check(t, s.reader, "the proxy", `SELECT key || '=' || value FROM settings WHERE key IN ('proxy.enabled', 'proxy.trusted') ORDER BY key`,
		"proxy.enabled=true",
		"proxy.trusted=127.0.0.0/8,::1,172.18.0.5,172.18.0.0/16",
	)
}

// t12Check compares a query's rows, one text column, with want, in order.
func t12Check(t *testing.T, db *sql.DB, what, query string, want ...string) {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Errorf("%s: %v", what, err)
		return
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Errorf("%s: %v", what, err)
			return
		}
		got = append(got, v)
	}
	if err := rows.Err(); err != nil {
		t.Errorf("%s: %v", what, err)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s after the upgrade:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// t12TablesOf lists the tables tableRows reads, sorted.
func t12TablesOf(t *testing.T, db *sql.DB) []string {
	t.Helper()
	return t12Strings(t, db, `SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'messages_fts%' AND name <> 'schema_migrations' ORDER BY name`)
}

// t12Columns lists a table's columns, in order (none: no such table).
func t12Columns(t *testing.T, db *sql.DB, tbl string) []string {
	t.Helper()
	return t12Strings(t, db, `SELECT name FROM pragma_table_info($1) ORDER BY cid`, tbl)
}

func t12Strings(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// t12Rows is every row of tbl as tableRows writes it ("column=value" pairs,
// sorted, then the rows sorted), for cols only: the columns the table had
// before the upgrade, so a column a migration adds is not a change. A
// column that is gone is "<name>=<gone>" in every row; a table that is
// gone has no rows.
func t12Rows(t *testing.T, db *sql.DB, tbl string, cols []string) []string {
	t.Helper()
	have := map[string]bool{}
	for _, c := range t12Columns(t, db, tbl) {
		have[c] = true
	}
	if len(have) == 0 {
		return nil
	}
	var read []string
	for _, c := range cols {
		if have[c] {
			read = append(read, `"`+c+`"`)
		}
	}
	if len(read) == 0 {
		read = []string{"NULL"}
	}
	rows, err := db.Query(`SELECT ` + strings.Join(read, ", ") + ` FROM "` + tbl + `"`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		vals := make([]any, len(read))
		ptrs := make([]any, len(read))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		pairs := make([]string, 0, len(cols))
		i := 0
		for _, c := range cols {
			if !have[c] {
				pairs = append(pairs, c+"=<gone>")
				continue
			}
			v := vals[i]
			i++
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			pairs = append(pairs, fmt.Sprintf("%s=%v", c, v))
		}
		sort.Strings(pairs)
		out = append(out, strings.Join(pairs, " | "))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// t12HighWater is the highest id each AUTOINCREMENT table has handed out.
func t12HighWater(t *testing.T, db *sql.DB) map[string]int64 {
	t.Helper()
	rows, err := db.Query(`SELECT name, seq FROM sqlite_sequence`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var n string
		var v int64
		if err := rows.Scan(&n, &v); err != nil {
			t.Fatal(err)
		}
		out[n] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
