// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
)

// Sessions from 1.0.0-test.12 on (migration 0020): their kind, the last
// time the person used them, a new id after the password is entered again,
// and the person's own "Lock after".

// SessionActive records use: the lock counts from now. A session without
// a kind gets none here (ClassifySession gives it one).
func (s *SQLite) SessionActive(ctx context.Context, idHash string, now int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE session_state SET last_active_at = $1 WHERE id_hash = $2`, now, idHash); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET last_seen_at = $1 WHERE id_hash = $2`, now, idHash); err != nil {
		return err
	}
	return tx.Commit()
}

// SessionSeen records a request of any kind (a shared computer's session
// ends once its browser has been gone a while).
func (s *SQLite) SessionSeen(ctx context.Context, idHash string, now int64) error {
	_, err := s.writer.ExecContext(ctx, `UPDATE sessions SET last_seen_at = $1 WHERE id_hash = $2`, now, idHash)
	return err
}

// ClassifySession gives a session made before 1.0.0-test.12 its kind and
// its end, and counts its use from now. It does nothing to a session that
// has a kind: a kind is never changed.
func (s *SQLite) ClassifySession(ctx context.Context, idHash, kind string, now, expires int64) (bool, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `INSERT INTO session_state (id_hash, kind, last_active_at)
		SELECT id_hash, $2, $3 FROM sessions WHERE id_hash = $1 ON CONFLICT (id_hash) DO NOTHING`, idHash, kind, now)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET expires_at = $1, last_seen_at = $2 WHERE id_hash = $3`, expires, now, idHash); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// RotateSession replaces the session's id: its state and its devices
// follow (ON UPDATE CASCADE). Use is recorded at now.
func (s *SQLite) RotateSession(ctx context.Context, oldHash, newHash string, now int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE sessions SET id_hash = $1, last_seen_at = $2 WHERE id_hash = $3`, newHash, now, oldHash)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE session_state SET last_active_at = $1 WHERE id_hash = $2`, now, newHash); err != nil {
		return err
	}
	return tx.Commit()
}

// ListSessions lists the user's sessions with the labels of the devices
// each set up, newest first.
func (s *SQLite) ListSessions(ctx context.Context, userID int64) ([]SessionView, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+sessionCols+`
		FROM sessions s LEFT JOIN session_state st ON st.id_hash = s.id_hash
		WHERE s.user_id = $1 ORDER BY s.created_at DESC, s.id_hash`, userID)
	if err != nil {
		return nil, err
	}
	var out []SessionView
	at := map[string]int{}
	for rows.Next() {
		var v SessionView
		if err := rows.Scan(sessionDest(&v.Session)...); err != nil {
			_ = rows.Close()
			return nil, err
		}
		at[v.IDHash] = len(out)
		out = append(out, v)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	drows, err := s.reader.QueryContext(ctx, `SELECT ds.session_hash, d.label FROM device_sessions ds
		JOIN devices d ON d.id = ds.device_id WHERE d.user_id = $1 ORDER BY d.id`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = drows.Close() }()
	for drows.Next() {
		var hash, label string
		if err := drows.Scan(&hash, &label); err != nil {
			return nil, err
		}
		if i, ok := at[hash]; ok {
			out[i].Devices = append(out[i].Devices, label)
		}
	}
	return out, drows.Err()
}

// SetLockAfter stores the person's own "Lock after"; 0 removes it.
func (s *SQLite) SetLockAfter(ctx context.Context, userID, seconds int64) error {
	if seconds == 0 {
		_, err := s.writer.ExecContext(ctx, `DELETE FROM sign_in_prefs WHERE user_id = $1`, userID)
		return err
	}
	_, err := s.writer.ExecContext(ctx, `INSERT INTO sign_in_prefs (user_id, lock_after) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET lock_after = excluded.lock_after`, userID, seconds)
	return err
}
