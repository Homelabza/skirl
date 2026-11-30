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
)

// Migration 0003 indexes what is stored and subscribes everyone with a read
// grant, counting what is stored as read.
func TestInboxMigrationBackfill(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "skirl.db")
	db, err := sql.Open("sqlite", sqliteDSN(path, "foreign_keys(1)"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sub, _ := fs.Sub(migrationFiles, "migrations")
	upTo := func(last string) fs.FS {
		m := fstest.MapFS{}
		entries, _ := fs.ReadDir(sub, ".")
		for _, e := range entries {
			if e.Name() <= last {
				b, _ := fs.ReadFile(sub, e.Name())
				m[e.Name()] = &fstest.MapFile{Data: b}
			}
		}
		return m
	}
	if err := migrate(ctx, db, upTo("0002_auth.sql"), 1); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, workspace_id, username, password_hash, role, created_at) VALUES (1, 1, 'ann', 'h', 'member', 1), (2, 1, 'bob', 'h', 'member', 1)`,
		`INSERT INTO topics (id, workspace_id, name, created_at) VALUES (1, 1, 'one', 1), (2, 1, 'two', 1)`,
		`INSERT INTO topic_access VALUES (1, 1, 1, 1), (2, 1, 0, 1), (1, 2, 1, 0)`,
		`INSERT INTO messages (seq, id, workspace_id, topic_id, time, expires, title, body, tags)
		 VALUES (5, 'aaaaaaaaaaaa', 1, 1, 1, 9999999999, 'Old title', 'old body', '["tagged","x"]'),
		        (7, 'bbbbbbbbbbbb', 1, 1, 1, 9999999999, '', 'second', '[]'),
		        (8, 'cccccccccccc', 1, 2, 1, 9999999999, '', 'other topic', '[]')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := migrate(ctx, db, sub, 2); err != nil {
		t.Fatal(err)
	}
	rows, err := db.QueryContext(ctx, `SELECT user_id, topic_id, read_through_seq FROM subscriptions ORDER BY user_id, topic_id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var u, tp, r int64
		_ = rows.Scan(&u, &tp, &r)
		got = append(got, fmt.Sprintf("%d/%d@%d", u, tp, r))
	}
	_ = rows.Close()
	if strings.Join(got, " ") != "1/1@7 2/1@7" {
		t.Fatalf("subscriptions %v; want ann and bob on topic one at seq 7 (ann's grant on two has no read)", got)
	}
	var seq int64
	if err := db.QueryRowContext(ctx, `SELECT rowid FROM messages_fts WHERE messages_fts MATCH 'tagged'`).Scan(&seq); err != nil || seq != 5 {
		t.Fatalf("stored message not indexed by tag: %d %v", seq, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT rowid FROM messages_fts WHERE messages_fts MATCH 'title'`).Scan(&seq); err != nil || seq != 5 {
		t.Fatalf("stored message not indexed by title: %d %v", seq, err)
	}
}
