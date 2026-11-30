// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// orphanAfter is how long a file may wait for its message: a publish
// stores the file first, the message after.
const orphanAfter = 60 * 60

// fileAlive is the condition for a file that may be served: unexpired, and
// its message stored (or never meant to be: Cache: no).
const fileAlive = `f.expires > $3 AND (f.cached = 0 OR EXISTS (SELECT 1 FROM messages m WHERE m.id = f.message_id))`

// InsertFile stores a file's row, and the topic it was sent to.
func (s *SQLite) InsertFile(ctx context.Context, f File) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO attachments (id, workspace_id, message_id, cached, owner, user_id, name, type, size, expires, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		f.ID, f.WorkspaceID, f.MessageID, f.Cached, f.Owner, nullInt(f.UserID), f.Name, f.Type, f.Size, f.Expires, f.CreatedAt); err != nil {
		return err
	}
	if f.TopicID != 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO attachment_topics (file_id, topic_id) VALUES ($1, $2)`, f.ID, f.TopicID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// FileTopic is the topic of a file: the one recorded when it was stored,
// else its stored message's.
func (s *SQLite) FileTopic(ctx context.Context, workspaceID int64, id string) (Topic, error) {
	return scanTopic(s.reader.QueryRowContext(ctx, topicSelect+` WHERE t.workspace_id = $1 AND t.id = COALESCE(
		(SELECT topic_id FROM attachment_topics WHERE file_id = $2),
		(SELECT m.topic_id FROM attachments f JOIN messages m ON m.id = f.message_id WHERE f.id = $2))`, workspaceID, id))
}

const fileCols = `f.id, f.workspace_id, f.message_id, f.cached, f.owner, COALESCE(f.user_id, 0), f.name, f.type, f.size, f.expires, f.created_at`

func scanFile(row interface{ Scan(...any) error }) (File, error) {
	var f File
	err := row.Scan(&f.ID, &f.WorkspaceID, &f.MessageID, &f.Cached, &f.Owner, &f.UserID, &f.Name, &f.Type, &f.Size, &f.Expires, &f.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return File{}, ErrNotFound
	}
	return f, err
}

// FileByID returns a file that may be served now.
func (s *SQLite) FileByID(ctx context.Context, workspaceID int64, id string, now int64) (File, error) {
	return scanFile(s.reader.QueryRowContext(ctx, `SELECT `+fileCols+` FROM attachments f
		WHERE f.workspace_id = $1 AND f.id = $2 AND `+fileAlive, workspaceID, id, now))
}

// FileUsage is the size of a visitor's unexpired files, and the server's.
func (s *SQLite) FileUsage(ctx context.Context, workspaceID int64, owner string, now int64) (int64, int64, error) {
	var visitor, total int64
	err := s.reader.QueryRowContext(ctx, `SELECT
			COALESCE(SUM(CASE WHEN owner = $2 THEN size ELSE 0 END), 0), COALESCE(SUM(size), 0)
		FROM attachments WHERE workspace_id = $1 AND expires > $3`, workspaceID, owner, now).Scan(&visitor, &total)
	return visitor, total, err
}

// DeadFiles lists files that expired, or whose stored message is gone.
func (s *SQLite) DeadFiles(ctx context.Context, now int64) ([]File, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+fileCols+` FROM attachments f
		WHERE f.expires <= $1
		   OR (f.cached = 1 AND f.created_at <= $2 AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.id = f.message_id))`,
		now, now-orphanAfter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteFiles removes files' rows.
func (s *SQLite) DeleteFiles(ctx context.Context, ids []string) error {
	for chunk := range slices.Chunk(ids, 400) {
		var a args
		ph := make([]string, len(chunk))
		for i, id := range chunk {
			ph[i] = a.add(id)
		}
		//nolint:gosec // G202: only $N placeholders are concatenated
		if _, err := s.writer.ExecContext(ctx, `DELETE FROM attachments WHERE id IN (`+joinComma(ph)+`)`, a...); err != nil {
			return err
		}
	}
	return nil
}

// FileIDs lists every stored file's id.
func (s *SQLite) FileIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT id FROM attachments`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func joinComma(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ", "
		}
		out += v
	}
	return out
}
