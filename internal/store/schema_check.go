// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// A database restored from a backup must be one Skirl's own migrations
// made (SEC1 DATA5): a backup someone else could write might carry a
// trigger, a view or an index of theirs, which the server would then run
// with every insert or query (the review's trigger made an admin on the
// owner's next sign-in). CheckSchema compares the database's schema with
// the one this binary's migrations make, object by object, for the
// migrations the database records.

// schemaObject is one row of sqlite_schema: what it is, its name, the table
// it belongs to and the statement that made it (empty for an index SQLite
// makes itself, for a UNIQUE or PRIMARY KEY constraint).
type schemaObject struct {
	Type, Name, Table, SQL string
}

func (o schemaObject) String() string { return o.Type + " " + o.Name }

// SchemaMismatchError lists what a database has that the migrations do not
// make, and what they make that it lacks or has otherwise.
type SchemaMismatchError struct {
	Version int
	Extra   []string // objects the migrations do not make
	Missing []string // objects they make that the database does not have
	Changed []string // objects of the same name made by another statement
	Other   []string // anything else: migrations, encoding, header values
}

func (e *SchemaMismatchError) Error() string {
	var parts []string
	add := func(what string, names []string) {
		if len(names) > 0 {
			parts = append(parts, what+" "+strings.Join(names, ", "))
		}
	}
	add("it has", e.Extra)
	add("it lacks", e.Missing)
	add("it has another definition of", e.Changed)
	parts = append(parts, e.Other...)
	return fmt.Sprintf("its schema is not the one Skirl's migrations make at version %d: %s", e.Version, strings.Join(parts, "; "))
}

// querier is what reading a schema needs: a *sql.DB or a *sql.Conn.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// schemaFacts is what is compared: every object, and the values in the
// file's header Skirl's own databases have (text encoding, user version,
// application id).
type schemaFacts struct {
	objects map[string]schemaObject
	header  map[string]string
	fts     map[string]string // ftsConfig of each full-text index (expectedSchema)
}

// ftsTables are the names of the full-text indexes among objects.
func (f schemaFacts) ftsTables() []string {
	var out []string
	for _, o := range f.objects {
		if o.Type == "table" && strings.Contains(strings.ToLower(o.SQL), "using fts5") {
			out = append(out, o.Name)
		}
	}
	sort.Strings(out)
	return out
}

func readSchema(ctx context.Context, q querier) (schemaFacts, error) {
	f := schemaFacts{objects: map[string]schemaObject{}, header: map[string]string{}}
	rows, err := q.QueryContext(ctx, `SELECT type, name, tbl_name, COALESCE(sql, '') FROM sqlite_schema`)
	if err != nil {
		return f, fmt.Errorf("read schema: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var o schemaObject
		if err := rows.Scan(&o.Type, &o.Name, &o.Table, &o.SQL); err != nil {
			return f, fmt.Errorf("read schema: %w", err)
		}
		f.objects[o.String()] = o
	}
	if err := rows.Err(); err != nil {
		return f, fmt.Errorf("read schema: %w", err)
	}
	for _, p := range []string{"encoding", "user_version", "application_id"} {
		var v string
		if err := q.QueryRowContext(ctx, `PRAGMA `+p).Scan(&v); err != nil {
			return f, fmt.Errorf("read schema: %w", err)
		}
		f.header[p] = v
	}
	return f, nil
}

// ftsConfig is what a full-text index is set to (its _config shadow table:
// the format version, and secure-delete, which makes a deleted message's
// words go from the index file too, SEC2 DATA1), as "key=value" lines.
// name is one of the migrations' own virtual tables.
func ftsConfig(ctx context.Context, q querier, name string) (string, error) {
	rows, err := q.QueryContext(ctx, `SELECT k, v FROM "`+name+`_config" ORDER BY k`)
	if err != nil {
		return "", fmt.Errorf("read %s's settings: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	var b strings.Builder
	for rows.Next() {
		var k, v any
		if err := rows.Scan(&k, &v); err != nil {
			return "", fmt.Errorf("read %s's settings: %w", name, err)
		}
		fmt.Fprintf(&b, "%v=%v\n", k, v)
	}
	return b.String(), rows.Err()
}

// sameFTS says whether a full-text index set as got is what the migrations
// set as want. With secure-delete on (0022), FTS5 raises the index's file
// format from 4 to 5 the first time it removes a row, that is once a
// message is deleted, replaced or expires (https://sqlite.org/fts5.html,
// 6.13, "The 'secure-delete' Configuration Option"): every server's
// database comes to it, while the migrations alone leave 4.
func sameFTS(got, want string) bool {
	return got == want || (strings.Contains(want, "secure-delete=1\n") && got == strings.Replace(want, "version=4\n", "version=5\n", 1))
}

// expectedSchemas caches what the migrations make, by version: making it
// runs them all on an empty database in memory.
var expectedSchemas sync.Map // int -> schemaFacts

// expectedSchema is what this binary's migrations up to version make on an
// empty database.
func expectedSchema(ctx context.Context, version int) (schemaFacts, error) {
	if f, ok := expectedSchemas.Load(version); ok {
		return f.(schemaFacts), nil
	}
	all, err := embeddedMigrations()
	if err != nil {
		return schemaFacts{}, err
	}
	var upTo []migration
	for _, m := range all {
		if m.version <= version {
			upTo = append(upTo, m)
		}
	}
	db, err := sql.Open("sqlite", "file:skirl-expected-schema?mode=memory")
	if err != nil {
		return schemaFacts{}, err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		return schemaFacts{}, err
	}
	defer func() { _ = conn.Close() }()
	// As migrate runs them: one connection, foreign keys off.
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return schemaFacts{}, err
	}
	if err := migrateOn(ctx, conn, upTo, 0); err != nil {
		return schemaFacts{}, err
	}
	f, err := readSchema(ctx, conn)
	if err != nil {
		return schemaFacts{}, err
	}
	f.fts = map[string]string{}
	for _, name := range f.ftsTables() {
		if f.fts[name], err = ftsConfig(ctx, conn, name); err != nil {
			return schemaFacts{}, err
		}
	}
	expectedSchemas.Store(version, f)
	return f, nil
}

// CheckSchema reports a *SchemaMismatchError unless the database db is
// exactly what this binary's migrations make for the migrations it
// records: the same migrations (every one this binary carries up to the
// newest it records, and no other), every table, index, trigger and view,
// virtual tables and their shadow tables included, made by the same
// statement, and the same text encoding, user version and application id.
// A database newer than this binary is a *NewerSchemaError. It writes
// nothing and runs nothing of the database's own: it reads sqlite_schema,
// three header values and schema_migrations, which must be a table.
func CheckSchema(ctx context.Context, db querier) (int, error) {
	got, err := readSchema(ctx, db)
	if err != nil {
		return 0, err
	}
	if o, ok := got.objects["table schema_migrations"]; !ok || o.Table != "schema_migrations" {
		return 0, fmt.Errorf("not a Skirl database (no migrations recorded)")
	}
	applied := map[int]bool{}
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return 0, fmt.Errorf("read schema: %w", err)
	}
	highest := 0
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("read schema: %w", err)
		}
		applied[v] = true
		highest = max(highest, v)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("read schema: %w", err)
	}
	if len(applied) == 0 {
		return 0, fmt.Errorf("not a Skirl database (no migrations recorded)")
	}
	if highest > SchemaVersion() {
		return highest, &NewerSchemaError{Database: highest, Binary: SchemaVersion()}
	}
	mismatch := &SchemaMismatchError{Version: highest}
	known := map[int]bool{}
	for _, v := range SchemaVersions() {
		known[v] = true
		if v <= highest && !applied[v] {
			mismatch.Other = append(mismatch.Other, fmt.Sprintf("it does not record migration %d", v))
		}
	}
	for v := range applied {
		if !known[v] {
			mismatch.Other = append(mismatch.Other, fmt.Sprintf("it records migration %d, which no Skirl has", v))
		}
	}
	want, err := expectedSchema(ctx, highest)
	if err != nil {
		return highest, fmt.Errorf("make the expected schema: %w", err)
	}
	for k, o := range got.objects {
		w, ok := want.objects[k]
		switch {
		case !ok:
			mismatch.Extra = append(mismatch.Extra, k)
		case o != w:
			mismatch.Changed = append(mismatch.Changed, k)
		}
	}
	for k := range want.objects {
		if _, ok := got.objects[k]; !ok {
			mismatch.Missing = append(mismatch.Missing, k)
		}
	}
	for _, p := range []string{"encoding", "user_version", "application_id"} {
		if got.header[p] != want.header[p] {
			mismatch.Other = append(mismatch.Other, fmt.Sprintf("its %s is %s, not %s", p, got.header[p], want.header[p]))
		}
	}
	// A full-text index set otherwise than the migrations set it (with
	// secure-delete off, say). Read only once every object is the
	// migrations' own, so the names are theirs.
	if len(mismatch.Extra)+len(mismatch.Missing)+len(mismatch.Changed) == 0 {
		for _, name := range want.ftsTables() {
			cfg, err := ftsConfig(ctx, db, name)
			if err != nil {
				return highest, err
			}
			if !sameFTS(cfg, want.fts[name]) {
				mismatch.Other = append(mismatch.Other, fmt.Sprintf("its full-text index %s is set otherwise (%s)",
					name, strings.TrimSpace(strings.ReplaceAll(cfg, "\n", " "))))
			}
		}
	}
	if len(mismatch.Extra)+len(mismatch.Missing)+len(mismatch.Changed)+len(mismatch.Other) == 0 {
		return highest, nil
	}
	for _, l := range [][]string{mismatch.Extra, mismatch.Missing, mismatch.Changed, mismatch.Other} {
		sort.Strings(l)
	}
	return highest, mismatch
}
