// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// fileHolds reports which of the files hold needle (case-insensitive for
// ASCII: the search index keeps words in lower case).
func fileHolds(t *testing.T, needle string, paths ...string) []string {
	t.Helper()
	var in []string
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(bytes.ToLower(b), bytes.ToLower([]byte(needle))) {
			in = append(in, filepath.Base(p))
		}
	}
	return in
}

// backupHolds makes a backup of the database at path, as skirl backup
// does, and reports whether it holds needle.
func backupHolds(t *testing.T, path, needle string) bool {
	t.Helper()
	dest := filepath.Join(t.TempDir(), "backup.db")
	if err := BackupDatabase(context.Background(), path, dest); err != nil {
		t.Fatal(err)
	}
	return len(fileHolds(t, needle, dest)) > 0
}

// SEC1 DATA1. Attacker 8 (someone who can read a backup or the database
// file). A message that expired or was deleted was gone from the app, but
// its words stayed in the full-text index (messages_fts was contentless
// with contentless_delete = 1: a delete only added a tombstone; the terms
// stayed in the index segments until a merge), so the database file and
// every backup made afterwards still held them. Passing means a deleted
// message's words are no longer in a backup made after the delete, nor in
// the database file once the server has stopped.
func TestSEC1_DATA1_DeletedMessageWordsStayInBackup(t *testing.T) {
	s, path := openTest(t)
	ctx := context.Background()
	ws, err := s.DefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	topic, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "ops", CreatedAt: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "vaultpassword4f7q2zx"
	m := &Message{ID: "leaked1", WorkspaceID: ws.ID, TopicID: topic.ID, Time: 10, Expires: 20,
		Title: "oops", Body: "the root password is " + secret, Priority: 3}
	if err := s.InsertMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteExpired(ctx, 100); err != nil || n != 1 {
		t.Fatalf("DeleteExpired = %d, %v; want 1 message gone", n, err)
	}
	if backupHolds(t, path, secret) {
		t.Errorf("a backup made after the message was deleted still holds its words (%q)", secret)
	}
	if err := s.Close(); err != nil { // checkpoints the WAL into skirl.db
		t.Fatal(err)
	}
	if in := fileHolds(t, secret, path, path+"-wal", path+"-shm"); len(in) > 0 {
		t.Errorf("the deleted message's words (%q) are still in %v", secret, in)
	}
}

// SEC1 DATA2 (low, fixed for free by DATA1's secure_delete). Attacker 8
// (someone who can read the database file later, e.g. a copy of the data
// directory or a disk image). "Listen for a real message" keeps webhook
// bodies, which often hold API keys; Forget (and the day's pruning) deletes
// the rows, and SQLite without secure_delete left the deleted bytes in the
// page, so the live skirl.db still held them. Passing means a forgotten
// capture's bytes are gone from the data directory's database files.
func TestSEC1_DATA2_ForgottenCaptureStaysInDatabaseFile(t *testing.T) {
	s, path := openTest(t)
	ctx := context.Background()
	ws, err := s.DefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	topic, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "hooks", CreatedAt: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartCapture(ctx, topic.ID, 1000, 0); err != nil {
		t.Fatal(err)
	}
	const secret = "made-up-captured-webhook-secret-91"
	kept, err := s.AddCaptured(ctx, topic.ID, 10, "application/json", []byte(`{"alert":"disk","api_key":"`+secret+`"}`))
	if err != nil || !kept {
		t.Fatalf("AddCaptured = %v, %v", kept, err)
	}
	if err := s.ForgetCapture(ctx, topic.ID); err != nil {
		t.Fatal(err)
	}
	if _, caught, err := s.Capture(ctx, topic.ID); err != nil || len(caught) != 0 {
		t.Fatalf("after Forget: %d bodies, %v", len(caught), err)
	}
	if err := s.Close(); err != nil { // checkpoints the WAL into skirl.db
		t.Fatal(err)
	}
	if in := fileHolds(t, secret, path, path+"-wal", path+"-shm"); len(in) > 0 {
		t.Errorf("a forgotten captured webhook body (%q) is still in %v", secret, in)
	}
}

// While the server runs, the write-ahead log (skirl.db-wal) held the pages
// as they were before a delete until SQLite wrote over them, which on a
// quiet server can take hours. After a delete the store checkpoints, and
// the next write starts the log afresh, cut to nothing: from then on the
// deleted words are in no file, with the server still running.
func TestDeletedWordsLeaveTheRunningLog(t *testing.T) {
	s, path := openTest(t)
	ctx := context.Background()
	ws, err := s.DefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	topic, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "ops", CreatedAt: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "walresidualsecret77"
	if err := s.InsertMessage(ctx, &Message{ID: "walmsg01", WorkspaceID: ws.ID, TopicID: topic.ID, Time: 10, Expires: 20, Body: "pw " + secret}); err != nil {
		t.Fatal(err)
	}
	if in := fileHolds(t, secret, path+"-wal"); len(in) == 0 {
		t.Fatal("the stored message is not in the log: the test would prove nothing")
	}
	if _, err := s.DeleteExpired(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, ws.ID, "test.next_write", "1"); err != nil { // any write after the delete
		t.Fatal(err)
	}
	if in := fileHolds(t, secret, path, path+"-wal", path+"-shm"); len(in) > 0 {
		t.Errorf("after the delete and one more write, the running server's %v still hold %q", in, secret)
	}
}

// Every way a message leaves the database takes its words with it: a
// sequence deleted by its sender, a topic deleted by an admin (its messages
// go a batch at a time), a scheduled message cancelled, and a scheduled
// one delivered (its waiting copy goes; the delivered one is searchable).
// Each word is a tag, a title or a body, so every indexed column is
// covered.
func TestDeletedMessagesLeaveNoWords(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	gone := map[string]string{}
	add := func(topic Topic, id, seq, title, body string, tags []string, scheduled bool) *Message {
		m := &Message{ID: id, WorkspaceID: f.ws, TopicID: topic.ID, SequenceID: seq, Time: 100, Expires: later,
			Title: title, Body: body, Tags: tags, Scheduled: scheduled}
		if err := f.s.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	add(f.t1, "seqmsg00001", "deploy", "deploy", "token seqsecretword91", nil, false)
	add(f.t1, "seqmsg00002", "deploy", "deploy", "again", []string{"seqsecrettag77"}, false)
	gone["sequence"] = "seqsecretword91"
	gone["sequence tag"] = "seqsecrettag77"
	big, _, err := f.s.CreateTopic(ctx, Topic{WorkspaceID: f.ws, Name: "big", CreatedAt: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := range deleteBatch*2 + 7 { // more than two batches
		add(big, fmt.Sprintf("bigmsg%05d", i), "", "topicsecrettitle55", fmt.Sprintf("row %d", i), nil, false)
	}
	gone["topic"] = "topicsecrettitle55"
	add(f.t2, "cancelled01", "", "later", "cancelledsecret33", nil, true)
	gone["cancelled"] = "cancelledsecret33"
	due := add(f.t2, "deliverme01", "", "due", "deliveredword44", nil, true)

	if n, err := f.s.DeleteSequence(ctx, f.t1.ID, "deploy", 200); err != nil || n != 2 {
		t.Fatalf("DeleteSequence: %d %v", n, err)
	}
	if err := f.s.DeleteTopic(ctx, f.ws, big.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := f.s.CountMessages(ctx, big.ID); err != nil || n != 0 {
		t.Fatalf("the deleted topic still has %d messages (%v)", n, err)
	}
	if err := f.s.CancelScheduled(ctx, f.ws, f.t2.ID, "cancelled01"); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DeliverScheduled(ctx, due); err != nil {
		t.Fatal(err)
	}
	for how, word := range gone {
		if backupHolds(t, f.s.path, word) {
			t.Errorf("%s: a backup made after the delete holds %q", how, word)
		}
	}
	got, err := f.s.ListInbox(ctx, InboxQuery{UserID: f.u.ID, Topics: []InboxTopic{{ID: f.t2.ID}}, Search: []string{"deliveredword44"}, Limit: 10, Now: 200})
	if err != nil || len(got) != 1 || got[0].ID != "deliverme01" {
		t.Errorf("the delivered message is not found by its word: %v %v", got, err)
	}
	if err := f.s.DeleteTopic(ctx, f.ws, big.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting the topic again: %v, want ErrNotFound", err)
	}
}

// An upgrade rebuilds the search index once (migration 0022): words that a
// tombstone hid before it are gone from backups made after it.
func TestUpgradeDropsWordsTheOldIndexKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skirl.db")
	d := buildAtSchema(t, path, 17)
	db := rawOpen(t, path)
	const secret = "oldindexsecret6k2"
	execAll(t, db,
		msgSQL(d, "oldsecret01", "Oops", "the password is "+secret, "", "", 3),
		`DELETE FROM messages WHERE id = 'oldsecret01'`)
	_ = db.Close()
	if !backupHolds(t, path, secret) {
		t.Fatal("before the upgrade a backup should still hold the deleted message's words (the finding)")
	}
	s, err := OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if backupHolds(t, path, secret) {
		t.Errorf("a backup made after the upgrade still holds %q", secret)
	}
}

// fillSearchIndexForgets (migration 0022): a message stored and one deleted
// at schema 22, through the new triggers.
func fillSearchIndexForgets(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db,
		msgSQL(d, "upgrademsg22", "Index", "rebuilt searchindexkept22", "", "", 3),
		msgSQL(d, "upgradegone22", "Gone", "searchindexgone22", "", "", 3),
		`DELETE FROM messages WHERE id = 'upgradegone22'`)
}

// checkSearchIndexForgets: the index holds what is stored, by topic, and
// nothing of what was deleted.
func checkSearchIndexForgets(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	in := func(words ...string) []InboxMessage {
		got, err := s.ListInbox(ctx, InboxQuery{UserID: d.ann, Topics: []InboxTopic{{ID: d.alerts}}, Search: words, Limit: 10, Now: d.now})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := in("searchindexkept22"); len(got) != 1 || got[0].ID != "upgrademsg22" {
		t.Errorf("a message stored at schema 22: %+v", got)
	}
	if got := in("searchindexgone22"); len(got) != 0 {
		t.Errorf("a message deleted at schema 22 is found: %+v", got)
	}
	var n int
	if err := s.reader.QueryRow(`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH 'searchindexgone22'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("the index still matches the deleted message: %d %v", n, err)
	}
	if got, err := s.ListInbox(ctx, InboxQuery{UserID: d.ann, Topics: []InboxTopic{{ID: d.news}}, Search: []string{"searchindexkept22"}, Limit: 10, Now: d.now}); err != nil || len(got) != 0 {
		t.Errorf("another topic's search finds the alerts message: %+v %v", got, err)
	}
}
