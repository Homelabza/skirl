// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
)

// The access epoch (migration 0034; SEC3, AUTHZ4): a number the database
// raises, in the same transaction, whenever a change may take access away
// from someone, whichever process made it. The server watches it to end
// open streams at once (internal/api/streams_access.go).

// AccessEpoch reads the access epoch as committed now.
func (s *SQLite) AccessEpoch(ctx context.Context) (int64, error) {
	var n int64
	err := s.reader.QueryRowContext(ctx, `SELECT n FROM access_epoch LIMIT 1`).Scan(&n)
	return n, err
}

// DataVersion is SQLite's PRAGMA data_version on a connection of the
// store's own: it changes whenever another connection, of this process or
// of another one (the skirl commands), has committed to the database since
// the last call (https://www.sqlite.org/pragma.html#pragma_data_version).
// Only a change matters; the value means nothing across connections. It
// reads no table, so asking a few times a second costs next to nothing
// (BenchmarkAccessPoll).
func (s *SQLite) DataVersion(ctx context.Context) (int64, error) {
	s.watch.mu.Lock()
	defer s.watch.mu.Unlock()
	if s.watch.conn == nil {
		if s.watch.db == nil {
			db, err := sql.Open("sqlite", sqliteDSN(s.path, "busy_timeout(5000)", "query_only(1)"))
			if err != nil {
				return 0, fmt.Errorf("open %s: %w", s.path, err)
			}
			db.SetMaxOpenConns(1)
			s.watch.db = db
		}
		conn, err := s.watch.db.Conn(ctx)
		if err != nil {
			return 0, err
		}
		s.watch.conn = conn
	}
	var v int64
	if err := s.watch.conn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&v); err != nil {
		// A connection that failed is not asked again: the next call opens
		// another (whose first answer differs, which costs one read of the
		// epoch).
		_ = s.watch.conn.Close()
		s.watch.conn = nil
		return 0, err
	}
	return v, nil
}

// accessWatch is DataVersion's connection: one, kept open, because the
// value it answers is that connection's.
type accessWatch struct {
	mu   sync.Mutex
	db   *sql.DB
	conn *sql.Conn
}

func (w *accessWatch) close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.conn != nil {
		_ = w.conn.Close()
		w.conn = nil
	}
	if w.db == nil {
		return nil
	}
	err := w.db.Close()
	w.db = nil
	return err
}
