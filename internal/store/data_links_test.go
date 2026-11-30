// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"testing"
)

// keyed is s with each file id replaced by its key (FileKey), as migration
// 0023 changes attachments.id and messages' attachment, and nothing else.
func keyed(s string, ids []string) string {
	for _, id := range ids {
		s = strings.ReplaceAll(s, id, FileKey(id))
	}
	return s
}

// keyedRows is keyed for tableRows' rows of one table, sorted again.
func keyedRows(rows, ids []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = keyed(r, ids)
	}
	sort.Strings(out)
	return out
}

// fileIDs reads the ids of tableRows' attachments rows ("id=<id>").
func fileIDs(rows []string) []string {
	var ids []string
	for _, r := range rows {
		for _, pair := range strings.Split(r, " | ") {
			if id, ok := strings.CutPrefix(pair, "id="); ok {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// SEC2 DATA4: what the database holds about a file is its key, never its
// link; a key is not a link, and the store reads a message's link from the
// files the server has.
func TestTheDatabaseHoldsFileKeysOnly(t *testing.T) {
	if k := FileKey("aaaabbbbccccddddeeeeffffgggghhhh"); len(k) != FileKeyLen || k == FileKey("aaaabbbbccccddddeeeeffffgggghhhi") {
		t.Fatalf("FileKey: %q", k)
	}
	f := newInboxFixture(t)
	ctx := context.Background()
	const link = "linkpart2345linkpart2345linkpart"
	key := FileKey(link)
	m := &Message{ID: "filemsg0001", WorkspaceID: f.ws, TopicID: f.t1.ID, Time: 100, Expires: later, Body: "a file",
		Attachment: &Attachment{Name: "a.png", Type: "image/png", Size: 3, Expires: later, FileID: key, Link: link, Ext: "png"}}
	if err := f.s.InsertMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := f.s.reader.QueryRow(`SELECT attachment FROM messages WHERE id = 'filemsg0001'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, link) || !strings.Contains(stored, key) {
		t.Errorf("the message's attachment as stored: %s", stored)
	}
	// Without the files (the store alone, as a command opens it): no link,
	// and a path that is a key, which no file answers to.
	got, err := f.s.MessageByID(ctx, f.ws, "filemsg0001", 200)
	if err != nil || got.Attachment.Link != "" || got.Attachment.Path() != "/file/"+key+".png" {
		t.Errorf("without the files: %+v %v", got.Attachment, err)
	}
	// With them: the link, from the server's files.
	f.s.SetFileLinks(func(k string) (string, bool) { return link, k == key })
	got, err = f.s.MessageByID(ctx, f.ws, "filemsg0001", 200)
	if err != nil || got.Attachment.Link != link || got.Attachment.Path() != "/file/"+link+".png" {
		t.Errorf("with the files: %+v %v", got.Attachment, err)
	}
	in, err := f.s.ListInbox(ctx, InboxQuery{UserID: f.u.ID, Topics: []InboxTopic{{ID: f.t1.ID}}, Limit: 10, Now: 200})
	if err != nil || len(in) != 1 || in[0].Attachment.Link != link {
		t.Errorf("the inbox: %+v %v", in, err)
	}
}

// fillFileKeys writes a file as a database at schema 23 holds it: by its
// key only (earlier fills write files by their link, which migration 23
// turns into keys).
func fillFileKeys(t *testing.T, db *sql.DB, d *upgradeData) {
	key := FileKey("upgradefile23")
	att := fmt.Sprintf(`{"name":"late.txt","type":"text/plain","size":4,"expires":%d,"file":"%s","ext":"txt"}`, d.exp, key)
	execAll(t, db,
		msgSQL(d, "upgrademsg23", "Late", "a file", ", attachment", ", '"+att+"'", 3),
		fmt.Sprintf(`INSERT INTO attachments (id, workspace_id, message_id, owner, user_id, name, type, size, expires, created_at)
			VALUES ('%s', %d, 'upgrademsg23', 'u%d', %d, 'late.txt', 'text/plain', 4, %d, %d)`, key, d.ws, d.ann, d.ann, d.exp, d.now))
}

// checkFileKeys: the file and its message hold the key, the id nowhere.
func checkFileKeys(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	if f, err := s.FileByID(ctx, d.ws, FileKey("upgradefile23"), d.now); err != nil || f.Name != "late.txt" {
		t.Errorf("the file by its key: %+v %v", f, err)
	}
	if _, err := s.FileByID(ctx, d.ws, "upgradefile23", d.now); err == nil {
		t.Error("the file is still found by its id")
	}
	m, err := s.MessageByID(ctx, d.ws, "upgrademsg23", d.now)
	if err != nil || m.Attachment == nil || m.Attachment.FileID != FileKey("upgradefile23") || m.Attachment.Name != "late.txt" || m.Attachment.Size != 4 {
		t.Errorf("the message's file: %+v %v", m, err)
	}
	var n int
	if err := s.reader.QueryRow(`SELECT (SELECT count(*) FROM attachments WHERE id LIKE 'upgradefile%')
		+ (SELECT count(*) FROM messages WHERE attachment LIKE '%"upgradefile%')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows still hold a file id: %v", n, err)
	}
}
