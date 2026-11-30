// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
)

// Template is a custom message template (docs/specs/M6c.md, section 3).
// A nil part is not set; Actions and Events are JSON lists.
type Template struct {
	Name                     string
	Title, Message, Priority *string
	Tags, Click, SequenceID  *string
	Event                    *string
	Actions, Events          string
	Reply                    string
	UpdatedAt                int64
	UpdatedBy                string // the user's name, or "" when gone
}

const templateCols = `t.name, t.title, t.message, t.priority, t.tags, t.click, t.sequence_id, t.event, t.actions, t.events, t.reply,
	t.updated_at, COALESCE(u.username, '')`

func scanTemplate(row interface{ Scan(...any) error }) (Template, error) {
	var t Template
	var title, message, priority, tags, click, seq, event sql.NullString
	err := row.Scan(&t.Name, &title, &message, &priority, &tags, &click, &seq, &event, &t.Actions, &t.Events, &t.Reply, &t.UpdatedAt, &t.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return Template{}, ErrNotFound
	}
	for _, p := range []struct {
		src sql.NullString
		dst **string
	}{{title, &t.Title}, {message, &t.Message}, {priority, &t.Priority}, {tags, &t.Tags}, {click, &t.Click}, {seq, &t.SequenceID}, {event, &t.Event}} {
		if p.src.Valid {
			v := p.src.String
			*p.dst = &v
		}
	}
	return t, err
}

// Templates lists the workspace's custom templates by name.
func (s *SQLite) Templates(ctx context.Context, workspaceID int64) ([]Template, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+templateCols+` FROM templates t LEFT JOIN users u ON u.id = t.updated_by
		WHERE t.workspace_id = $1 ORDER BY t.name`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Template
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TemplateByName returns a custom template, or ErrNotFound.
func (s *SQLite) TemplateByName(ctx context.Context, workspaceID int64, name string) (Template, error) {
	return scanTemplate(s.reader.QueryRowContext(ctx, `SELECT `+templateCols+` FROM templates t LEFT JOIN users u ON u.id = t.updated_by
		WHERE t.workspace_id = $1 AND t.name = $2`, workspaceID, name))
}

// PutTemplate stores a custom template, replacing one of that name; userID
// (0: none) made the change at now. It reports whether it was new.
func (s *SQLite) PutTemplate(ctx context.Context, workspaceID int64, t Template, userID, now int64) (bool, error) {
	var exists bool
	if err := s.writer.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM templates WHERE workspace_id = $1 AND name = $2)`, workspaceID, t.Name).Scan(&exists); err != nil {
		return false, err
	}
	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO templates (workspace_id, name, title, message, priority, tags, click, sequence_id, event, actions, events, reply, updated_at, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (workspace_id, name) DO UPDATE SET title = excluded.title, message = excluded.message,
			priority = excluded.priority, tags = excluded.tags, click = excluded.click, sequence_id = excluded.sequence_id,
			event = excluded.event, actions = excluded.actions, events = excluded.events, reply = excluded.reply,
			updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		workspaceID, t.Name, t.Title, t.Message, t.Priority, t.Tags, t.Click, t.SequenceID, t.Event, t.Actions, t.Events, t.Reply, now, nullInt(userID))
	return !exists, err
}

// DeleteTemplate removes a custom template; false if there was none.
func (s *SQLite) DeleteTemplate(ctx context.Context, workspaceID int64, name string) (bool, error) {
	res, err := s.writer.ExecContext(ctx, `DELETE FROM templates WHERE workspace_id = $1 AND name = $2`, workspaceID, name)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
