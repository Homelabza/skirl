// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// How migrating treats the database around the data (sqlite_upgrade_test.go
// checks the data itself): a newer database, the copy before migrating, a
// migration that fails, and the copies kept.

// A newer database is refused, naming both versions, and not touched.
func TestNewerDatabaseIsRefusedUnchanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "skirl.db")
	s, err := OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.writer.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (9999, 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.writer.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	before, _ := os.ReadFile(path)
	_, err = OpenSQLiteWith(context.Background(), path, OpenOptions{BackupDir: filepath.Join(dir, "backups"), Version: "v1.0.0"})
	if !IsNewerSchema(err) || !strings.Contains(err.Error(), "9999") || !strings.Contains(err.Error(), fmt.Sprint(SchemaVersion())) || !strings.Contains(err.Error(), "newer release") {
		t.Fatalf("err = %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("the database file changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); err == nil {
		t.Error("a copy was made of a database that is not migrated")
	}
}

// No copy, no migration.
func TestNoMigrationWithoutTheCopy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "skirl.db")
	buildAtSchema(t, path, 3)
	blocked := filepath.Join(dir, "backups")
	if err := os.WriteFile(blocked, []byte("a file where the directory should be"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := OpenSQLiteWith(context.Background(), path, OpenOptions{BackupDir: blocked, Version: "v1.0.0"})
	if err == nil || !strings.Contains(err.Error(), "not migrating") {
		t.Fatalf("err = %v", err)
	}
	if v, err := InspectDatabase(context.Background(), path); err != nil || v != 3 {
		t.Errorf("schema %d, %v; want 3, untouched", v, err)
	}
}

// A migration that fails leaves the database as it was and says which.
func TestFailedMigrationNamesItAndChangesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "skirl.db")
	buildAtSchema(t, path, 2)
	db, err := sql.Open("sqlite", sqliteDSN(path, "foreign_keys(1)"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	all, _ := embeddedMigrations()
	files := fstest.MapFS{}
	for _, m := range all[:3] {
		files[m.name] = &fstest.MapFile{Data: []byte(m.sql)}
	}
	files["0004_broken.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE fine (x INTEGER);\nTHIS IS NOT SQL;")}
	err = migrate(context.Background(), db, fs.FS(files), time.Now().Unix())
	if err == nil || !strings.Contains(err.Error(), "0004_broken.sql") {
		t.Fatalf("err = %v", err)
	}
	var n int
	_ = db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('fine', 'subscriptions')`).Scan(&n)
	if v, _ := InspectDatabase(context.Background(), path); v != 2 || n != 0 {
		t.Errorf("schema %d, %d new tables; want 2 and none", v, n)
	}
}

// The last KeepBackups copies are kept.
func TestPreMigrationCopiesKeepTheLastThree(t *testing.T) {
	dir := t.TempDir()
	src, err := OpenSQLite(context.Background(), filepath.Join(dir, "skirl.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	backups := filepath.Join(dir, "backups")
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	var made []string
	for i := range 5 {
		p, err := backupBeforeMigrating(context.Background(), src.writer, backups, "v1.0."+fmt.Sprint(i), start.Add(time.Duration(i)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, start.Add(time.Duration(i)*time.Hour), start.Add(time.Duration(i)*time.Hour))
		made = append(made, filepath.Base(p))
	}
	left, _ := filepath.Glob(filepath.Join(backups, "*.db"))
	var names []string
	for _, l := range left {
		names = append(names, filepath.Base(l))
	}
	if strings.Join(names, " ") != strings.Join(made[2:], " ") {
		t.Errorf("kept %v, want %v", names, made[2:])
	}
}
