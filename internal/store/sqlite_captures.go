// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
)

// Captures keep what "Listen for a real message" caught
// (docs/specs/T1b.md, section 2; migrations/0012_captures.sql).

// Captured is a webhook body a topic received while it was listening.
type Captured struct {
	ID          int64
	ReceivedAt  int64
	ContentType string
	Body        []byte
}

// Capture limits: what one topic keeps, and for how long.
const (
	CaptureKeep    = 5
	CaptureMaxBody = 64 * 1024
	CaptureTTL     = 24 * 60 * 60 // seconds a body is kept
	CaptureListen  = 15 * 60      // seconds capture stays on
)

// CaptureStore is the capture of webhook bodies.
type CaptureStore interface {
	// StartCapture turns capture on for a topic until until.
	StartCapture(ctx context.Context, topicID, until, userID int64) error
	// ForgetCapture turns it off and deletes what it caught.
	ForgetCapture(ctx context.Context, topicID int64) error
	// Capture is until when a topic listens (0: not) and what it caught, oldest first.
	Capture(ctx context.Context, topicID int64) (int64, []Captured, error)
	// CapturesOn lists the topics listening at now, and until when.
	CapturesOn(ctx context.Context, now int64) (map[int64]int64, error)
	// AddCaptured keeps a body if the topic is listening at now, and only
	// the CaptureKeep most recent; it reports whether it was kept.
	AddCaptured(ctx context.Context, topicID, now int64, contentType string, body []byte) (bool, error)
	// DeleteOldCaptures deletes bodies received before before, and ended captures that hold none.
	DeleteOldCaptures(ctx context.Context, before, now int64) (int64, error)
}

// StartCapture turns capture on for a topic until until.
func (s *SQLite) StartCapture(ctx context.Context, topicID, until, userID int64) error {
	var by any
	if userID != 0 {
		by = userID
	}
	_, err := s.writer.ExecContext(ctx, `INSERT INTO topic_captures (topic_id, listen_until, started_by) VALUES ($1, $2, $3)
		ON CONFLICT (topic_id) DO UPDATE SET listen_until = excluded.listen_until, started_by = excluded.started_by`, topicID, until, by)
	return err
}

// ForgetCapture turns capture off and deletes what it caught.
func (s *SQLite) ForgetCapture(ctx context.Context, topicID int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM captured_bodies WHERE topic_id = $1`, topicID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM topic_captures WHERE topic_id = $1`, topicID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.forget(ctx) // webhook bodies often hold secrets
	return nil
}

// Capture is until when a topic listens (0: not) and what it caught.
func (s *SQLite) Capture(ctx context.Context, topicID int64) (int64, []Captured, error) {
	var until int64
	err := s.reader.QueryRowContext(ctx, `SELECT listen_until FROM topic_captures WHERE topic_id = $1`, topicID).Scan(&until)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, err
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT id, received_at, content_type, body FROM captured_bodies
		WHERE topic_id = $1 ORDER BY id`, topicID)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var out []Captured
	for rows.Next() {
		var c Captured
		if err := rows.Scan(&c.ID, &c.ReceivedAt, &c.ContentType, &c.Body); err != nil {
			return 0, nil, err
		}
		out = append(out, c)
	}
	return until, out, rows.Err()
}

// CapturesOn lists the topics listening at now, and until when.
func (s *SQLite) CapturesOn(ctx context.Context, now int64) (map[int64]int64, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT topic_id, listen_until FROM topic_captures WHERE listen_until > $1`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, until int64
		if err := rows.Scan(&id, &until); err != nil {
			return nil, err
		}
		out[id] = until
	}
	return out, rows.Err()
}

// AddCaptured keeps a body if the topic listens at now; past CaptureKeep
// the oldest goes, so the most recent are kept (docs/specs/T3.md, D11).
func (s *SQLite) AddCaptured(ctx context.Context, topicID, now int64, contentType string, body []byte) (bool, error) {
	if len(body) > CaptureMaxBody {
		return false, nil
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `INSERT INTO captured_bodies (topic_id, received_at, content_type, body)
		SELECT $1, $2, $3, $4
		WHERE EXISTS (SELECT 1 FROM topic_captures WHERE topic_id = $1 AND listen_until > $2)`, topicID, now, contentType, body)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM captured_bodies WHERE topic_id = $1 AND id NOT IN
		(SELECT id FROM captured_bodies WHERE topic_id = $1 ORDER BY id DESC LIMIT $2)`, topicID, CaptureKeep); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// DeleteOldCaptures deletes bodies received before before, and ended
// captures that hold none.
func (s *SQLite) DeleteOldCaptures(ctx context.Context, before, now int64) (int64, error) {
	res, err := s.writer.ExecContext(ctx, `DELETE FROM captured_bodies WHERE received_at < $1`, before)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	_, err = s.writer.ExecContext(ctx, `DELETE FROM topic_captures WHERE listen_until <= $1
		AND NOT EXISTS (SELECT 1 FROM captured_bodies b WHERE b.topic_id = topic_captures.topic_id)`, now)
	if n > 0 {
		s.forget(ctx)
	}
	return n, err
}
