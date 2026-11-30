// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// docs/specs/RC1.md, item 4: an upgrade from 1.0.0-test.14, the build the
// owner's server runs, with real data loses nothing. testdata/test14.db was
// made the way that server came to test.14 (testdata/test14-fill.mjs): the
// data dir of test12.db's making (born on test.11, filled on test.12), used
// on test.12 again, then on test.13 and test.14, each through its own API,
// so every table at schema 35 holds rows. What test.13 and test.14 added:
// tokens made in a sign-in, with a password through ntfy's account API and
// with the skirl command (0026), and older ones whose origin nobody
// recorded; devices' histories and their events, one device signed out of
// and back into on the same subscription (0028); the push keys replaced,
// one device moved to the new key and the rest still on the old one
// (0029); the senders of three topics, Wazuh's files reporting their
// release (0031); a topic an admin took from the member who ran it, an
// admin's Send on member's topics that 0032 gave and one given by hand,
// files kept with their topic (0032); the access epoch (0034); a failed
// delivery from test.13 without the push service's words and one from
// test.14 with them (0035). Its VAPID keys, the pair and the one it
// replaced, were replaced with FIXTURE-NOT-A-KEY and
// FIXTURE-PREVIOUS-NOT-A-KEY, and the data dir's path with /data.
//
// It is the net for every migration after 0035, as test12.db is for those
// after 0025, with the same rules: each must keep every row of every
// table, with every value of every column the table had, the settings (it
// may add some, never lose one), and the highest id each table handed out.
//
// Fixture values (none is a secret: they exist only in this fixture), as
// the run that made it printed them: every password fixture-password-not-real-1;
// the address http://127.0.0.1:22810; tokens legacy-cron
// tk_zs2tk70y3zfjq8481djwqgk79h1p4, scripts tk_gnyuu1r02vmkxcjwvlets8t8p9keq,
// nas tk_c7lkj8devyjymbruvxpenzi3ixmfz, ann-reader
// tk_g4e4nakqi96wokwj1ge5r5exh85ta, erin-ci tk_2nhfjiaf8f0isg73riuc4grcicy04,
// ha-reader tk_l5irf5hpv2mqjnvxdfiwimufvht05, "phone 📱"
// tk_sfbm4twfq6v9dmleqc24z05lmswv0, ntfy-android
// tk_fzs089pdaj521es6v9yqw1gpmrnyy, cron-cli
// tk_bzml9rannllat6yc4cykvobaohx3t.

// test14Changes is what a migration after 0035 changes on purpose in the
// rows test14.db holds, at most one entry per table, as test12Changes: an
// entry turns the table's rows before the upgrade into the rows the
// migration must leave, and its comment names the migration and says why.
// A table without an entry must come through unchanged.
var test14Changes = map[string]func(rows []string) []string{}

// test14Tables is every table at schema 35; the fixture holds rows in each.
var test14Tables = []string{"access_epoch", "attachment_topics", "attachments", "captured_bodies", "client_seen",
	"deleted_messages", "deliveries", "delivery_answers", "delivery_handlers", "device_events", "device_histories",
	"device_links", "device_push_keys", "device_sessions", "device_workers", "devices", "messages", "quiet_hours",
	"read_marks", "sequence_owners", "session_state", "sessions", "settings", "sign_in_prefs", "subscriptions",
	"templates", "token_origins", "tokens", "topic_access", "topic_captures", "topic_senders", "topics",
	"topics_taken_over", "users", "workspaces"}

func TestUpgradeFromTest14KeepsEveryRowAndID(t *testing.T) {
	ctx := context.Background()
	src, err := os.ReadFile("testdata/test14.db")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "skirl.db")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	db := rawOpen(t, path)
	var version int
	if err := db.QueryRow(`SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil || version != 35 {
		t.Fatalf("the fixture's schema: %d, %v; want 35 (1.0.0-test.14)", version, err)
	}
	if got := t12TablesOf(t, db); strings.Join(got, " ") != strings.Join(test14Tables, " ") {
		t.Fatalf("the fixture's tables:\n%v\nwant:\n%v", got, test14Tables)
	}
	if v, err := CheckSchema(ctx, db); err != nil || v != 35 {
		t.Fatalf("the fixture is not the schema test.14's migrations make: %d, %v", v, err)
	}
	columns := map[string][]string{}
	before := map[string][]string{}
	for _, tbl := range test14Tables {
		columns[tbl] = t12Columns(t, db, tbl)
		before[tbl] = t12Rows(t, db, tbl, columns[tbl])
		if len(before[tbl]) == 0 {
			t.Fatalf("the fixture has no rows in %s", tbl)
		}
	}
	highest := t12HighWater(t, db)
	_ = db.Close()

	backups := filepath.Join(t.TempDir(), "backups")
	s, err := OpenSQLiteWith(ctx, path, OpenOptions{BackupDir: backups, Version: "1.0.0-rc.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	for _, tbl := range test14Tables {
		got := t12Rows(t, s.reader, tbl, columns[tbl])
		want := before[tbl]
		if change, ok := test14Changes[tbl]; ok {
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
	after := t12HighWater(t, s.reader)
	for tbl, n := range highest {
		if after[tbl] < n {
			t.Errorf("%s would hand out id %d again: its highest is %d after the upgrade, %d before", tbl, after[tbl]+1, after[tbl], n)
		}
	}
	// A migration copies the database first; with none to run, nothing.
	copies, _ := filepath.Glob(filepath.Join(backups, "*.db"))
	if SchemaVersion() > 35 && len(copies) != 1 {
		t.Errorf("the copy before migrating: %v", copies)
	}

	var problems int
	if err := s.reader.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&problems); err != nil || problems != 0 {
		t.Fatalf("foreign key check: %d rows, %v", problems, err)
	}
	var ok string
	if err := s.reader.QueryRow(`PRAGMA integrity_check`).Scan(&ok); err != nil || ok != "ok" {
		t.Fatalf("integrity check: %q, %v", ok, err)
	}
	if v, err := CheckSchema(ctx, s.reader); err != nil || v != SchemaVersion() {
		t.Errorf("after the upgrade: schema %d, %v", v, err)
	}
	for word, want := range map[string]int{"volume": 1, "zebra": 0, "garage": 1} {
		var hits int
		if err := s.reader.QueryRow(`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH $1`, word).Scan(&hits); err != nil || hits != want {
			t.Errorf("search for %q after the upgrade: %d hits, %v; want %d", word, hits, err, want)
		}
	}

	// 0026 (SEC3 AUTH7): where each token was made; nothing for one made
	// before test.13.
	t12Check(t, s.reader, "the tokens' origins", `
		SELECT t.name || ' of ' || u.username || ': ' || COALESCE(o.made_by, 'not recorded')
		FROM tokens t JOIN users u ON u.id = t.user_id LEFT JOIN token_origins o ON o.token_id = t.id ORDER BY t.id`,
		"legacy-cron of owner: not recorded", // test.11
		"scripts of owner: not recorded",     // test.12
		"nas of ann: not recorded",
		"ann-reader of ann: not recorded",
		"erin-ci of erin: not recorded",
		"ha-reader of owner: session", // test.13, in a sign-in, with the password
		"phone 📱 of owner: session",
		"ntfy-android of ann: password", // ntfy's account API
		"cron-cli of erin: command",     // skirl token create
	)

	// 0028 and 0029 (SEC3 B6, DEV3): each device's history and its events,
	// and the push key it is on: the Mac moved to the new pair, the rest
	// are on the one it replaced; ann's laptop came back to its history.
	t12Check(t, s.reader, "the devices", `
		SELECT COALESCE(d.label, h.label) || ' of ' || u.username || ': device ' || COALESCE(d.id, 'gone') || ', '
			|| COALESCE(k.public_key, 'no key') || ', events ' || COALESCE((SELECT group_concat(kind
			|| CASE WHEN detail <> '' THEN ' (' || detail || ')' ELSE '' END, '; ') FROM (SELECT kind, detail
			FROM device_events e WHERE e.history_id = h.id ORDER BY e.id)), 'none')
		FROM device_histories h JOIN users u ON u.id = h.user_id LEFT JOIN device_links l ON l.history_id = h.id
		LEFT JOIN devices d ON d.id = l.device_id LEFT JOIN device_push_keys k ON k.device_id = d.id ORDER BY h.id`,
		"Dora laptop of dora: device 1, FIXTURE-PREVIOUS-NOT-A-KEY, events none", // test.11, tied to no sign-in
		"Ann phone of ann: device 3, FIXTURE-PREVIOUS-NOT-A-KEY, events none",
		"Desk of owner: device 4, FIXTURE-PREVIOUS-NOT-A-KEY, events none",
		"Erin tablet of erin: device 5, FIXTURE-PREVIOUS-NOT-A-KEY, events none",
		"Mac of owner: device 6, FIXTURE-NOT-A-KEY, events failed (push service refused: 400); confirmed (mx2eqcxs); new_subscription (new push key); build (mx2eqcxs)",
		"Skirl app on iPad of ann: device 7, FIXTURE-PREVIOUS-NOT-A-KEY, events confirmed (mx28juwo)",
		"Erin phone of erin: device 8, FIXTURE-PREVIOUS-NOT-A-KEY, events failed (push service refused: 400); confirmed (mx2eqcxs); build (mx2eqcxs)",
		"Dora desktop of dora: device 9, FIXTURE-PREVIOUS-NOT-A-KEY, events failed (push service refused: 400)",
		"Ann laptop of ann: device 11, FIXTURE-PREVIOUS-NOT-A-KEY, events returned; confirmed (mx28juwo)",
	)
	t12Check(t, s.reader, "the push keys", `SELECT key || '=' || value FROM settings WHERE key LIKE 'push.vapid_%' AND key <> 'push.vapid_rotated_at' ORDER BY key`,
		"push.vapid_previous_private=FIXTURE-PREVIOUS-NOT-A-KEY",
		"push.vapid_previous_public=FIXTURE-PREVIOUS-NOT-A-KEY",
		"push.vapid_private=FIXTURE-NOT-A-KEY",
		"push.vapid_public=FIXTURE-NOT-A-KEY",
	)

	// 0031 (SEC3 A3): what sends to each topic, and Wazuh's files' release.
	t12Check(t, s.reader, "the senders", `
		SELECT t.name || ': ' || s.template || ' ' || CASE WHEN s.files = '' THEN '(files not said)' ELSE s.files END
		FROM topic_senders s JOIN topics t ON t.id = s.topic_id ORDER BY t.name, s.template`,
		"alerts: grafana (files not said)",
		"siem: wazuh 1.0.0-test.13",
		"siem-old: wazuh (files not said)",
	)

	// 0032 (SEC3 AUTHZ): erin-lab taken from erin; the admin's Send there,
	// given by 0032 for what its token sent on test.12, and on ann-home,
	// given by hand after 40375; each file with its topic.
	t12Check(t, s.reader, "the topics members made", `
		SELECT t.name || ' by ' || c.username || COALESCE(', taken by ' || tb.username, '') || ': '
			|| COALESCE((SELECT group_concat(who, ', ') FROM (SELECT u.username || ' ' || CASE WHEN a.can_read THEN 'r' ELSE '' END
			|| CASE WHEN a.can_publish THEN 'w' ELSE '' END AS who FROM topic_access a JOIN users u ON u.id = a.user_id
			WHERE a.topic_id = t.id ORDER BY u.username)), 'nobody')
		FROM topics t JOIN users c ON c.id = t.created_by LEFT JOIN topics_taken_over k ON k.topic_id = t.id
		LEFT JOIN users tb ON tb.id = k.taken_by WHERE c.role <> 'admin' ORDER BY t.name`,
		"ann-home by ann: ann rw, owner w",
		"erin-lab by erin, taken by owner: owner w",
	)
	t12Check(t, s.reader, "the files' topics", `
		SELECT a.name || ': ' || COALESCE(t.name, 'no topic kept') FROM attachments a
		LEFT JOIN attachment_topics x ON x.file_id = a.id LEFT JOIN topics t ON t.id = x.topic_id ORDER BY a.created_at, a.name`,
		"rack.png: no topic kept", // test.12
		"report.pdf: no topic kept",
		"graph.png: alerts", // test.13
		"notes.txt: alerts", // test.14
	)

	// 0035 (T6): the push service's words, for the failure test.14 saw;
	// test.13's failures of the same device kept only the status.
	t12Check(t, s.reader, "the failed deliveries", `
		SELECT dv.label || ': ' || d.reason || COALESCE(' / ' || a.answer, '') FROM deliveries d
		JOIN devices dv ON dv.id = d.device_id LEFT JOIN delivery_answers a ON a.delivery_id = d.id
		WHERE d.status = 'failed' AND dv.label = 'Dora desktop' ORDER BY d.id`,
		"Dora desktop: push service refused: 400",
		"Dora desktop: push service refused: 400 / fixture: this push service refuses the subscription (stage 14)",
	)

	// 0034 (SEC3): the access epoch goes on from where it was.
	t12Check(t, s.reader, "the access epoch", `SELECT CAST(n AS TEXT) FROM access_epoch`, "6")

	// AUTH4 and AUTH2, as for test.12: setup stays closed, the proxies stay.
	if err := s.CreateFirstAdmin(ctx, &User{WorkspaceID: 1, Username: "mallory", PasswordHash: "x", CreatedAt: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("a first admin after the upgrade: %v; want ErrConflict", err)
	}
	t12Check(t, s.reader, "the proxy", `SELECT key || '=' || value FROM settings WHERE key IN ('proxy.enabled', 'proxy.trusted') ORDER BY key`,
		"proxy.enabled=true",
		"proxy.trusted=127.0.0.0/8,::1,172.18.0.5,172.18.0.0/16",
	)
}
