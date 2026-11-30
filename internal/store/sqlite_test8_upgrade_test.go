// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// docs/specs/T4.md, acceptance: a database made by 1.0.0-test.8, with
// real data in every table, upgrades with nothing lost and every id
// unchanged. testdata/test8.db was made by the servers themselves, through
// their API (testdata/test8-fill.mjs): test.7 saved the templates auto and
// forgejo (test.8 refuses those names), then test.8 migrated it and added
// people, topics, grants, tokens, sessions, devices, browser reports,
// subscriptions with a mute and a minimum priority, quiet hours, messages
// (a sequence with an update and a clear), read state, a scheduled
// message, a capture, a test notification, deliveries and a file. Then it
// deleted the person who sent the file (carl, the highest user id) and a
// topic (the highest topic id, with the highest message). Its VAPID keys
// were replaced with FIXTURE-NOT-A-KEY.

// tableRows is every row of every table, each as "column=value" pairs in
// column-name order, sorted: what an upgrade must keep.
func tableRows(t *testing.T, db *sql.DB) map[string][]string {
	t.Helper()
	names, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'messages_fts%' AND name <> 'schema_migrations'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for names.Next() {
		var n string
		if err := names.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	_ = names.Close()
	out := map[string][]string{}
	for _, tbl := range tables {
		rows, err := db.Query(`SELECT * FROM ` + tbl)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			pairs := make([]string, len(cols))
			for i, c := range cols {
				v := vals[i]
				if b, ok := v.([]byte); ok {
					v = string(b)
				}
				pairs[i] = fmt.Sprintf("%s=%v", c, v)
			}
			sort.Strings(pairs)
			out[tbl] = append(out[tbl], strings.Join(pairs, " | "))
		}
		_ = rows.Close()
		sort.Strings(out[tbl])
	}
	return out
}

func rawOpen(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", sqliteDSN(path, "busy_timeout(5000)", "foreign_keys(1)"))
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestUpgradeFromTest8KeepsEveryRowAndID(t *testing.T) {
	ctx := context.Background()
	src, err := os.ReadFile("testdata/test8.db")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "skirl.db")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	db := rawOpen(t, path)
	before := tableRows(t, db)
	_ = db.Close()
	for _, tbl := range []string{"workspaces", "users", "sessions", "tokens", "topics", "topic_access", "subscriptions",
		"read_marks", "messages", "devices", "deliveries", "client_seen", "quiet_hours", "attachments", "templates",
		"topic_captures", "captured_bodies", "settings"} {
		if len(before[tbl]) == 0 {
			t.Fatalf("the fixture has no rows in %s", tbl)
		}
	}

	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	after := tableRows(t, s.reader)

	// Item 4: the templates saved as auto and forgejo are renamed, with
	// every other part kept; settings may gain the notice saying so.
	renamed := map[string]string{"name=auto ": "name=auto-saved ", "name=forgejo ": "name=forgejo-saved "}
	// Migration 0023: files are kept by their key, not their id.
	files := fileIDs(before["attachments"])
	for tbl, rows := range before {
		got := after[tbl]
		if tbl == "attachments" || tbl == "messages" {
			rows = keyedRows(rows, files)
		}
		switch tbl {
		case "templates":
			want := make([]string, len(rows))
			for i, r := range rows {
				want[i] = r
				for from, to := range renamed {
					want[i] = strings.Replace(want[i], from, to, 1)
				}
			}
			sort.Strings(want)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("templates after the upgrade:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		case "settings":
			for _, r := range rows {
				if !contains(got, r) {
					t.Errorf("settings lost %q", r)
				}
			}
		default:
			if strings.Join(got, "\n") != strings.Join(rows, "\n") {
				t.Errorf("%s changed in the upgrade:\nbefore:\n%s\nafter:\n%s", tbl, strings.Join(rows, "\n"), strings.Join(got, "\n"))
			}
		}
	}
	for tbl := range after {
		if _, ok := before[tbl]; !ok && len(after[tbl]) > 0 {
			t.Logf("new table %s with %d rows", tbl, len(after[tbl]))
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
	// The search index still finds the messages it had.
	var hits int
	if err := s.reader.QueryRow(`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH 'volume'`).Scan(&hits); err != nil || hits != 1 {
		t.Fatalf("search after the upgrade: %d hits, %v", hits, err)
	}

	// Item 1: carl (user 4) was deleted before the upgrade and left
	// deleted:u4 on his file; the next person is not 4.
	now := time.Now().Unix()
	u := &User{WorkspaceID: 1, Username: "dora", PasswordHash: "x", Role: RoleMember, CreatedAt: now}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if u.ID <= 4 {
		t.Errorf("the next person got id %d; 4 was carl's", u.ID)
	}
	topic, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: 1, Name: "after", Visibility: "private", RetentionDays: 30, CreatedAt: now}, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	m := &Message{ID: "afterupgrade1", WorkspaceID: 1, TopicID: topic.ID, Time: now, Expires: now + 3600, Body: "after"}
	if err := s.InsertMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	if m.Seq <= 10 {
		t.Errorf("the next message got seq %d, at or below the newest kept (10)", m.Seq)
	}
	// Deleting the newest person and adding another never hands the id back.
	if err := s.DeleteUser(ctx, 1, u.ID); err != nil {
		t.Fatal(err)
	}
	u2 := &User{WorkspaceID: 1, Username: "eve", PasswordHash: "x", Role: RoleMember, CreatedAt: now}
	if err := s.CreateUser(ctx, u2); err != nil {
		t.Fatal(err)
	}
	if u2.ID <= u.ID {
		t.Errorf("after deleting %d, the next person got %d", u.ID, u2.ID)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
