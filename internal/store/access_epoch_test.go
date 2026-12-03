// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The access epoch (migration 0034; SEC3, AUTHZ4): every change that may
// take access away raises it, in the same transaction, whoever makes it;
// nothing that happens on every request does.

type epochWorld struct {
	s                      *SQLite
	ws                     int64
	ann, bob, cat          User // a member, an admin, a second admin
	topic, other           Topic
	annToken, annToken2    Token
	annSession, bobSession string
}

func newEpochWorld(t *testing.T, s *SQLite) epochWorld {
	t.Helper()
	ctx := context.Background()
	ws, err := s.DefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w := epochWorld{s: s, ws: ws.ID}
	w.ann = newUser(t, s, ws.ID, "ann", RoleMember)
	w.bob = newUser(t, s, ws.ID, "bob", RoleAdmin)
	w.cat = newUser(t, s, ws.ID, "cat", RoleAdmin)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w.topic, _, err = s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "alerts", Visibility: VisibilityPublic, RetentionDays: 30, CreatedAt: 10}, w.bob.ID)
	must(err)
	w.other, _, err = s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "other", Visibility: VisibilityPrivate, RetentionDays: 30, CreatedAt: 10}, w.bob.ID)
	must(err)
	must(s.SetGrant(ctx, w.topic.ID, w.ann.ID, Grant{CanRead: true, CanPublish: true}))
	must(s.SetGrant(ctx, w.other.ID, w.ann.ID, Grant{CanRead: true}))
	for i, tk := range []*Token{&w.annToken, &w.annToken2} {
		*tk = Token{WorkspaceID: ws.ID, UserID: w.ann.ID, Name: "t", Hash: fmt.Sprintf("hash-%d", i), DisplayPrefix: "p",
			CanRead: true, CanPublish: true, CreatedAt: 10, ExpiresAt: 1 << 40}
		must(s.CreateToken(ctx, tk, 100))
	}
	w.annSession, w.bobSession = "session-ann", "session-bob"
	must(s.CreateSession(ctx, Session{IDHash: w.annSession, UserID: w.ann.ID, CreatedAt: 10, LastSeenAt: 10, ExpiresAt: 1 << 40, Kind: SessionBrowser, LastActiveAt: 10}))
	must(s.CreateSession(ctx, Session{IDHash: w.bobSession, UserID: w.bob.ID, CreatedAt: 10, LastSeenAt: 10, ExpiresAt: 1 << 40}))
	return w
}

func epoch(t *testing.T, s *SQLite) int64 {
	t.Helper()
	n, err := s.AccessEpoch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Every way access is taken away raises the epoch: through the store's
// methods, and so through the API and the skirl commands alike.
func TestAccessEpochMovesWhenAccessIsTakenAway(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name string
		do   func(w epochWorld) error
	}{
		{"person disabled", func(w epochWorld) error {
			_, err := w.s.UpdateUser(ctx, w.ws, w.ann.ID, UserChange{DisabledAt: ptr(int64(20))})
			return err
		}},
		{"password changed", func(w epochWorld) error {
			_, err := w.s.UpdateUser(ctx, w.ws, w.ann.ID, UserChange{PasswordHash: ptr("h-new")})
			return err
		}},
		{"admin made a member", func(w epochWorld) error {
			_, err := w.s.UpdateUser(ctx, w.ws, w.cat.ID, UserChange{Role: ptr(RoleMember)})
			return err
		}},
		{"topic creation taken away", func(w epochWorld) error {
			_, err := w.s.UpdateUser(ctx, w.ws, w.ann.ID, UserChange{CanCreateTopics: ptr(false)})
			return err
		}},
		{"person deleted", func(w epochWorld) error { return w.s.DeleteUser(ctx, w.ws, w.ann.ID) }},
		{"signed out", func(w epochWorld) error { return w.s.DeleteSession(ctx, w.annSession) }},
		{"signed out everywhere", func(w epochWorld) error { return w.s.DeleteUserSessions(ctx, w.ann.ID, "") }},
		{"sessions past their end pruned", func(w epochWorld) error {
			_, err := w.s.DeleteExpiredSessions(ctx, 1<<41)
			return err
		}},
		{"a session from before test.12 is a shared computer: an earlier end", func(w epochWorld) error {
			_, err := w.s.ClassifySession(ctx, w.bobSession, SessionShared, 20, 100)
			return err
		}},
		{"a session given a new id (unlock)", func(w epochWorld) error {
			return w.s.RotateSession(ctx, w.annSession, "session-ann-2", 20)
		}},
		{"token revoked", func(w epochWorld) error { return w.s.RevokeToken(ctx, w.ws, w.annToken.ID, 20) }},
		{"token rotated", func(w epochWorld) error {
			nt := Token{WorkspaceID: w.ws, UserID: w.ann.ID, Name: "t", Hash: "hash-rotated", DisplayPrefix: "p", CanRead: true, CanPublish: true, CreatedAt: 20}
			return w.s.RotateToken(ctx, w.ws, w.annToken.ID, &nt)
		}},
		{"token given an earlier end", func(w epochWorld) error {
			_, err := w.s.UpdateToken(ctx, w.ws, w.annToken.ID, TokenChange{ExpiresAt: ptr(int64(20))})
			return err
		}},
		{"token deleted (as with its topic or its person)", func(w epochWorld) error {
			_, err := w.s.writer.Exec(`DELETE FROM tokens WHERE id = $1`, w.annToken2.ID)
			return err
		}},
		{"token limited to a topic", func(w epochWorld) error {
			_, err := w.s.writer.Exec(`UPDATE tokens SET scope_topic_id = $1 WHERE id = $2`, w.other.ID, w.annToken2.ID)
			return err
		}},
		{"token made read-only", func(w epochWorld) error {
			_, err := w.s.writer.Exec(`UPDATE tokens SET can_publish = 0 WHERE id = $1`, w.annToken2.ID)
			return err
		}},
		{"grant removed", func(w epochWorld) error { return w.s.DeleteGrant(ctx, w.topic.ID, w.ann.ID) }},
		{"grant narrowed", func(w epochWorld) error {
			return w.s.SetGrant(ctx, w.topic.ID, w.ann.ID, Grant{CanPublish: true})
		}},
		{"topic made private", func(w epochWorld) error {
			_, err := w.s.UpdateTopic(ctx, w.ws, w.topic.ID, TopicChange{Visibility: ptr(VisibilityPrivate)})
			return err
		}},
		{"topic deleted", func(w epochWorld) error { return w.s.DeleteTopic(ctx, w.ws, w.topic.ID) }},
		{"a person's Lock after set", func(w epochWorld) error { return w.s.SetLockAfter(ctx, w.ann.ID, 900) }},
		{"a person's Lock after made shorter", func(w epochWorld) error {
			if err := w.s.SetLockAfter(ctx, w.ann.ID, 3600); err != nil {
				return err
			}
			before := epoch(t, w.s)
			if err := w.s.SetLockAfter(ctx, w.ann.ID, 900); err != nil {
				return err
			}
			if epoch(t, w.s) <= before {
				return fmt.Errorf("a shorter Lock after left the epoch")
			}
			return nil
		}},
		{"the server's Lock after set", func(w epochWorld) error {
			return w.s.SetSetting(ctx, w.ws, "signin.lock_after", "900")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := openTest(t)
			w := newEpochWorld(t, s)
			before := epoch(t, s)
			if err := c.do(w); err != nil {
				t.Fatal(err)
			}
			if after := epoch(t, s); after <= before {
				t.Errorf("the access epoch stayed at %d", after)
			}
		})
	}
}

// What happens on every request, sign-in and publish leaves the epoch
// alone: it would otherwise make every open stream check its caller again
// all the time.
func TestAccessEpochStaysForWhatTakesNothingAway(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	w := newEpochWorld(t, s)
	before := epoch(t, s)
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if after := epoch(t, s); after != before {
			t.Errorf("%s moved the access epoch from %d to %d", what, before, after)
			before = after
		}
	}
	must("a token used", s.TouchToken(ctx, w.annToken.ID, 30))
	must("a session seen", s.SessionSeen(ctx, w.annSession, 30))
	must("a session used", s.SessionActive(ctx, w.annSession, 31))
	must("a session given a later end", s.TouchSession(ctx, w.annSession, 32, 1<<41))
	must("a sign-in", s.CreateSession(ctx, Session{IDHash: "session-ann-3", UserID: w.ann.ID, CreatedAt: 33, LastSeenAt: 33, ExpiresAt: 1 << 40, Kind: SessionInstalled, LastActiveAt: 33}))
	tk := Token{WorkspaceID: w.ws, UserID: w.ann.ID, Name: "n", Hash: "hash-new", DisplayPrefix: "p", CanRead: true, CreatedAt: 34}
	must("a token made", s.CreateToken(ctx, &tk, 100))
	u := User{WorkspaceID: w.ws, Username: "dan", PasswordHash: "h", Role: RoleMember, CreatedAt: 35}
	must("a person added", s.CreateUser(ctx, &u))
	_, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: w.ws, Name: "new", Visibility: VisibilityPrivate, RetentionDays: 30, CreatedAt: 36}, w.ann.ID)
	must("a topic made", err)
	must("a grant given", s.SetGrant(ctx, w.topic.ID, u.ID, Grant{CanRead: true}))
	_, err = s.Subscribe(ctx, w.bob.ID, w.other.ID, false, 37)
	must("a subscription", err)
	m := &Message{ID: "epochmessage", WorkspaceID: w.ws, TopicID: w.topic.ID, Time: 38, Expires: 1 << 40, Body: "hi"}
	must("a message", s.InsertMessage(ctx, m))
	must("another setting", s.SetSetting(ctx, w.ws, "server.base_url", "https://skirl.test"))
	// What a member may change at will, taking nothing away: no one can
	// make every stream check itself again and again.
	_, err = s.UpdateToken(ctx, w.ws, w.annToken.ID, TokenChange{Name: ptr("renamed")})
	must("a token renamed", err)
	_, err = s.UpdateTopic(ctx, w.ws, w.topic.ID, TopicChange{DisplayName: ptr("Alerts"), RetentionDays: ptr(7)})
	must("a topic's name shown and retention changed", err)
	must("a person's Lock after set to the server's", s.SetLockAfter(ctx, w.ann.ID, 0))
	must("Lock after: none of one's own, again", s.SetLockAfter(ctx, w.ann.ID, 0))
	if err := s.SetLockAfter(ctx, w.ann.ID, 900); err != nil {
		t.Fatal(err)
	}
	before = epoch(t, s)
	must("a person's Lock after made longer", s.SetLockAfter(ctx, w.ann.ID, 3600))
}

// The epoch, and that something was committed, are seen from another
// connection, as the server sees what the skirl commands do from another
// process; DataVersion also sees the store's own writes, which go through
// another connection than its own.
func TestAccessEpochSeenFromAnotherConnection(t *testing.T) {
	ctx := context.Background()
	server, path := openTest(t)
	w := newEpochWorld(t, server)
	cli, err := OpenSQLite(ctx, path) // what skirl token revoke opens
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Close() }()
	version := func() int64 {
		t.Helper()
		v, err := server.DataVersion(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v0, e0 := version(), epoch(t, server)
	if v := version(); v != v0 {
		t.Fatalf("data_version moved with nothing committed: %d, %d", v0, v)
	}
	if err := cli.RevokeToken(ctx, w.ws, w.annToken.ID, 40); err != nil {
		t.Fatal(err)
	}
	v1 := version()
	if v1 == v0 {
		t.Errorf("a commit from another connection left data_version at %d", v0)
	}
	if e := epoch(t, server); e <= e0 {
		t.Errorf("the epoch read by the server is %d after the other connection revoked a token (was %d)", e, e0)
	}
	// The store's own writer is another connection than DataVersion's.
	m := &Message{ID: "epochmsg0002", WorkspaceID: w.ws, TopicID: w.topic.ID, Time: 41, Expires: 1 << 40, Body: "hi"}
	if err := server.InsertMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	if v := version(); v == v1 {
		t.Errorf("the store's own commit left data_version at %d", v)
	}
}

// accessTables are the tables whose changes can take access away, with the
// columns that change without taking anything away (the triggers of 0034
// leave those alone); every other column's change is watched.
var accessTables = map[string][]string{
	"users":         {"last_login_at"},
	"sessions":      {"last_seen_at", "user_agent", "ip", "created_at"}, // and expires_at moving later
	"session_state": {"last_active_at"},                                 // moving later
	"tokens":        {"last_used_at", "name", "display_prefix", "created_at"},
	"topic_access":  nil,
	"topics":        {"display_name", "retention_days", "created_at"},
	"sign_in_prefs": nil, // lock_after moving later, or to 0 (the server's)
	"settings":      nil, // signin.* only
}

// notAccessTables are the tables no open stream relies on, and why.
var notAccessTables = map[string]string{
	"access_epoch":      "the epoch itself",
	"schema_migrations": "the schema's version",
	"workspaces":        "one, never deleted",
	"messages":          "content; deleting one sends its own event to the streams",
	"messages_fts":      "the search index of messages",
	"deleted_messages":  "positions of deleted messages, for replays",
	"subscriptions":     "a preference: whose inbox shows a topic, never who may read it (auth.InboxTopics checks)",
	"read_marks":        "read state",
	"client_seen":       "what a browser last reported",
	"attachments":       "files, checked at every download",
	"devices": "push subscriptions: a device's pushes stop with it, as its delivery rows go with it " +
		"and are looked up just before every send (push.attempt)",
	"device_sessions":   "which session made a device; the device goes with the session",
	"device_workers":    "what a device's service worker reported",
	"deliveries":        "the delivery log",
	"delivery_answers":  "what a push service said of a delivery (T6)",
	"delivery_handlers": "what a device's worker reported of one delivery",
	"quiet_hours":       "when pushes wait",
	"templates":         "message templates",
	"topic_captures":    "capture, read by request (checked each time)",
	"topics_taken_over": "who runs a topic (SEC3 AUTHZ5): its Access and Settings tabs and capture, all by request; no stream " +
		"relies on it, and an admin's take-over always removes the maker's grant too (topic_access, watched)",
	"attachment_topics": "which topic a file is of (SEC3 AUTHZ7), checked at every download",
	"device_histories":  "what was known of a device that went (SEC3 A2): nothing can be pushed to it",
	"device_links":      "which device a history belongs to (SEC3 A2)",
	"device_events":     "a device's short history (SEC3 A2)",
	"device_push_keys":  "which push key a device subscribed with (SEC3 DEV3)",
	"token_origins":     "where a token was made (SEC3 AUTH7), never read to decide access",
	"topic_senders":     "which templates post to a topic (SEC3 A3), for the setup screens",
	"captured_bodies":   "capture, read by request (checked each time)",
	"sequence_owners":   "who may update a sequence: publishing, checked at every publish",
	"message_groups":    "which repeats group a message is in (RC7): how the app shows messages, never who reads them",
	"topic_grouping":    "whether a topic groups repeats (RC7): how messages are shown and notified, never who reads them",
	"delivery_groups":   "the delivery log (RC7): whether a delivery was a repeat, and its notification closed",
}

// Every table is either watched (with a trigger that raises the epoch) or
// said to be one no stream relies on, and every column of a watched table
// is either watched or known not to take access away. A table or column
// added later fails here until someone decides: if it gives access, a
// migration adds a trigger like 0034's (UPDATE access_epoch SET n = n + 1)
// and it is listed in accessTables; if not, it goes in notAccessTables or
// with its table's columns that take nothing away.
func TestAccessEpochCoversEveryTable(t *testing.T) {
	s, _ := openTest(t)
	q := func(query string, args ...any) []string {
		t.Helper()
		rows, err := s.reader.Query(query, args...)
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
		return out
	}
	tables := q(`SELECT name FROM pragma_table_list WHERE schema = 'main' AND type IN ('table', 'virtual') AND name NOT LIKE 'sqlite_%'`)
	if len(tables) < 20 {
		t.Fatalf("only %d tables: %v", len(tables), tables)
	}
	for _, table := range tables {
		_, watched := accessTables[table]
		_, ignored := notAccessTables[table]
		switch {
		case watched && ignored:
			t.Errorf("%s is listed as both watched and not", table)
		case !watched && !ignored:
			t.Errorf("table %s is new: can a change to it take access away from an open stream? If so, add a trigger "+
				"that raises access_epoch (as migration 0034 does) and list it in accessTables; if not, say why in notAccessTables", table)
		}
	}
	for table := range accessTables {
		if !slices.Contains(tables, table) {
			t.Errorf("watched table %s is gone", table)
		}
	}
	for table := range notAccessTables {
		if !slices.Contains(tables, table) {
			t.Errorf("table %s in notAccessTables is gone: take it out", table)
		}
	}
	// Each watched table has its triggers, and they reach the epoch.
	var watchedNames []string
	for table := range accessTables {
		watchedNames = append(watchedNames, table)
	}
	sort.Strings(watchedNames)
	for _, table := range watchedNames {
		triggers := q(`SELECT sql FROM sqlite_master WHERE type = 'trigger' AND tbl_name = $1 AND sql LIKE '%access_epoch%'`, table)
		hasDelete := false
		for _, sql := range triggers {
			if strings.Contains(strings.ToUpper(sql), "AFTER DELETE") {
				hasDelete = true
			}
		}
		if len(triggers) == 0 || (!hasDelete && table != "sign_in_prefs" && table != "session_state") {
			t.Errorf("%s: %d triggers raise the access epoch (a delete among them: %v)", table, len(triggers), hasDelete)
		}
	}
	// Every column of a watched table is known. The triggers watch all of
	// them but the ones listed as taking nothing away; a new one is
	// watched by the users and topic_access triggers whatever it is, but
	// not by the others, whose triggers name what they watch.
	known := map[string][]string{
		"users": {"id", "workspace_id", "username", "display_name", "password_hash", "role", "can_create_topics",
			"created_at", "disabled_at", "last_login_at"},
		"sessions":      {"id_hash", "user_id", "created_at", "last_seen_at", "expires_at", "user_agent", "ip"},
		"session_state": {"id_hash", "kind", "last_active_at"},
		"tokens": {"id", "workspace_id", "user_id", "name", "token_hash", "display_prefix", "scope_topic_id",
			"can_read", "can_publish", "expires_at", "last_used_at", "created_at", "revoked_at"},
		"topic_access":  {"topic_id", "user_id", "can_read", "can_publish"},
		"topics":        {"id", "workspace_id", "name", "display_name", "visibility", "retention_days", "created_at", "created_by"},
		"sign_in_prefs": {"user_id", "lock_after"},
		"settings":      {"workspace_id", "key", "value"},
	}
	for _, table := range watchedNames {
		for _, col := range q(`SELECT name FROM pragma_table_info($1)`, table) {
			if !slices.Contains(known[table], col) {
				t.Errorf("column %s.%s is new: if changing it can take access away, make sure a trigger raises "+
					"access_epoch for it (migration 0034's for %s may not); then list it here", table, col, table)
			}
		}
	}
}

// Raising the epoch is part of the change's own transaction: a change
// rolled back leaves it, one committed is seen with it, never one without
// the other.
func TestAccessEpochMovesInTheChangesTransaction(t *testing.T) {
	s, _ := openTest(t)
	w := newEpochWorld(t, s)
	before := epoch(t, s)
	tx, err := s.writer.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE tokens SET revoked_at = 50 WHERE id = $1`, w.annToken.ID); err != nil {
		t.Fatal(err)
	}
	if e := epoch(t, s); e != before {
		t.Errorf("another connection saw the epoch move before the commit: %d", e)
	}
	_ = tx.Rollback()
	if e := epoch(t, s); e != before {
		t.Errorf("a change rolled back moved the epoch to %d", e)
	}
}

// The cost of watching: what the server asks four times a second
// (DataVersion), and what it reads when that changed and before every
// message it hands out (AccessEpoch).
func BenchmarkAccessPoll(b *testing.B) {
	s, _ := openTestTB(b)
	ctx := context.Background()
	b.Run("DataVersion", func(b *testing.B) {
		for b.Loop() {
			if _, err := s.DataVersion(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("AccessEpoch", func(b *testing.B) {
		for b.Loop() {
			if _, err := s.AccessEpoch(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// 0034 at the time: a token revoked raises the epoch from 0.
func fillAccessEpoch(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db, fmt.Sprintf(`UPDATE tokens SET revoked_at = %d WHERE user_id = %d AND revoked_at IS NULL`, d.now, d.ann))
}

// One row, kept through the upgrade and through the migration running
// again, and it moved with the revocation.
func checkAccessEpoch(t *testing.T, s *SQLite, d *upgradeData) {
	var rows, n int64
	if err := s.reader.QueryRow(`SELECT count(*), max(n) FROM access_epoch`).Scan(&rows, &n); err != nil || rows != 1 || n < 1 {
		t.Errorf("access_epoch: %d rows, n = %d, %v", rows, n, err)
	}
}
