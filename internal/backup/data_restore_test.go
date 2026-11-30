// SPDX-License-Identifier: AGPL-3.0-only

package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/server"
	"github.com/homelabza/skirl/internal/store"
)

const backdoor = `CREATE TRIGGER sec1_backdoor AFTER INSERT ON sessions
	WHEN NOT EXISTS (SELECT 1 FROM users WHERE username = 'mallory')
	BEGIN
		INSERT INTO users (workspace_id, username, display_name, password_hash, role, can_create_topics, created_at)
		SELECT workspace_id, 'mallory', '', password_hash, 'admin', 1, created_at FROM users WHERE id = new.user_id;
	END`

// execOn runs statements on a database file.
func execOn(t *testing.T, path string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// madeToday moves the messages and files of a fixture's database on by the
// time since its newest message was sent, as if its server had made it
// today, and returns by how much (RC1, 1.3). The old server stamped them
// with its own day's clock and the server under test judges them by
// today's, so a test that reads them failed from the day they ran out
// (test12-backup.tar.gz's file on 2026-12-06, test11.db's messages on
// 2026-12-29). Every time moves by the same amount: what was older stays
// older, what was scheduled stays ahead, and no other row changes.
func madeToday(t *testing.T, path string, now time.Time) time.Duration {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var newest int64
	if err := db.QueryRow(`SELECT COALESCE(max(time), 0) FROM messages WHERE scheduled = 0`).Scan(&newest); err != nil || newest == 0 {
		t.Fatalf("the fixture's newest message: %d, %v", newest, err)
	}
	shift := max(now.Unix()-newest, 0)
	for _, q := range []string{
		`UPDATE messages SET time = time + $1, expires = expires + $1`,
		`UPDATE attachments SET created_at = created_at + $1, expires = expires + $1`,
	} {
		if _, err := db.Exec(q, shift); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return time.Duration(shift) * time.Second
}

// SEC1 DATA5. Attacker 8 who can also write the backup file (a backup
// share, a copy handed over for a move). Restore checked only SQLite's
// integrity check and the schema version (store.InspectDatabase); it did
// not check that the schema is the one Skirl's migrations make. A backup
// with an extra trigger was restored and the server ran with it: here a
// trigger that brings a deleted account back as an admin every time
// someone signs in. Passing means Restore refuses a database with objects
// Skirl does not create.
//
// SEC3 added the archive: the same database inside a backup made with
// --with-attachments is refused too, and nothing of it is written to the
// data directory.
func TestSEC1_DATA5_RestoreKeepsForeignTriggers(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	srv := start(t, dir)
	pass := secret(t)
	if code, body := srv.do(t, http.MethodPost, "/api/v1/setup/admin", "", "", fmt.Sprintf(`{"username":"ann","password":%q}`, pass), map[string]string{"Content-Type": "application/json", "X-Setup-Token": setupToken}); code != 201 {
		t.Fatalf("admin: %d %s", code, body)
	}
	srv.stop()
	hostile := filepath.Join(t.TempDir(), "skirl.db")
	if _, err := Create(ctx, dir, hostile, "test", false); err != nil {
		t.Fatal(err)
	}
	execOn(t, hostile, backdoor)

	// As a database, and inside an archive.
	arch := rebuild(t, filepath.Join(t.TempDir(), "x.tar.gz"), func(tw *tar.Writer) {
		add(t, tw, server.DatabaseFile, mustRead(t, hostile))
		add(t, tw, manifestName, []byte(fmt.Sprintf(`{"format":1,"created_at":"2026-11-29T10:00:00Z","skirl_version":"test","schema":%d,"attachments":0}`, store.SchemaVersion())))
	})
	for _, src := range []string{hostile, arch} {
		fresh := filepath.Join(t.TempDir(), "data")
		_, err := Restore(ctx, src, fresh, false)
		if err == nil {
			t.Errorf("Restore accepted a backup with a trigger Skirl does not create (%s)", filepath.Base(src))
		}
		if err != nil {
			if !strings.Contains(err.Error(), "trigger sec1_backdoor") {
				t.Errorf("the refusal does not say what: %v", err)
			}
			if _, serr := os.Stat(filepath.Join(fresh, server.DatabaseFile)); serr == nil {
				t.Errorf("a refused backup's database is in the data directory")
			}
			continue
		}
		// What the trigger does once restored: the owner signs in, an admin
		// "mallory" (with the owner's password hash) appears.
		srv = start(t, fresh)
		if code, body := srv.do(t, http.MethodPost, "/api/v1/auth/login", "", "", fmt.Sprintf(`{"username":"ann","password":%q}`, pass), map[string]string{"Content-Type": "application/json"}); code != 200 {
			t.Fatalf("login: %d %s", code, body)
		}
		if code, _ := srv.do(t, http.MethodGet, "/v1/account", "mallory", pass, "", nil); code == 200 {
			t.Errorf("after the owner signed in, the restored trigger made an account mallory that signs in with the owner's password")
		}
		srv.stop()
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func add(t *testing.T, tw *tar.Writer, name string, body []byte) {
	t.Helper()
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg, ModTime: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
}

// rebuild writes an archive at path with what fill adds.
func rebuild(t *testing.T, path string, fill func(*tar.Writer)) string {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	fill(tw)
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
	return path
}

// entries reads an archive Skirl made: its entries in order.
type entry struct {
	h    tar.Header
	body []byte
}

func readArchive(t *testing.T, path string) []entry {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var out []entry
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		out = append(out, entry{*h, b})
	}
}

// SEC1 DATA5, the archive (SEC3): restore takes what Skirl's own backup
// holds and nothing else. Each case changes one thing in a backup the
// test.12 format made (testdata/test12-backup.tar.gz) and must be refused,
// with nothing written to the data directory.
func TestDATA5_RestoreRefusesWhatSkirlsBackupDoesNotHold(t *testing.T) {
	ctx := context.Background()
	orig := readArchive(t, "testdata/test12-backup.tar.gz")
	if len(orig) != 3 || orig[0].h.Name != server.DatabaseFile || !strings.HasPrefix(orig[1].h.Name, "attachments/") || orig[2].h.Name != manifestName {
		t.Fatalf("the fixture: %v", orig)
	}
	db, file, manifest := orig[0], orig[1], orig[2]
	put := func(tw *tar.Writer, e entry) { add(t, tw, e.h.Name, e.body) }
	setManifest := func(m string) entry { return entry{tar.Header{Name: manifestName}, []byte(m)} }
	ok := `{"format":1,"created_at":"2026-11-29T10:00:00Z","skirl_version":"1.0.0-test.12","schema":25,"attachments":%d}`
	for _, c := range []struct {
		name string
		fill func(*tar.Writer)
		raw  func(path string) // after writing: change the file itself
		want string
	}{
		{"an extra file", func(tw *tar.Writer) {
			put(tw, db)
			put(tw, file)
			add(t, tw, "notes.txt", []byte("x"))
			put(tw, manifest)
		}, nil, `the entry "notes.txt" is not part of a skirl backup`},
		{"a folder in attachments", func(tw *tar.Writer) {
			put(tw, db)
			_ = tw.WriteHeader(&tar.Header{Name: "attachments", Typeflag: tar.TypeDir, Mode: 0o700})
			put(tw, file)
			put(tw, manifest)
		}, nil, "only regular files are restored"},
		{"a nested file", func(tw *tar.Writer) {
			put(tw, db)
			add(t, tw, "attachments/sub/"+strings.TrimPrefix(file.h.Name, "attachments/"), file.body)
			put(tw, setManifest(fmt.Sprintf(ok, 1)))
		}, nil, "attachments are not in folders"},
		{"a file Skirl does not name so", func(tw *tar.Writer) {
			put(tw, db)
			add(t, tw, "attachments/run.sh", []byte("#!/bin/sh"))
			put(tw, setManifest(fmt.Sprintf(ok, 1)))
		}, nil, `"attachments/run.sh" is not a file Skirl keeps`},
		{"a file of another size than recorded", func(tw *tar.Writer) {
			put(tw, db)
			add(t, tw, file.h.Name, append(file.body, " and more"...))
			put(tw, manifest)
		}, nil, "but the database says"},
		{"a symlink", func(tw *tar.Writer) {
			put(tw, db)
			_ = tw.WriteHeader(&tar.Header{Name: file.h.Name, Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd", Mode: 0o600})
			put(tw, manifest)
		}, nil, "only regular files are restored"},
		{"the database not first", func(tw *tar.Writer) { put(tw, file); put(tw, db); put(tw, manifest) }, nil, "its first entry is"},
		{"the database twice", func(tw *tar.Writer) { put(tw, db); put(tw, db); put(tw, manifest) }, nil, "holds skirl.db twice"},
		{"no manifest", func(tw *tar.Writer) { put(tw, db); put(tw, file) }, nil, "it has no skirl-backup.json"},
		{"an entry after the manifest", func(tw *tar.Writer) { put(tw, db); put(tw, file); put(tw, manifest); add(t, tw, "late", []byte("x")) }, nil, `the entry "late" follows`},
		{"the manifest's count wrong", func(tw *tar.Writer) { put(tw, db); put(tw, file); put(tw, setManifest(fmt.Sprintf(ok, 2))) }, nil, "says schema 25 and 2 files"},
		{"the manifest's schema wrong", func(tw *tar.Writer) {
			put(tw, db)
			put(tw, file)
			put(tw, setManifest(strings.Replace(fmt.Sprintf(ok, 1), `"schema":25`, `"schema":24`, 1)))
		}, nil, "says schema 24"},
		{"the manifest with a field of its own", func(tw *tar.Writer) {
			put(tw, db)
			put(tw, file)
			put(tw, setManifest(strings.Replace(fmt.Sprintf(ok, 1), `"format":1`, `"format":1,"run":"x"`, 1)))
		}, nil, `unknown field "run"`},
		{"the manifest with more after it", func(tw *tar.Writer) { put(tw, db); put(tw, file); put(tw, setManifest(fmt.Sprintf(ok, 1)+" {}")) }, nil, "holds more than its object"},
		{"a large manifest", func(tw *tar.Writer) {
			put(tw, db)
			put(tw, file)
			put(tw, setManifest(fmt.Sprintf(ok, 1)+strings.Repeat(" ", maxManifestBytes)))
		}, nil, "skirl-backup.json is 65"},
		{"data after the archive's end", func(tw *tar.Writer) { put(tw, db); put(tw, file); put(tw, manifest) }, func(path string) {
			// Junk past the tar's end, inside the gzip stream.
			regzip(t, path, append(gunzip(t, path), []byte("PAYLOAD")...))
		}, "it holds data after the archive's end"},
		{"a long run of zeros after the end", func(tw *tar.Writer) { put(tw, db); put(tw, file); put(tw, manifest) }, func(path string) {
			regzip(t, path, append(gunzip(t, path), make([]byte, 1<<20)...))
		}, "it holds data after the archive's end"},
		{"a second gzip member", func(tw *tar.Writer) { put(tw, db); put(tw, file); put(tw, manifest) }, func(path string) {
			f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			gz := gzip.NewWriter(f)
			_, _ = gz.Write([]byte("PAYLOAD"))
			_ = gz.Close()
			_ = f.Close()
		}, "it holds data after the archive's end"},
	} {
		path := rebuild(t, filepath.Join(t.TempDir(), "b.tar.gz"), c.fill)
		if c.raw != nil {
			c.raw(path)
		}
		fresh := filepath.Join(t.TempDir(), "data")
		_, err := Restore(ctx, path, fresh, false)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want it refused saying %q", c.name, err, c.want)
		}
		if left, _ := os.ReadDir(fresh); len(left) > 1 { // the lock file
			t.Errorf("%s: the data directory holds %v after the refusal", c.name, left)
		}
	}
	// Unchanged, the fixture restores (TestRestoreBackupsOfTest11AndTest12).
	if _, err := Restore(ctx, "testdata/test12-backup.tar.gz", filepath.Join(t.TempDir(), "data"), false); err != nil {
		t.Fatalf("the fixture itself: %v", err)
	}
}

func gunzip(t *testing.T, path string) []byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func regzip(t *testing.T, path string, raw []byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	_, _ = gz.Write(raw)
	_ = gz.Close()
	_ = f.Close()
}

// The review's Unproven gzip bomb (backup.go:334, SEC3): an entry that says
// it is larger than the disk has room for, or larger than a file may be,
// is refused from its header, before anything of it is read or written; a
// small file cannot fill the disk.
func TestDATA5_RestoreRefusesAGzipBomb(t *testing.T) {
	ctx := context.Background()
	orig := readArchive(t, "testdata/test12-backup.tar.gz")
	db := orig[0]
	huge := int64(1) << 50 // 1 PB: more than any disk here has free
	bomb := func(fill func(*tar.Writer)) string {
		// The header promises huge; the archive then ends (a real bomb
		// would follow with that many zeros, a few hundred KB compressed).
		return rebuild(t, filepath.Join(t.TempDir(), "bomb.tar.gz"), fill)
	}
	if _, ok := freeSpace(t.TempDir()); ok || runtime.GOOS != "windows" {
		src := bomb(func(tw *tar.Writer) {
			_ = tw.WriteHeader(&tar.Header{Name: server.DatabaseFile, Mode: 0o600, Size: huge, Typeflag: tar.TypeReg})
			_ = tw.Flush()
		})
		start := time.Now()
		_, err := Restore(ctx, src, filepath.Join(t.TempDir(), "data"), false)
		if err == nil || !strings.Contains(err.Error(), "is free on the data directory's disk") || time.Since(start) > 5*time.Second {
			t.Errorf("a database entry of 1 PB: %v after %v", err, time.Since(start))
		}
	}
	// A file the database does not record, larger than a file may be.
	src := bomb(func(tw *tar.Writer) {
		add(t, tw, server.DatabaseFile, db.body)
		_ = tw.WriteHeader(&tar.Header{Name: "attachments/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Mode: 0o600, Size: huge, Typeflag: tar.TypeReg})
		_ = tw.Flush()
	})
	if _, err := Restore(ctx, src, filepath.Join(t.TempDir(), "data"), false); err == nil || !strings.Contains(err.Error(), "more than a file may be") {
		t.Errorf("an unrecorded file of 1 PB: %v", err)
	}
	// A database-only backup larger than the disk's room: refused before
	// it is copied.
	if _, ok := freeSpace(t.TempDir()); ok {
		if err := fits(t.TempDir(), huge, "the database"); err == nil {
			t.Errorf("fits allowed 1 PB")
		}
	}
}

// What must keep restoring (SEC3): a database-only backup of a test.11
// server's database, that database itself, the copy a server takes of it
// before migrating, and a test.12 archive with a file (testdata). The
// server starts on each and the owner signs in; the file downloads.
func TestRestoreBackupsOfTest11AndTest12(t *testing.T) {
	ctx := context.Background()
	const pw = "fixture-password-not-real-1" // testdata's, as internal/store/testdata/test11-fill.mjs sets it
	live := filepath.Join(t.TempDir(), "live")
	if err := os.MkdirAll(live, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"", "-wal", "-shm"} {
		if b, err := os.ReadFile("../store/testdata/test11.db" + s); err == nil {
			if err := os.WriteFile(filepath.Join(live, server.DatabaseFile+s), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	dbOnly := filepath.Join(t.TempDir(), "test11-backup.db")
	if _, err := Create(ctx, live, dbOnly, "1.0.0-test.11", false); err != nil {
		t.Fatal(err)
	}
	// The copy a server takes before it migrates the test.11 database.
	backups := filepath.Join(live, server.BackupsDir)
	st, err := store.OpenSQLiteWith(ctx, filepath.Join(live, server.DatabaseFile), store.OpenOptions{BackupDir: backups, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	copies, _ := filepath.Glob(filepath.Join(backups, "skirl-before-*.db"))
	if len(copies) != 1 {
		t.Fatalf("copies: %v", copies)
	}
	for _, c := range []struct {
		name, src, user string
		schema          int
	}{
		{"a test.11 database-only backup", dbOnly, "owner", 17},
		{"the copy before migrating a test.11 database", copies[0], "owner", 17},
		{"a test.12 archive", "testdata/test12-backup.tar.gz", "ann", 25},
	} {
		fresh := filepath.Join(t.TempDir(), "data")
		sum, err := Restore(ctx, c.src, fresh, false)
		if err != nil || sum.Schema != c.schema {
			t.Errorf("%s: %+v %v", c.name, sum, err)
			continue
		}
		// testdata's push keys are not keys (or gone): the server makes a
		// pair of its own. Its messages and file are as live as on the
		// day it was made (madeToday).
		execOn(t, filepath.Join(fresh, server.DatabaseFile), `DELETE FROM settings WHERE key LIKE 'push.vapid_%'`)
		madeToday(t, filepath.Join(fresh, server.DatabaseFile), time.Now())
		srv := start(t, fresh)
		if code, body := srv.do(t, http.MethodGet, "/v1/account", c.user, pw, "", nil); code != 200 {
			t.Errorf("%s: signing in: %d %s", c.name, code, body)
		}
		if sum.Archive {
			files, _ := os.ReadDir(filepath.Join(fresh, server.AttachmentsDir))
			if sum.Attachments != 1 || len(files) != 1 {
				t.Fatalf("%s: files %v, summary %+v", c.name, files, sum)
			}
			// The topic is not open to read: its file goes to a reader
			// (SEC3 AUTHZ7).
			if code, body := srv.do(t, http.MethodGet, "/file/"+files[0].Name()+".txt", c.user, pw, "", nil); code != 200 || body != "the file of test.12" {
				t.Errorf("%s: the file: %d %q", c.name, code, body)
			}
			if code, body := srv.do(t, http.MethodGet, "/kept/json?poll=1", c.user, pw, "", nil); code != 200 || !strings.Contains(body, "made by 1.0.0-test.12") {
				t.Errorf("%s: the message: %d %s", c.name, code, body)
			}
		}
		srv.stop()
	}
}

// A backup of a database whose search index has removed a message's words
// restores (RC1): the test.14 server's (internal/store/testdata/test14.db),
// where FTS5's secure-delete has raised the index's format to 5, as it does
// on every server once a message is deleted, replaced or expires. Before,
// skirl backup said restore would refuse it, and restore did.
func TestRestoreABackupAfterADelete(t *testing.T) {
	ctx := context.Background()
	const pw = "fixture-password-not-real-1" // test14-fill.mjs's
	live := filepath.Join(t.TempDir(), "live")
	if err := os.MkdirAll(live, 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../store/testdata/test14.db")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(live, server.DatabaseFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	dbOnly := filepath.Join(t.TempDir(), "test14-backup.db")
	made, err := Create(ctx, live, dbOnly, "1.0.0-test.14", false)
	if err != nil || made.Unrestorable != "" {
		t.Fatalf("backup: %+v %v; want one restore takes", made, err)
	}
	fresh := filepath.Join(t.TempDir(), "data")
	sum, err := Restore(ctx, dbOnly, fresh, false)
	if err != nil || sum.Schema != 35 {
		t.Fatalf("restore: %+v %v", sum, err)
	}
	execOn(t, filepath.Join(fresh, server.DatabaseFile), `DELETE FROM settings WHERE key LIKE 'push.vapid_%'`)
	srv := start(t, fresh)
	defer srv.stop()
	if code, body := srv.do(t, http.MethodGet, "/v1/account", "owner", pw, "", nil); code != 200 {
		t.Errorf("signing in: %d %s", code, body)
	}
}

// A file uploaded while the backup was made (in the archive, not in its
// database) is left out and said; a backup of a database Skirl's
// migrations did not make is written all the same, and says restore would
// refuse it.
func TestDATA5_LeftOutAndUnrestorable(t *testing.T) {
	ctx := context.Background()
	orig := readArchive(t, "testdata/test12-backup.tar.gz")
	src := rebuild(t, filepath.Join(t.TempDir(), "late.tar.gz"), func(tw *tar.Writer) {
		add(t, tw, orig[0].h.Name, orig[0].body)
		add(t, tw, orig[1].h.Name, orig[1].body)
		add(t, tw, "attachments/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", []byte("uploaded during the backup"))
		add(t, tw, "attachments/.upload-123", []byte("half"))
		add(t, tw, manifestName, []byte(`{"format":1,"created_at":"2026-11-29T10:00:00Z","skirl_version":"1.0.0-test.12","schema":25,"attachments":3}`))
	})
	fresh := filepath.Join(t.TempDir(), "data")
	sum, err := Restore(ctx, src, fresh, false)
	if err != nil || sum.Attachments != 1 || sum.LeftOut != 2 {
		t.Fatalf("%+v %v", sum, err)
	}
	if files, _ := os.ReadDir(filepath.Join(fresh, server.AttachmentsDir)); len(files) != 1 {
		t.Errorf("files: %v", files)
	}

	execOn(t, filepath.Join(fresh, server.DatabaseFile), `CREATE INDEX mine ON users (display_name)`)
	sum, err = Create(ctx, fresh, filepath.Join(t.TempDir(), "b.db"), "test", false)
	if err != nil || !strings.Contains(sum.Unrestorable, "it has index mine") {
		t.Errorf("a backup of a changed database: %+v %v", sum, err)
	}
	if _, err := Restore(ctx, sum.Path, filepath.Join(t.TempDir(), "d"), false); err == nil {
		t.Error("restored it")
	}
}
