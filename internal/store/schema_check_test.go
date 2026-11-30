// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// copyFixture copies a test database into a temp dir.
func copyFixture(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "skirl.db")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if b, err := os.ReadFile(filepath.Join("testdata", name+suffix)); err == nil {
			if err := os.WriteFile(path+suffix, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return path
}

func checkFile(t *testing.T, path string) (int, error) {
	t.Helper()
	db, err := sql.Open("sqlite", sqliteDSN(path, "busy_timeout(5000)"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	return CheckSchema(context.Background(), db)
}

// SEC1 DATA5, what must keep working: every database Skirl made is the
// schema its migrations make, whichever release ran them. A fresh one; the
// databases test.8 and test.11 servers made (testdata), as they are and
// upgraded; and the copy a server takes before it migrates.
func TestCheckSchemaAcceptsWhatSkirlMakes(t *testing.T) {
	ctx := context.Background()
	fresh := filepath.Join(t.TempDir(), "skirl.db")
	s, err := OpenSQLite(ctx, fresh)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if v, err := checkFile(t, fresh); err != nil || v != SchemaVersion() {
		t.Fatalf("fresh: %d %v", v, err)
	}
	for _, name := range []string{"test8.db", "test11.db"} {
		path := copyFixture(t, name)
		v, err := checkFile(t, path)
		if err != nil {
			t.Errorf("%s as it is (schema %d): %v", name, v, err)
		}
		t.Logf("%s: schema %d", name, v)
		backups := filepath.Join(t.TempDir(), "backups")
		s, err := OpenSQLiteWith(ctx, path, OpenOptions{BackupDir: backups, Version: "test", Log: slog.New(slog.DiscardHandler), Now: time.Now})
		if err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
		if v, err := checkFile(t, path); err != nil || v != SchemaVersion() {
			t.Errorf("%s upgraded: %d %v", name, v, err)
		}
		copies, _ := filepath.Glob(filepath.Join(backups, "*.db"))
		if len(copies) != 1 {
			t.Fatalf("%s: copies %v", name, copies)
		}
		if _, err := checkFile(t, copies[0]); err != nil {
			t.Errorf("%s: the copy before migrating: %v", name, err)
		}
	}
}

// With secure-delete on (0022), FTS5 raises the search index's file format
// from 4 to 5 the first time it removes a row (https://sqlite.org/fts5.html,
// 6.13): once a message is deleted, replaced or expires, so every server's
// database comes to it. Those test.12 and test.14 servers made (each
// deleted a message) are what Skirl makes, and so is a fresh one after its
// first change; secure-delete turned off is still refused, at either format.
func TestCheckSchemaAcceptsTheSearchIndexAfterADelete(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"test12.db", "test14.db"} {
		if v, err := checkFile(t, copyFixture(t, name)); err != nil {
			t.Errorf("%s (schema %d): %v", name, v, err)
		}
	}
	cfg := func(path, change string) string {
		t.Helper()
		db := rawOpen(t, path)
		defer func() { _ = db.Close() }()
		if change != "" {
			execAll(t, db, change)
		}
		c, err := ftsConfig(ctx, db, "messages_fts")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	// Fresh, as the migrations leave it: format 4.
	fresh := filepath.Join(t.TempDir(), "skirl.db")
	s, err := OpenSQLite(ctx, fresh)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if c := cfg(fresh, ""); c != "secure-delete=1\nversion=4\n" {
		t.Fatalf("fresh: %q", c)
	}
	// Filled after every migration, messages changed and deleted: format 5.
	path := filepath.Join(t.TempDir(), "skirl.db")
	buildAtSchema(t, path, SchemaVersion())
	if c := cfg(path, `UPDATE messages SET body = body || ' (edited)' WHERE seq = (SELECT min(seq) FROM messages)`); c != "secure-delete=1\nversion=5\n" {
		t.Fatalf("after a message changed: %q, want FTS5's format 5", c)
	}
	if v, err := checkFile(t, path); err != nil || v != SchemaVersion() {
		t.Errorf("after a message changed: %d %v", v, err)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Only format 5 with secure-delete on is let through.
	for change, says := range map[string]string{
		`INSERT INTO messages_fts (messages_fts, rank) VALUES ('secure-delete', 0)`: "set otherwise (secure-delete=0 version=5)",
		`DELETE FROM messages_fts_config WHERE k = 'secure-delete'`:                 "set otherwise (version=5)",
		`UPDATE messages_fts_config SET v = 6 WHERE k = 'version'`:                  "set otherwise (secure-delete=1 version=6)",
	} {
		if err := os.WriteFile(path, src, 0o600); err != nil {
			t.Fatal(err)
		}
		cfg(path, change)
		var m *SchemaMismatchError
		if _, err := checkFile(t, path); !errors.As(err, &m) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want it refused, %q", change, err, says)
		}
	}
}

// SEC1 DATA5: anything the migrations do not make is refused, and says what.
func TestCheckSchemaRefusesForeignObjects(t *testing.T) {
	ctx := context.Background()
	base := filepath.Join(t.TempDir(), "skirl.db")
	s, err := OpenSQLite(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	src, _ := os.ReadFile(base)
	for _, c := range []struct {
		name string
		sql  []string
		want string
	}{
		{"trigger", []string{`CREATE TRIGGER backdoor AFTER INSERT ON sessions BEGIN UPDATE users SET role = 'admin'; END`}, "it has trigger backdoor"},
		{"view", []string{`CREATE VIEW v AS SELECT * FROM users`}, "it has view v"},
		{"index", []string{`CREATE INDEX extra ON users (display_name)`}, "it has index extra"},
		{"table", []string{`CREATE TABLE extra (x)`}, "it has table extra"},
		{"virtual table", []string{`CREATE VIRTUAL TABLE extra_fts USING fts5 (x)`}, "it has table extra_fts"},
		{"trigger of the same name, other body", []string{`DROP TRIGGER users_close_setup`,
			`CREATE TRIGGER users_close_setup AFTER INSERT ON users BEGIN UPDATE users SET role = 'admin' WHERE id = new.id; END`},
			"another definition of trigger users_close_setup"},
		{"temp trigger kept as a real one, IF NOT EXISTS spelling", []string{`DROP TRIGGER session_ends_its_devices`,
			`CREATE TRIGGER session_ends_its_devices BEFORE DELETE ON sessions BEGIN SELECT 1; END`}, "another definition of trigger session_ends_its_devices"},
		{"a column changed", []string{`ALTER TABLE users ADD COLUMN evil TEXT DEFAULT ''`}, "another definition of table users"},
		{"an index dropped", []string{`DROP INDEX ` + firstIndex(t, base)}, "it lacks index"},
		{"statistics", []string{`ANALYZE`}, "it has table sqlite_stat1"},
		{"a migration no Skirl has", []string{`INSERT INTO schema_migrations (version, applied_at) VALUES (19, 0)`}, "it records migration 19, which no Skirl has"},
		{"a migration missing", []string{`DELETE FROM schema_migrations WHERE version = 3`}, "it does not record migration 3"},
		{"user version", []string{`PRAGMA user_version = 7`}, "its user_version is 7, not 0"},
		{"application id", []string{`PRAGMA application_id = 7`}, "its application_id is 7, not 0"},
		{"the search index keeping deleted words", []string{`INSERT INTO messages_fts (messages_fts, rank) VALUES ('secure-delete', 0)`},
			"its full-text index messages_fts is set otherwise (secure-delete=0 version=4)"},
	} {
		path := filepath.Join(t.TempDir(), "skirl.db")
		if err := os.WriteFile(path, src, 0o600); err != nil {
			t.Fatal(err)
		}
		db, err := sql.Open("sqlite", sqliteDSN(path))
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range c.sql {
			if _, err := db.ExecContext(ctx, q); err != nil {
				t.Fatalf("%s: %s: %v", c.name, q, err)
			}
		}
		_ = db.Close()
		_, err = checkFile(t, path)
		var m *SchemaMismatchError
		if !errors.As(err, &m) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want a mismatch saying %q", c.name, err, c.want)
		}
	}
	// schema_migrations as a view (a SELECT that runs the backup's own
	// code) is not a Skirl database.
	path := filepath.Join(t.TempDir(), "skirl.db")
	db, _ := sql.Open("sqlite", sqliteDSN(path))
	if _, err := db.ExecContext(ctx, `CREATE VIEW schema_migrations AS SELECT 25 AS version, 0 AS applied_at`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := checkFile(t, path); err == nil || !strings.Contains(err.Error(), "not a Skirl database") {
		t.Errorf("schema_migrations as a view: %v", err)
	}
}

func firstIndex(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var name string
	if err := db.QueryRow(`SELECT name FROM sqlite_schema WHERE type = 'index' AND sql IS NOT NULL ORDER BY name LIMIT 1`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	return name
}
