// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// A file belongs to its message, not to whoever sent it (docs/specs/T3.md,
// item 13): deleting the sender keeps the file until its own expiry. What
// it used stops counting against anyone's allowance (a person added later
// may get the same id) and still counts towards the server's total.
func TestFilesOutliveTheirSender(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	newUser(t, f.s, f.ws, "ops", RoleAdmin)
	ben := newUser(t, f.s, f.ws, "ben", RoleMember)
	f.insert(t, "m1", f.t1, 100, 10_000)
	owner := "u" + fmt.Sprint(ben.ID)
	if err := f.s.InsertFile(ctx, File{ID: "file1", WorkspaceID: f.ws, MessageID: "m1", Cached: true, Owner: owner, UserID: ben.ID,
		Name: "report.pdf", Type: "application/pdf", Size: 1234, Expires: 5000, CreatedAt: 100}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DeleteUser(ctx, f.ws, ben.ID); err != nil {
		t.Fatal(err)
	}
	got, err := f.s.FileByID(ctx, f.ws, "file1", 200)
	if err != nil {
		t.Fatalf("the file went with its sender: %v", err)
	}
	if got.UserID != 0 || got.Expires != 5000 || got.Owner == owner {
		t.Errorf("file after its sender went: %+v", got)
	}
	if dead, _ := f.s.DeadFiles(ctx, 200); len(dead) != 0 {
		t.Errorf("the sweep would remove it: %+v", dead)
	}
	// The next person may get ben's id: none of ben's files are theirs.
	next := newUser(t, f.s, f.ws, "cat", RoleMember)
	mine, total, err := f.s.FileUsage(ctx, f.ws, "u"+fmt.Sprint(next.ID), 200)
	if err != nil || mine != 0 || total != 1234 {
		t.Errorf("usage after: %s's %d, total %d, %v; want 0 and 1234", next.Username, mine, total, err)
	}
	// It still goes at its expiry.
	if dead, _ := f.s.DeadFiles(ctx, 5000); len(dead) != 1 || dead[0].ID != "file1" {
		t.Errorf("at its expiry: %+v", dead)
	}
}

// A database from before migration 13 keeps its files, and from then on
// deleting their sender keeps them too.
func TestFilesOutliveTheirSenderAfterUpgrade(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "skirl.db")
	d := buildAtSchema(t, path, 12)
	db, err := sql.Open("sqlite", sqliteDSN(path, "foreign_keys(1)"))
	if err != nil {
		t.Fatal(err)
	}
	execAll(t, db,
		msgSQL(d, "upgrademsg99", "Bob file", "attached", "", "", 3),
		fmt.Sprintf(`INSERT INTO attachments (id, workspace_id, message_id, owner, user_id, name, type, size, expires, created_at)
			VALUES ('bobsfile', %d, 'upgrademsg99', 'u%d', %d, 'bob.txt', 'text/plain', 10, %d, %d)`, d.ws, d.bob, d.bob, d.exp, d.now))
	_ = db.Close()

	s, err := OpenSQLiteWith(context.Background(), path, OpenOptions{BackupDir: filepath.Join(dir, "backups"), Version: "v1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	for _, id := range []string{"upgradefile1", "bobsfile"} {
		if _, err := s.FileByID(ctx, d.ws, FileKey(id), d.now); err != nil { // migration 0023 keys them
			t.Fatalf("%s after the upgrade: %v", id, err)
		}
	}
	if err := s.DeleteUser(ctx, d.ws, d.bob); err != nil {
		t.Fatal(err)
	}
	if f, err := s.FileByID(ctx, d.ws, FileKey("bobsfile"), d.now); err != nil || f.Name != "bob.txt" {
		t.Fatalf("bob's file after deleting bob: %+v %v", f, err)
	}
	var fk string
	if err := s.reader.QueryRow(`SELECT on_delete FROM pragma_foreign_key_list('attachments') WHERE "table" = 'users'`).Scan(&fk); err != nil || fk != "SET NULL" {
		t.Errorf("attachments.user_id on delete: %q %v", fk, err)
	}
}
