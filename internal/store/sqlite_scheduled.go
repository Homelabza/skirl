// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"

	"encoding/json"
)

// Scheduled delivery (docs/specs/M6b.md, section 2).

// DueMessages lists scheduled messages whose time has come, oldest first.
func (s *SQLite) DueMessages(ctx context.Context, now int64, limit int) ([]*Message, error) {
	var a args
	return s.query(ctx, `SELECT `+messageColumns+` FROM messages m JOIN topics t ON t.id = m.topic_id
		WHERE m.scheduled = 1 AND m.time <= `+a.add(now)+` ORDER BY m.time, m.seq LIMIT `+a.add(limit), a)
}

// DeliverScheduled stores a due message again as delivered, with a new seq,
// in one transaction: it is delivered once, even across a restart. It is
// grouped then, at its time (RC7).
// ErrNotFound if it is no longer waiting (cancelled, replaced, or
// delivered already).
func (s *SQLite) DeliverScheduled(ctx context.Context, m *Message) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE id = $1 AND scheduled = 1`, m.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	tags, err := json.Marshal(nonNil(m.Tags))
	if err != nil {
		return err
	}
	actions := string(m.Actions)
	if actions == "" {
		actions = "[]"
	}
	attachment, err := encodeAttachment(m.Attachment)
	if err != nil {
		return err
	}
	var priority any
	if m.Priority != 0 {
		priority = m.Priority
	}
	delivered := *m
	delivered.Scheduled = false
	// Its sender, as repeats count them: who claimed its own id as a
	// sequence when it was published (the row does not keep it).
	if delivered.GroupSender == "" && delivered.SequenceID == "" {
		if delivered.GroupSender, err = sequenceSender(ctx, tx, m.TopicID, m.ID); err != nil {
			return err
		}
	}
	if err := insertMessage(ctx, tx, &delivered, priority, string(tags), actions, attachment); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	*m = delivered
	return nil
}

// ScheduledInTopic lists a topic's messages waiting for their time, soonest first.
func (s *SQLite) ScheduledInTopic(ctx context.Context, workspaceID, topicID int64) ([]*Message, error) {
	var a args
	return s.query(ctx, `SELECT `+messageColumns+` FROM messages m JOIN topics t ON t.id = m.topic_id
		WHERE m.workspace_id = `+a.add(workspaceID)+` AND m.topic_id = `+a.add(topicID)+` AND m.scheduled = 1
		ORDER BY m.time, m.seq`, a)
}

// CancelScheduled removes a message that has not come due yet.
// ErrNotFound if it is not waiting in that topic.
func (s *SQLite) CancelScheduled(ctx context.Context, workspaceID, topicID int64, id string) error {
	res, err := s.writer.ExecContext(ctx, `DELETE FROM messages WHERE workspace_id = $1 AND topic_id = $2 AND id = $3 AND scheduled = 1`,
		workspaceID, topicID, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	s.forget(ctx)
	return nil
}
