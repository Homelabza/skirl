// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// KeepBackups is how many pre-migration backups are kept in a data dir.
const KeepBackups = 3

// OpenOptions are what OpenSQLiteWith does besides opening and migrating.
type OpenOptions struct {
	// BackupDir receives a copy of an existing database before migrations are
	// applied to it, as skirl-before-<Version>-<time>.db; the newest
	// KeepBackups are kept. Empty: no copy (tests).
	BackupDir string
	// Version is the release doing the upgrade, for the copy's name.
	Version string
	Log     *slog.Logger
	Now     func() time.Time
}

// OpenSQLiteWith is OpenSQLite, with a consistent copy of an existing
// database taken before any migration is applied to it (docs/specs/R1.md,
// section 1). If the copy cannot be made nothing is migrated. A database
// newer than this binary is refused with a *NewerSchemaError, unchanged.
func OpenSQLiteWith(ctx context.Context, path string, opts OpenOptions) (*SQLite, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.DiscardHandler)
	}
	// A new database is readable by its owner only, whatever the umask
	// (SEC2 DATA3); SQLite gives the -wal and -shm files it makes the
	// database file's mode. An existing file is left as it is here.
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil { //nolint:gosec // G304: the data directory's database
		_ = f.Close()
	}
	// secure_delete: what a delete removes is overwritten with zeros, so a
	// deleted message, a forgotten capture or a removed session is gone
	// from the file too, not only from the tables (SEC2 DATA1; SEC1's
	// DATA2). https://www.sqlite.org/pragma.html#pragma_secure_delete
	// journal_size_limit 0: when the write-ahead log starts again after a
	// checkpoint it is cut to nothing, so the old copies of pages in it
	// (a deleted message's among them) go too, rather than waiting to be
	// written over (SQLite.forget).
	// https://www.sqlite.org/pragma.html#pragma_journal_size_limit
	writer, err := sql.Open("sqlite", sqliteDSN(path,
		"journal_mode(WAL)", "busy_timeout(5000)", "foreign_keys(1)", "synchronous(NORMAL)", "secure_delete(1)", "journal_size_limit(0)"))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	writer.SetMaxOpenConns(1)
	fail := func(err error) (*SQLite, error) {
		_ = writer.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	all, err := embeddedMigrations()
	if err != nil {
		return fail(err)
	}
	applied, highest, fresh, err := schemaState(ctx, writer)
	if err != nil {
		return fail(err)
	}
	todo, err := pending(all, applied, highest)
	if err != nil {
		return fail(err)
	}
	if !fresh && len(todo) > 0 {
		if opts.BackupDir != "" {
			copyPath, err := backupBeforeMigrating(ctx, writer, opts.BackupDir, opts.Version, opts.Now())
			if err != nil {
				return fail(fmt.Errorf("not migrating: the copy before migrating failed: %w", err))
			}
			opts.Log.Info("database copied before migrating", "copy", copyPath,
				"from_schema", highest, "to_schema", all[len(all)-1].version, "migrations", migrationNames(todo))
		}
		opts.Log.Info("migrating database", "from_schema", highest, "to_schema", all[len(all)-1].version)
	}
	s, err := openMigrated(ctx, path, writer)
	if err != nil {
		return nil, err
	}
	// What a migration has to say, said by the start that ran it.
	for _, m := range todo {
		if m.version == renameMigration {
			s.logTemplateRenames(ctx, opts.Log)
		}
	}
	return s, nil
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// backupBeforeMigrating writes the copy and keeps the newest KeepBackups.
func backupBeforeMigrating(ctx context.Context, db *sql.DB, dir, version string, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	v := strings.Trim(unsafeName.ReplaceAllString(version, "-"), "-.")
	if v == "" {
		v = "unknown"
	}
	dest := filepath.Join(dir, fmt.Sprintf("skirl-before-%s-%s.db", v, now.UTC().Format("20060102T150405Z")))
	if err := vacuumInto(ctx, db, dest); err != nil {
		return "", err
	}
	if err := pruneBackups(dir, KeepBackups); err != nil {
		return dest, fmt.Errorf("prune old copies: %w", err)
	}
	return dest, nil
}

// vacuumInto writes a consistent copy of db's database to dest (which must
// not exist): one read transaction, so writers elsewhere do not tear it.
// The copy is readable by its owner only: it holds password hashes and the
// push keys.
func vacuumInto(ctx context.Context, db *sql.DB, dest string) error {
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("%s already exists", dest)
	}
	// Create it 0600 first, so it is never readable by others, even briefly.
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: a path the caller chose
	if err != nil {
		return err
	}
	_ = f.Close()
	if _, err := db.ExecContext(ctx, `VACUUM INTO $1`, dest); err != nil {
		_ = os.Remove(dest)
		return fmt.Errorf("copy database: %w", err)
	}
	return os.Chmod(dest, 0o600)
}

// pruneBackups removes all but the newest keep pre-migration copies.
func pruneBackups(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	type copyFile struct {
		name string
		mod  time.Time
	}
	var copies []copyFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "skirl-before-") || !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		copies = append(copies, copyFile{e.Name(), info.ModTime()})
	}
	sort.Slice(copies, func(i, j int) bool {
		if !copies[i].mod.Equal(copies[j].mod) {
			return copies[i].mod.After(copies[j].mod)
		}
		return copies[i].name > copies[j].name
	})
	var errs []error
	for _, c := range copies[min(keep, len(copies)):] {
		errs = append(errs, os.Remove(filepath.Join(dir, c.name)))
	}
	return errors.Join(errs...)
}

// BackupDatabase writes a consistent copy of the SQLite database at src to
// dest, which must not exist. It works while a server is writing to src
// (one snapshot), applies no migrations and changes nothing in src.
func BackupDatabase(ctx context.Context, src, dest string) error {
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	db, err := sql.Open("sqlite", sqliteDSN(src, "busy_timeout(10000)"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	return vacuumInto(ctx, db, dest)
}

// CheckBackup checks a database before it is restored (SEC1 DATA5) and
// returns its schema version: first that it is exactly what Skirl's
// migrations make (CheckSchema: no trigger, view, index or table of anyone
// else's, the migrations it records and no other), then SQLite's own
// integrity check, which reads the full-text index too. It opens the file
// read-only with untrusted schema rules (no function a trigger, view or
// default names may run unless SQLite marks it harmless), and reads the
// schema before anything else, so nothing of the file's own runs. A
// database newer than this binary is a *NewerSchemaError.
func CheckBackup(ctx context.Context, path string) (int, error) {
	db, err := sql.Open("sqlite", sqliteDSN(path, "busy_timeout(10000)", "query_only(1)", "trusted_schema(0)"))
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema`).Scan(&n); err != nil {
		return 0, fmt.Errorf("%s is not a readable SQLite database: %w", path, err)
	}
	version, err := CheckSchema(ctx, db)
	if err != nil {
		if IsNewerSchema(err) {
			return version, err
		}
		return version, fmt.Errorf("%s is not a database Skirl made: %w", path, err)
	}
	var ok string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&ok); err != nil {
		return 0, fmt.Errorf("%s is not a readable SQLite database: %w", path, err)
	}
	if ok != "ok" {
		return 0, fmt.Errorf("%s failed SQLite's integrity check: %s", path, ok)
	}
	return version, nil
}

// InspectDatabase checks that path is a sound Skirl database (SQLite's own
// integrity check) and returns its schema version.
func InspectDatabase(ctx context.Context, path string) (int, error) {
	db, err := sql.Open("sqlite", sqliteDSN(path, "busy_timeout(10000)", "query_only(1)"))
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	var ok string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&ok); err != nil {
		return 0, fmt.Errorf("%s is not a readable SQLite database: %w", path, err)
	}
	if ok != "ok" {
		return 0, fmt.Errorf("%s failed SQLite's integrity check: %s", path, ok)
	}
	_, highest, fresh, err := schemaState(ctx, db)
	if err != nil {
		return 0, err
	}
	if fresh {
		return 0, fmt.Errorf("%s is not a Skirl database (no migrations recorded)", path)
	}
	return highest, nil
}
