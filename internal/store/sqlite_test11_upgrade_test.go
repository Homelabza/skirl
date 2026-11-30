// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// docs/specs/SEC2.md, acceptance: an upgrade from 1.0.0-test.11 with real
// data loses nothing. testdata/test11.db was made by a test.11 server
// through its own API (testdata/test11-fill.mjs): people, topics, grants,
// tokens, sessions, devices, browser reports, subscriptions with a mute and
// a minimum priority, quiet hours, messages (a sequence with an update and
// a clear), read state, a scheduled message, a capture, a test
// notification, deliveries, a file whose sender was then deleted, a deleted
// topic, and proxy mode turned on the way test.11's "Trust this proxy" did
// it (the old default list: every private network, plus the proxy). Its
// VAPID keys were replaced with FIXTURE-NOT-A-KEY.
//
// What the SEC2 migrations change on purpose, and nothing else:
//   - files are kept by their key, not their link (0023, DATA4);
//   - settings gain rows (setup closed for good: 0024), never lose one, and
//     the trusted proxies stay as the install had them (AUTH2);
//   - new tables: the owners of the sequences (0018, every old one
//     "unknown"), session kinds and last use (0020);
//   - the search index is rebuilt (0022, DATA1) and still finds every
//     message.
func TestUpgradeFromTest11KeepsEveryRowAndID(t *testing.T) {
	ctx := context.Background()
	src, err := os.ReadFile("testdata/test11.db")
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

	files := fileIDs(before["attachments"])
	if len(files) == 0 {
		t.Fatal("the fixture has no file")
	}
	for tbl, rows := range before {
		got := after[tbl]
		if tbl == "attachments" || tbl == "messages" {
			rows = keyedRows(rows, files)
		}
		switch tbl {
		case "settings":
			for _, r := range rows {
				if !contains(got, r) {
					t.Errorf("settings lost or changed %q", r)
				}
			}
		default:
			if strings.Join(got, "\n") != strings.Join(rows, "\n") {
				t.Errorf("%s changed in the upgrade:\nbefore:\n%s\nafter:\n%s", tbl, strings.Join(rows, "\n"), strings.Join(got, "\n"))
			}
		}
	}

	// AUTH2: the install keeps the proxies it trusted; Diagnostics warns.
	var trusted string
	if err := s.reader.QueryRow(`SELECT value FROM settings WHERE key = 'proxy.trusted'`).Scan(&trusted); err != nil ||
		trusted != "127.0.0.0/8,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7,172.18.0.5" {
		t.Errorf("proxy.trusted after the upgrade: %q, %v", trusted, err)
	}
	// AUTH4: people exist, so setup is closed for good.
	var closed int
	if err := s.reader.QueryRow(`SELECT count(*) FROM settings WHERE key = 'setup.closed_at'`).Scan(&closed); err != nil || closed != 1 {
		t.Errorf("setup.closed_at after the upgrade: %d rows, %v", closed, err)
	}
	// AUTHZ2: the sequences sent before the upgrade have no known sender.
	var known, unknown int
	if err := s.reader.QueryRow(`SELECT count(*) FILTER (WHERE kind != 'unknown'), count(*) FILTER (WHERE kind = 'unknown')
		FROM sequence_owners`).Scan(&known, &unknown); err != nil || known != 0 || unknown == 0 {
		t.Errorf("sequence owners after the upgrade: %d known, %d unknown, %v", known, unknown, err)
	}
	var nightly string
	if err := s.reader.QueryRow(`SELECT kind FROM sequence_owners WHERE sequence_id = 'nightly'`).Scan(&nightly); err != nil || nightly != "unknown" {
		t.Errorf("the nightly sequence's owner: %q, %v", nightly, err)
	}

	var problems int
	if err := s.reader.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&problems); err != nil || problems != 0 {
		t.Fatalf("foreign key check: %d rows, %v", problems, err)
	}
	var ok string
	if err := s.reader.QueryRow(`PRAGMA integrity_check`).Scan(&ok); err != nil || ok != "ok" {
		t.Fatalf("integrity check: %q, %v", ok, err)
	}
	// DATA1: the rebuilt index finds what the old one did.
	var hits int
	if err := s.reader.QueryRow(`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH 'volume'`).Scan(&hits); err != nil || hits != 1 {
		t.Fatalf("search after the upgrade: %d hits, %v", hits, err)
	}
}
