// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var migrationName = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)

type migration struct {
	version int
	name    string
	sql     string
}

// SchemaVersion is the highest migration this binary carries: the schema
// version of a database it has opened.
func SchemaVersion() int {
	all, err := embeddedMigrations()
	if err != nil || len(all) == 0 {
		return 0
	}
	return all[len(all)-1].version
}

// SchemaVersions lists the versions of the migrations this binary carries,
// in order. Numbers may have gaps: they are handed out in blocks.
func SchemaVersions() []int {
	all, err := embeddedMigrations()
	if err != nil {
		return nil
	}
	out := make([]int, len(all))
	for i, m := range all {
		out[i] = m.version
	}
	return out
}

func embeddedMigrations() ([]migration, error) {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil, err
	}
	return loadMigrations(sub)
}

// NewerSchemaError: the database was used by a newer release, whose
// migrations this binary does not have. Nothing is changed.
type NewerSchemaError struct {
	Database, Binary int
}

func (e *NewerSchemaError) Error() string {
	return fmt.Sprintf("the database has schema version %d, but this skirl carries only up to %d: a newer release of skirl has used it. "+
		"Run that release or a newer one; nothing was changed", e.Database, e.Binary)
}

// schemaState reads which migrations a database has: none (and fresh) for a
// new file. It writes nothing.
func schemaState(ctx context.Context, db *sql.DB) (applied map[int]bool, highest int, fresh bool, err error) {
	applied = make(map[int]bool)
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`).Scan(&n); err != nil {
		return nil, 0, false, fmt.Errorf("read schema: %w", err)
	}
	if n == 0 {
		return applied, 0, true, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, 0, false, fmt.Errorf("read schema: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, 0, false, fmt.Errorf("read schema: %w", err)
		}
		applied[v] = true
		highest = max(highest, v)
	}
	return applied, highest, len(applied) == 0, rows.Err()
}

// pending is the migrations a database has not had yet, in order. A database
// newer than this binary is a *NewerSchemaError.
func pending(all []migration, applied map[int]bool, highest int) ([]migration, error) {
	if len(all) > 0 && highest > all[len(all)-1].version {
		return nil, &NewerSchemaError{Database: highest, Binary: all[len(all)-1].version}
	}
	var out []migration
	for _, m := range all {
		if !applied[m.version] {
			out = append(out, m)
		}
	}
	return out, nil
}

// MigrationError names the migration that failed. The database is as it was
// before any of this run's migrations: they share one transaction.
type MigrationError struct {
	Name string
	Err  error
}

func (e *MigrationError) Error() string {
	return fmt.Sprintf("migration %s failed, the database is unchanged: %v", e.Name, e.Err)
}

func (e *MigrationError) Unwrap() error { return e.Err }

// IsNewerSchema reports a database used by a newer release.
func IsNewerSchema(err error) bool {
	var n *NewerSchemaError
	return errors.As(err, &n)
}

// migrationNames lists migrations by file name, for the log.
func migrationNames(ms []migration) string {
	names := make([]string, len(ms))
	for i, m := range ms {
		names[i] = m.name
	}
	return strings.Join(names, ", ")
}

func loadMigrations(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	var out []migration
	seen := make(map[int]string)
	for _, e := range entries {
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration %q: name must look like 0001_description.sql", e.Name())
		}
		v, _ := strconv.Atoi(m[1])
		if prev, dup := seen[v]; dup {
			return nil, fmt.Errorf("migrations %q and %q share version %d", prev, e.Name(), v)
		}
		seen[v] = e.Name()
		body, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, migration{version: v, name: e.Name(), sql: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

// migrate applies every pending migration, in version order, inside one
// transaction, and records each in schema_migrations. Running it again is a
// no-op. A database newer than this binary is refused rather than guessed at.
//
// It runs on one connection with foreign keys off, as SQLite's procedure
// for changing a table says (https://www.sqlite.org/lang_altertable.html#otheralter):
// a migration that rebuilds a table others refer to drops it, and with the
// keys on that would delete every row referring to it. Before committing,
// every foreign key is checked: a row that refers to nothing fails the run,
// which then changes nothing. The connection gets its setting back whatever
// happens (the writer pool has one connection, and it must never be left
// with the keys off).
func migrate(ctx context.Context, db *sql.DB, fsys fs.FS, now int64) error {
	all, err := loadMigrations(fsys)
	if err != nil {
		return err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer func() { _ = conn.Close() }()
	var keys int
	if err := conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&keys); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer restoreForeignKeys(conn, keys)
	return migrateOn(ctx, conn, all, now)
}

// restoreForeignKeys sets foreign_keys back to on (1) or off (0). If that
// fails, the connection is closed instead of handed back.
func restoreForeignKeys(conn *sql.Conn, on int) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = `+strconv.Itoa(on)); err != nil {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	}
}

func migrateOn(ctx context.Context, conn *sql.Conn, all []migration, now int64) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	applied := make(map[int]bool)
	rows, err := tx.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	highest := 0
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return fmt.Errorf("migrate: %w", err)
		}
		applied[v] = true
		highest = max(highest, v)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	todo, err := pending(all, applied, highest)
	if err != nil {
		return err
	}
	for _, m := range todo {
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			return &MigrationError{Name: m.name, Err: err}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, applied_at) VALUES ($1, $2)`, m.version, now); err != nil {
			return &MigrationError{Name: m.name, Err: err}
		}
	}
	if len(todo) > 0 {
		if err := foreignKeyCheck(ctx, tx); err != nil {
			return &MigrationError{Name: todo[len(todo)-1].name, Err: err}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

// foreignKeyCheck fails when any row refers to a row that does not exist,
// naming the tables and how many rows.
func foreignKeyCheck(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("foreign key check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	type pair struct{ table, parent string }
	found := map[pair]int{}
	for rows.Next() {
		var p pair
		var rowid sql.NullInt64
		var fk int
		if err := rows.Scan(&p.table, &rowid, &p.parent, &fk); err != nil {
			return fmt.Errorf("foreign key check: %w", err)
		}
		found[p]++
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("foreign key check: %w", err)
	}
	if len(found) == 0 {
		return nil
	}
	out := make([]string, 0, len(found))
	for p, n := range found {
		out = append(out, fmt.Sprintf("%d rows of %s refer to %s rows that do not exist", n, p.table, p.parent))
	}
	sort.Strings(out)
	return fmt.Errorf("foreign key check: %s", strings.Join(out, "; "))
}
