// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// Upgrading from every earlier schema keeps the data (docs/specs/R1.md,
// section 1). For each schema N below the newest, a database is built from
// the migration files themselves (not old binaries): after each migration J
// up to N, fill J writes what a server at that schema would hold, in that
// schema's columns. Then this binary opens it, copies it, migrates it to the
// newest schema, and check J reads each fill back through the store.

// upgradeData is what the fills wrote and the checks look for.
type upgradeData struct {
	ws, alerts, news, ann, bob int64
	seq                        map[string]int64 // message id → seq
	device                     int64
	laptop                     int64 // a device tied to a session (0020)
	now, exp                   int64
}

// Tokens of both forms: the older skl_ (before M6a) and the current tk_.
const (
	legacyToken  = "skl_" + "upgradeTestLegacyToken" + "000000000000000000000" // 43 after the prefix
	currentToken = "tk_" + "upgradetest" + "000000000000000000"                // 29 after the prefix
)

// hashToken is auth.HashToken (package auth imports store, so a test here
// cannot import it): the hex SHA-256 of the token.
func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

func execAll(t *testing.T, db *sql.DB, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%v\n%s", err, s)
		}
	}
}

func msgSQL(d *upgradeData, id, title, body, extraCols, extraVals string, prio int) string {
	return fmt.Sprintf(`INSERT INTO messages (id, workspace_id, topic_id, time, expires, title, body, priority, tags%s)
		VALUES ('%s', %d, %d, %d, %d, '%s', '%s', %d, '["warning","nas"]'%s)`,
		extraCols, id, d.ws, d.alerts, d.now, d.exp, title, body, prio, extraVals)
}

var upgradeFills = map[int]func(t *testing.T, db *sql.DB, d *upgradeData){
	1: func(t *testing.T, db *sql.DB, d *upgradeData) {
		if err := db.QueryRow(`SELECT id FROM workspaces WHERE name = 'default'`).Scan(&d.ws); err != nil {
			t.Fatal(err)
		}
		execAll(t, db,
			fmt.Sprintf(`INSERT INTO topics (workspace_id, name, display_name, visibility, retention_days, created_at) VALUES
				(%d, 'alerts', 'Alerts', 'private', 30, %d), (%d, 'news', 'News', 'public_read', 7, %d)`, d.ws, d.now, d.ws, d.now))
		_ = db.QueryRow(`SELECT id FROM topics WHERE name = 'alerts'`).Scan(&d.alerts)
		_ = db.QueryRow(`SELECT id FROM topics WHERE name = 'news'`).Scan(&d.news)
		execAll(t, db,
			msgSQL(d, "upgrademsg01", "Disk full", "nas01 at 91%", "", "", 5),
			msgSQL(d, "upgrademsg02", "Backup done", "14 VMs", "", "", 3),
			msgSQL(d, "upgrademsg03", "Notes", "**markdown**", ", markdown, click", ", 1, 'https://example.com/x'", 2),
			fmt.Sprintf(`INSERT INTO settings (workspace_id, key, value) VALUES
				(%d, 'push.vapid_public', 'BFakePublicKeyForTheUpgradeTest'), (%d, 'push.vapid_private', 'fake-private-key'),
				(%d, 'setup.base_url', 'https://notify.example.com')`, d.ws, d.ws, d.ws))
	},
	2: func(t *testing.T, db *sql.DB, d *upgradeData) {
		execAll(t, db,
			fmt.Sprintf(`INSERT INTO users (workspace_id, username, display_name, password_hash, role, can_create_topics, created_at) VALUES
				(%d, 'ann', 'Ann', '$argon2id$v=19$m=65536,t=3,p=4$ZmFrZXNhbHQ$ZmFrZWhhc2g', 'admin', 1, %d),
				(%d, 'bob', '', '$argon2id$v=19$m=65536,t=3,p=4$Ym9ic2FsdA$Ym9iaGFzaA', 'member', 0, %d)`, d.ws, d.now, d.ws, d.now))
		_ = db.QueryRow(`SELECT id FROM users WHERE username = 'ann'`).Scan(&d.ann)
		_ = db.QueryRow(`SELECT id FROM users WHERE username = 'bob'`).Scan(&d.bob)
		execAll(t, db,
			fmt.Sprintf(`INSERT INTO tokens (workspace_id, user_id, name, token_hash, display_prefix, scope_topic_id, can_read, can_publish, created_at) VALUES
				(%d, %d, 'old script', '%s', '%s', NULL, 1, 1, %d),
				(%d, %d, 'publish-alerts', '%s', 'tk_••••••••0000', %d, 0, 1, %d)`,
				d.ws, d.ann, hashToken(legacyToken), legacyToken[4:12], d.now, d.ws, d.ann, hashToken(currentToken), d.alerts, d.now),
			fmt.Sprintf(`INSERT INTO sessions (id_hash, user_id, created_at, last_seen_at, expires_at) VALUES ('%s', %d, %d, %d, %d)`,
				hashToken("upgrade-session"), d.ann, d.now, d.now, d.exp),
			fmt.Sprintf(`INSERT INTO topic_access (topic_id, user_id, can_read, can_publish) VALUES (%d, %d, 1, 0)`, d.alerts, d.bob),
			fmt.Sprintf(`UPDATE topics SET created_by = %d WHERE id = %d`, d.ann, d.alerts))
	},
	3: func(t *testing.T, db *sql.DB, d *upgradeData) {
		// Ann has read through the first message, and the third by a mark.
		execAll(t, db,
			fmt.Sprintf(`INSERT INTO subscriptions (user_id, topic_id, read_through_seq, created_at) VALUES (%d, %d, %d, %d)`,
				d.ann, d.alerts, d.seq["upgrademsg01"], d.now),
			fmt.Sprintf(`INSERT INTO read_marks (user_id, message_seq, read) VALUES (%d, %d, 1)`, d.ann, d.seq["upgrademsg03"]))
	},
	4: func(t *testing.T, db *sql.DB, d *upgradeData) {
		execAll(t, db,
			fmt.Sprintf(`INSERT INTO devices (workspace_id, user_id, label, platform, origin, push_endpoint, push_p256dh, push_auth, state, created_at, last_seen_at)
				VALUES (%d, %d, 'Ann''s phone', 'android', 'https://notify.example.com', 'https://push.example.invalid/ann-1', 'fake-p256dh', 'fake-auth', 'receiving', %d, %d)`,
				d.ws, d.ann, d.now, d.now))
		_ = db.QueryRow(`SELECT id FROM devices`).Scan(&d.device)
		execAll(t, db,
			fmt.Sprintf(`INSERT INTO deliveries (message_seq, device_id, status, attempts, created_at, sent_at, received_at) VALUES (%d, %d, 'received', 1, %d, %d, %d)`,
				d.seq["upgrademsg01"], d.device, d.now, d.now, d.now),
			fmt.Sprintf(`UPDATE subscriptions SET min_priority = 3 WHERE user_id = %d AND topic_id = %d`, d.ann, d.alerts))
	},
	5: func(t *testing.T, db *sql.DB, d *upgradeData) {
		execAll(t, db, fmt.Sprintf(`INSERT INTO client_seen (workspace_id, user_id, platform, installed, push, seen_at) VALUES (%d, %d, 'android', 1, 'on', %d)`, d.ws, d.ann, d.now))
	},
	6: func(t *testing.T, db *sql.DB, d *upgradeData) {
		execAll(t, db, fmt.Sprintf(`UPDATE users SET last_login_at = %d WHERE id = %d`, d.now, d.ann))
	},
	7: func(t *testing.T, db *sql.DB, d *upgradeData) {
		att := fmt.Sprintf(`{"name":"report.pdf","type":"application/pdf","size":1234,"expires":%d,"file":"upgradefile1","ext":"pdf"}`, d.exp)
		execAll(t, db,
			msgSQL(d, "upgrademsg04", "Report", "attached", ", attachment", ", '"+att+"'", 3),
			fmt.Sprintf(`INSERT INTO attachments (id, workspace_id, message_id, owner, user_id, name, type, size, expires, created_at)
				VALUES ('upgradefile1', %d, 'upgrademsg04', 'user:%d', %d, 'report.pdf', 'application/pdf', 1234, %d, %d)`, d.ws, d.ann, d.ann, d.exp, d.now))
	},
	8: func(t *testing.T, db *sql.DB, d *upgradeData) {
		execAll(t, db, strings.Replace(msgSQL(d, "upgrademsg05", "Later", "scheduled", ", scheduled", ", 1", 3),
			fmt.Sprintf("%d, %d,", d.now, d.exp), fmt.Sprintf("%d, %d,", d.now+3600, d.exp), 1))
	},
	9: func(t *testing.T, db *sql.DB, d *upgradeData) {
		execAll(t, db,
			msgSQL(d, "upgrademsg06", "Deploy", "started", ", sequence_id", ", 'deploy-1'", 3),
			msgSQL(d, "upgrademsg07", "Deploy", "finished", ", sequence_id", ", 'deploy-1'", 3))
	},
	10: func(t *testing.T, db *sql.DB, d *upgradeData) {
		execAll(t, db, fmt.Sprintf(`INSERT INTO quiet_hours (user_id, enabled, start_minute, end_minute, days, timezone, min_priority, updated_at)
			VALUES (%d, 1, 1320, 420, 127, 'Europe/Berlin', 5, %d)`, d.ann, d.now))
	},
	11: func(t *testing.T, db *sql.DB, d *upgradeData) {
		execAll(t, db, fmt.Sprintf(`INSERT INTO templates (workspace_id, name, title, message, updated_at, updated_by) VALUES (%d, 'backup', '{{.job}} finished', '{{.result}}', %d, %d)`, d.ws, d.now, d.ann),
			// Saved under auto and forgejo before T3 made those names the built-ins' (0015 renames them; auto-saved is taken).
			fmt.Sprintf(`INSERT INTO templates (workspace_id, name, title, message, priority, tags, click, sequence_id, actions, events, event, reply, updated_at, updated_by) VALUES
				(%d, 'auto', 'A {{.t}}', 'A {{.m}}', '4', 'a', 'https://example.com/a', 'a-{{.id}}', '[{"label":"Open","url":"https://example.com/a"}]', '[{"id":"up","label":"Up","default":true}]', '{{.e}}', 'ok', %d, %d),
				(%d, 'forgejo', 'F {{.t}}', NULL, NULL, NULL, NULL, NULL, '[]', '[]', NULL, 'empty', %d, NULL),
				(%d, 'auto-saved', 'S', 'S', NULL, NULL, NULL, NULL, '[]', '[]', NULL, '', %d, %d)`, d.ws, d.now-60, d.bob, d.ws, d.now-120, d.ws, d.now, d.ann))
	},
	12: func(t *testing.T, db *sql.DB, d *upgradeData) {
		execAll(t, db,
			fmt.Sprintf(`INSERT INTO topic_captures (topic_id, listen_until, started_by) VALUES (%d, %d, %d)`, d.alerts, d.now+900, d.ann),
			fmt.Sprintf(`INSERT INTO captured_bodies (topic_id, received_at, content_type, body) VALUES (%d, %d, 'application/json', CAST('{"job":"nightly"}' AS BLOB))`, d.alerts, d.now))
	},
	13: func(t *testing.T, db *sql.DB, d *upgradeData) {
		// A file Bob sent (deleting him keeps it: TestFilesOutliveTheirSenderAfterUpgrade).
		execAll(t, db,
			msgSQL(d, "upgrademsg08", "Bob sent", "a file", "", "", 3),
			fmt.Sprintf(`INSERT INTO attachments (id, workspace_id, message_id, owner, user_id, name, type, size, expires, created_at)
				VALUES ('upgradefile2', %d, 'upgrademsg08', 'u%d', %d, 'bob.txt', 'text/plain', 10, %d, %d)`, d.ws, d.bob, d.bob, d.exp, d.now))
	},
	14: fillIDsNeverReused,     // sqlite_upgrade_ids_test.go
	16: fillDeletedPositions,   // sqlite_replay_plan_test.go
	17: fillWorkerReports,      // sqlite_workers_test.go
	18: fillSequenceOwners,     // sqlite_sequence_owners_test.go
	20: fillSessionState,       // sqlite_sessions_test.go
	22: fillSearchIndexForgets, // data_remnants_test.go
	23: fillFileKeys,           // data_links_test.go
	24: fillSetupClosed,        // sqlite_setup_test.go
	25: fillProxyTrustedKept,   // sqlite_setup_test.go
	26: fillTokenOrigins,       // sqlite_setup_test.go
	28: fillDeviceHistory,      // sqlite_device_history_test.go
	29: fillPushKeys,           // sqlite_device_history_test.go
	31: fillTopicSenders,       // sqlite_topic_senders_test.go
	32: fillTopicRunners,       // sqlite_topic_runners_test.go
	34: fillAccessEpoch,        // access_epoch_test.go
	35: fillDeliveryAnswers,    // sqlite_delivery_answers_test.go
	36: fillRepeatGroups,       // sqlite_group_upgrade_test.go
	15: func(t *testing.T, db *sql.DB, d *upgradeData) {
		// An admin dismissed the note on Admin → Templates (fill 11's templates were renamed).
		execAll(t, db, fmt.Sprintf(`DELETE FROM settings WHERE workspace_id = %d AND key LIKE 'templates.renamed.%%'`, d.ws))
	},
}

var upgradeChecks = map[int]func(t *testing.T, s *SQLite, d *upgradeData){
	1: func(t *testing.T, s *SQLite, d *upgradeData) {
		ctx := context.Background()
		a, err := s.TopicByName(ctx, d.ws, "alerts")
		if err != nil || a.Visibility != "private" || a.DisplayName != "Alerts" {
			t.Errorf("alerts: %+v %v", a, err)
		}
		n, err := s.TopicByName(ctx, d.ws, "news")
		if err != nil || n.Visibility != "public_read" || n.RetentionDays != 7 {
			t.Errorf("news: %+v %v", n, err)
		}
		m, err := s.MessageByID(ctx, d.ws, "upgrademsg01", d.now)
		if err != nil || m.Title != "Disk full" || m.Body != "nas01 at 91%" || m.Priority != 5 || strings.Join(m.Tags, ",") != "warning,nas" {
			t.Errorf("message 1: %+v %v", m, err)
		}
		if m, err := s.MessageByID(ctx, d.ws, "upgrademsg03", d.now); err != nil || !m.Markdown || m.Click != "https://example.com/x" {
			t.Errorf("message 3: %+v %v", m, err)
		}
		push, err := s.Settings(ctx, d.ws, "push.")
		if err != nil || push["push.vapid_public"] != "BFakePublicKeyForTheUpgradeTest" || push["push.vapid_private"] != "fake-private-key" {
			t.Errorf("push keys: %v %v", push, err)
		}
		if set, _ := s.Settings(ctx, d.ws, "setup."); set["setup.base_url"] != "https://notify.example.com" {
			t.Errorf("settings: %v", set)
		}
	},
	2: func(t *testing.T, s *SQLite, d *upgradeData) {
		ctx := context.Background()
		ann, err := s.UserByName(ctx, d.ws, "ann")
		if err != nil || ann.Role != "admin" || !strings.HasPrefix(ann.PasswordHash, "$argon2id$") {
			t.Errorf("ann: %+v %v", ann, err)
		}
		if bob, err := s.UserByName(ctx, d.ws, "bob"); err != nil || bob.CanCreateTopics {
			t.Errorf("bob: %+v %v", bob, err)
		}
		if tok, u, err := s.TokenByHash(ctx, hashToken(legacyToken)); err != nil || u.ID != d.ann || !tok.CanRead || !tok.CanPublish {
			t.Errorf("skl_ token: %+v %v", tok, err)
		}
		tok, u, err := s.TokenByHash(ctx, hashToken(currentToken))
		if err != nil || u.ID != d.ann || tok.ScopeTopicID != d.alerts || tok.CanRead || !tok.CanPublish {
			t.Errorf("tk_ token: %+v %v", tok, err)
		}
		if _, u, err := s.SessionByHash(ctx, hashToken("upgrade-session")); err != nil || u.ID != d.ann {
			t.Errorf("session: %v", err)
		}
		if _, g, err := s.TopicForUser(ctx, d.ws, "alerts", d.bob); err != nil || !g.CanRead || g.CanPublish {
			t.Errorf("bob's grant: %+v %v", g, err)
		}
		// Migration 0003 subscribed everyone who could read a topic.
		subs, err := s.Subscriptions(ctx, d.ws, d.bob)
		if err != nil || len(subs) != 1 || subs[0].ID != d.alerts {
			t.Errorf("bob's subscriptions: %+v %v", subs, err)
		}
	},
	3: func(t *testing.T, s *SQLite, d *upgradeData) {
		ctx := context.Background()
		for id, want := range map[string]bool{"upgrademsg01": true, "upgrademsg02": false, "upgrademsg03": true} {
			m, err := s.MessageByID(ctx, d.ws, id, d.now)
			if err != nil {
				t.Fatal(err)
			}
			if read, err := s.IsRead(ctx, d.ann, m); err != nil || read != want {
				t.Errorf("%s read = %v, want %v (%v)", id, read, want, err)
			}
		}
		// The search index was filled with the messages already there.
		got, err := s.ListInbox(ctx, InboxQuery{UserID: d.ann, Topics: []InboxTopic{{ID: d.alerts, ReadThrough: d.seq["upgrademsg01"]}}, Search: []string{"disk"}, Limit: 10, Now: d.now})
		if err != nil || len(got) != 1 || got[0].ID != "upgrademsg01" {
			t.Errorf("search: %d results, %v", len(got), err)
		}
	},
	4: func(t *testing.T, s *SQLite, d *upgradeData) {
		ctx := context.Background()
		devs, err := s.ListDevices(ctx, d.ws, d.ann)
		if err != nil || len(devs) != 1 || devs[0].Endpoint != "https://push.example.invalid/ann-1" || devs[0].Label != "Ann's phone" {
			t.Errorf("devices: %+v %v", devs, err)
		}
		ds, err := s.DeliveriesForMessage(ctx, d.ann, d.seq["upgrademsg01"])
		if err != nil || len(ds) != 1 || ds[0].Status != "received" {
			t.Errorf("deliveries: %+v %v", ds, err)
		}
	},
	5: func(t *testing.T, s *SQLite, d *upgradeData) {
		var n int
		if err := s.reader.QueryRow(`SELECT count(*) FROM client_seen WHERE user_id = $1`, d.ann).Scan(&n); err != nil || n != 1 {
			t.Errorf("client_seen: %d %v", n, err)
		}
	},
	6: func(t *testing.T, s *SQLite, d *upgradeData) {
		if u, err := s.UserByName(context.Background(), d.ws, "ann"); err != nil || u.LastLoginAt != d.now {
			t.Errorf("last login: %d %v", u.LastLoginAt, err)
		}
	},
	7: func(t *testing.T, s *SQLite, d *upgradeData) {
		ctx := context.Background()
		if f, err := s.FileByID(ctx, d.ws, FileKey("upgradefile1"), d.now); err != nil || f.Name != "report.pdf" || f.Size != 1234 {
			t.Errorf("file: %+v %v", f, err)
		}
		if m, err := s.MessageByID(ctx, d.ws, "upgrademsg04", d.now); err != nil || m.Attachment == nil || m.Attachment.FileID != FileKey("upgradefile1") {
			t.Errorf("attachment: %+v %v", m, err)
		}
	},
	8: func(t *testing.T, s *SQLite, d *upgradeData) {
		ms, err := s.ScheduledInTopic(context.Background(), d.ws, d.alerts)
		if err != nil || len(ms) != 1 || ms[0].ID != "upgrademsg05" {
			t.Errorf("scheduled: %d %v", len(ms), err)
		}
	},
	9: func(t *testing.T, s *SQLite, d *upgradeData) {
		vs, err := s.SequenceVersions(context.Background(), d.alerts, "deploy-1", d.now)
		if err != nil || len(vs) != 2 {
			t.Errorf("sequence: %d versions, %v", len(vs), err)
		}
	},
	10: func(t *testing.T, s *SQLite, d *upgradeData) {
		q, err := s.QuietHours(context.Background(), d.ann)
		if err != nil || !q.Enabled || q.Start != 1320 || q.Timezone != "Europe/Berlin" {
			t.Errorf("quiet hours: %+v %v", q, err)
		}
	},
	11: func(t *testing.T, s *SQLite, d *upgradeData) {
		tp, err := s.TemplateByName(context.Background(), d.ws, "backup")
		if err != nil || tp.Title == nil || *tp.Title != "{{.job}} finished" || tp.UpdatedBy != "ann" {
			t.Errorf("template: %+v %v", tp, err)
		}
		checkAliasTemplatesRenamed(t, s, d) // migration 0015
	},
	12: func(t *testing.T, s *SQLite, d *upgradeData) {
		until, bodies, err := s.Capture(context.Background(), d.alerts)
		if err != nil || until != d.now+900 || len(bodies) != 1 || string(bodies[0].Body) != `{"job":"nightly"}` {
			t.Errorf("capture: %d %+v %v", until, bodies, err)
		}
	},
	13: func(t *testing.T, s *SQLite, d *upgradeData) {
		if f, err := s.FileByID(context.Background(), d.ws, FileKey("upgradefile2"), d.now); err != nil || f.UserID != d.bob || f.Name != "bob.txt" {
			t.Errorf("bob's file: %+v %v", f, err)
		}
	},
	14: checkIDsNeverReused,     // sqlite_upgrade_ids_test.go
	16: checkDeletedPositions,   // sqlite_replay_plan_test.go
	17: checkWorkerReports,      // sqlite_workers_test.go
	18: checkSequenceOwners,     // sqlite_sequence_owners_test.go
	20: checkSessionState,       // sqlite_sessions_test.go
	22: checkSearchIndexForgets, // data_remnants_test.go
	23: checkFileKeys,           // data_links_test.go
	24: checkSetupClosed,        // sqlite_setup_test.go
	25: checkProxyTrustedKept,   // sqlite_setup_test.go
	26: checkTokenOrigins,       // sqlite_setup_test.go
	28: checkDeviceHistory,      // sqlite_device_history_test.go
	29: checkPushKeys,           // sqlite_device_history_test.go
	31: checkTopicSenders,       // sqlite_topic_senders_test.go
	32: checkTopicRunners,       // sqlite_topic_runners_test.go
	34: checkAccessEpoch,        // access_epoch_test.go
	35: checkDeliveryAnswers,    // sqlite_delivery_answers_test.go
	36: checkRepeatGroups,       // sqlite_group_upgrade_test.go
	15: func(t *testing.T, s *SQLite, d *upgradeData) {
		if r, err := s.TemplateRenames(context.Background(), d.ws); err != nil || len(r) != 0 {
			t.Errorf("renames after dismissing: %+v %v", r, err)
		}
	},
}

// buildAtSchema makes a database at schema n from the migration files,
// filling it after each migration up to version n. Versions need not be
// contiguous: work in parallel may leave a number unused for a while.
func buildAtSchema(t *testing.T, path string, n int) *upgradeData {
	t.Helper()
	all, err := embeddedMigrations()
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", sqliteDSN(path, "journal_mode(WAL)", "foreign_keys(1)"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	now := time.Now().Unix()
	d := &upgradeData{seq: map[string]int64{}, now: now, exp: now + 30*86400}
	files := fstest.MapFS{}
	for _, m := range all {
		if m.version > n {
			break
		}
		files[m.name] = &fstest.MapFile{Data: []byte(m.sql)}
		if err := migrate(context.Background(), db, files, now); err != nil {
			t.Fatalf("schema %d: %v", m.version, err)
		}
		fill, ok := upgradeFills[m.version]
		if !ok {
			t.Fatalf("no fill for migration %s: add one, and its check", m.name)
		}
		fill(t, db, d)
		rows, err := db.Query(`SELECT id, seq FROM messages`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id string
			var seq int64
			_ = rows.Scan(&id, &seq)
			d.seq[id] = seq
		}
		_ = rows.Close()
	}
	return d
}

// Migration numbers may have gaps (numbers are handed out in blocks, and a
// block need not be used up), so the tests below count migrations, not
// versions.
func TestUpgradeFromEveryEarlierSchemaKeepsTheData(t *testing.T) {
	all, err := embeddedMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(upgradeFills) != len(all) || len(upgradeChecks) != len(all) {
		t.Fatalf("%d fills and %d checks for %d migrations: each migration needs both", len(upgradeFills), len(upgradeChecks), len(all))
	}
	for _, m := range all[:len(all)-1] {
		n := m.version
		t.Run(fmt.Sprintf("from schema %d", n), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "skirl.db")
			d := buildAtSchema(t, path, n)
			backups := filepath.Join(dir, "backups")
			s, err := OpenSQLiteWith(context.Background(), path, OpenOptions{BackupDir: backups, Version: "v1.0.0"})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			checkUpTo(t, s, d, n)
			// The copy taken before migrating is the old schema, sound.
			copies, _ := filepath.Glob(filepath.Join(backups, "skirl-before-v1.0.0-*.db"))
			if len(copies) != 1 {
				t.Fatalf("copies: %v", copies)
			}
			if v, err := InspectDatabase(context.Background(), copies[0]); err != nil || v != n {
				t.Errorf("copy: schema %d, %v; want %d", v, err, n)
			}
			if info, err := os.Stat(copies[0]); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("copy mode: %v %v", info.Mode(), err)
			}
		})
	}
}

// The newest migration is safe to run again on a database that has it, as
// internal/backup's TestPreMigrationCopyRestores runs it: a database at the
// newest schema, filled after every migration, forgets the newest and
// opens; everything every fill wrote is still there.
func TestNewestMigrationRunsTwice(t *testing.T) {
	head := SchemaVersion()
	path := filepath.Join(t.TempDir(), "skirl.db")
	d := buildAtSchema(t, path, head)
	db := rawOpen(t, path)
	execAll(t, db, fmt.Sprintf(`DELETE FROM schema_migrations WHERE version = %d`, head))
	_ = db.Close()
	s, err := OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatalf("migration %d again: %v", head, err)
	}
	defer func() { _ = s.Close() }()
	checkUpTo(t, s, d, head)
}

// checkUpTo runs the check of every migration up to version n.
func checkUpTo(t *testing.T, s *SQLite, d *upgradeData, n int) {
	t.Helper()
	for j := 1; j <= n; j++ {
		if check, ok := upgradeChecks[j]; ok {
			check(t, s, d)
		}
	}
}
