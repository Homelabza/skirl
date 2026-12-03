// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// queryer is what both *sql.DB and *sql.Tx offer.
type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

const (
	// The grouping of a topic without a row is DefaultGrouping (on, 15
	// minutes): every topic made before 1.0.0-rc.7.
	topicCols = `t.id, t.workspace_id, t.name, t.display_name, t.visibility, t.retention_days,
	t.created_at, COALESCE(t.created_by, 0), COALESCE(cu.username, ''),
	CASE WHEN tk.topic_id IS NULL THEN COALESCE(t.created_by, 0) ELSE 0 END,
	tk.topic_id IS NULL AND COALESCE(cu.role, '') = 'admin',
	COALESCE(tg.repeats, 1), COALESCE(tg.quiet_minutes, 15)`
	topicFrom = ` FROM topics t LEFT JOIN users cu ON cu.id = t.created_by
	LEFT JOIN topics_taken_over tk ON tk.topic_id = t.id
	LEFT JOIN topic_grouping tg ON tg.topic_id = t.id`
	topicSelect = `SELECT ` + topicCols + topicFrom
	// topicGrantSelect adds the grant of the user bound to $2.
	topicGrantSelect = `SELECT ` + topicCols + `, a.can_read, a.can_publish` + topicFrom + `
	LEFT JOIN topic_access a ON a.topic_id = t.id AND a.user_id = $2`
)

func scanTopic(row interface{ Scan(...any) error }, extra ...any) (Topic, error) {
	var t Topic
	dest := append([]any{&t.ID, &t.WorkspaceID, &t.Name, &t.DisplayName, &t.Visibility,
		&t.RetentionDays, &t.CreatedAt, &t.CreatedBy, &t.CreatedByName, &t.RunBy, &t.RunByAdmin,
		&t.Grouping.Repeats, &t.Grouping.QuietMinutes}, extra...)
	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return Topic{}, ErrNotFound
	}
	return t, err
}

func topicByName(ctx context.Context, q queryer, workspaceID int64, name string) (Topic, error) {
	return scanTopic(q.QueryRowContext(ctx,
		topicSelect+` WHERE t.workspace_id = $1 AND lower(t.name) = lower($2)`, workspaceID, name))
}

// TopicByName returns the topic with this name, compared case-insensitively.
func (s *SQLite) TopicByName(ctx context.Context, workspaceID int64, name string) (Topic, error) {
	return topicByName(ctx, s.reader, workspaceID, name)
}

// TopicForUser reads the topic and the user's grant in one query.
func (s *SQLite) TopicForUser(ctx context.Context, workspaceID int64, name string, userID int64) (Topic, Grant, error) {
	var g Grant
	t, err := scanTopic(s.reader.QueryRowContext(ctx, topicGrantSelect+`
		WHERE t.workspace_id = $1 AND lower(t.name) = lower($3)`,
		workspaceID, userID, name), &nullBool{&g.CanRead}, &nullBool{&g.CanPublish})
	if err != nil {
		return Topic{}, Grant{}, err
	}
	return t, g, nil
}

// CreateTopic inserts the topic (private unless t says otherwise), its
// grouping (t.Grouping, or DefaultGrouping when it is not set) and the
// creator's grant in one transaction. The grouping row is written whatever
// it says, so a later change of the admin's default never changes it.
func (s *SQLite) CreateTopic(ctx context.Context, t Topic, creatorID int64) (Topic, bool, error) {
	if t.RetentionDays <= 0 {
		t.RetentionDays = 30
	}
	if t.Visibility == "" {
		t.Visibility = VisibilityPrivate
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return Topic{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO topics (workspace_id, name, display_name, visibility, retention_days, created_at, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING RETURNING id`,
		t.WorkspaceID, t.Name, t.DisplayName, t.Visibility, t.RetentionDays, t.CreatedAt, nullInt(creatorID),
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		// Someone else created it first.
		existing, err := topicByName(ctx, tx, t.WorkspaceID, t.Name)
		return existing, false, err
	}
	if err != nil {
		return Topic{}, false, fmt.Errorf("create topic %q: %w", t.Name, err)
	}
	g := t.Grouping
	if g.QuietMinutes == 0 {
		g = DefaultGrouping
	}
	if err := setGrouping(ctx, tx, id, g); err != nil {
		return Topic{}, false, err
	}
	if creatorID != 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO topic_access (topic_id, user_id, can_read, can_publish) VALUES ($1, $2, 1, 1)`,
			id, creatorID); err != nil {
			return Topic{}, false, err
		}
		// The creator's inbox gets the topic, with its first message unread.
		if _, err := subscribe(ctx, tx, creatorID, id, true, t.CreatedAt); err != nil {
			return Topic{}, false, err
		}
	}
	created, err := scanTopic(tx.QueryRowContext(ctx, topicSelect+` WHERE t.id = $1`, id))
	if err != nil {
		return Topic{}, false, err
	}
	return created, true, tx.Commit()
}

// ListTopics lists every topic of the workspace by name.
func (s *SQLite) ListTopics(ctx context.Context, workspaceID int64) ([]Topic, error) {
	rows, err := s.reader.QueryContext(ctx, topicSelect+` WHERE t.workspace_id = $1 ORDER BY lower(t.name)`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Topic
	for rows.Next() {
		t, err := scanTopic(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListTopicsForUser lists the topics the user has a grant on, plus every
// topic that is not private.
func (s *SQLite) ListTopicsForUser(ctx context.Context, workspaceID, userID int64) ([]Topic, []Grant, error) {
	rows, err := s.reader.QueryContext(ctx, topicGrantSelect+`
		WHERE t.workspace_id = $1 AND (a.user_id IS NOT NULL OR t.visibility <> $3)
		ORDER BY lower(t.name)`, workspaceID, userID, VisibilityPrivate)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var topics []Topic
	var grants []Grant
	for rows.Next() {
		var g Grant
		t, err := scanTopic(rows, &nullBool{&g.CanRead}, &nullBool{&g.CanPublish})
		if err != nil {
			return nil, nil, err
		}
		topics, grants = append(topics, t), append(grants, g)
	}
	return topics, grants, rows.Err()
}

// UpdateTopic applies c and returns the topic as stored. A new grouping
// applies to messages published from then on.
func (s *SQLite) UpdateTopic(ctx context.Context, workspaceID, id int64, c TopicChange) (Topic, error) {
	var a args
	var sets []string
	if c.DisplayName != nil {
		sets = append(sets, `display_name = `+a.add(*c.DisplayName))
	}
	if c.Visibility != nil {
		sets = append(sets, `visibility = `+a.add(*c.Visibility))
	}
	if c.RetentionDays != nil {
		sets = append(sets, `retention_days = `+a.add(*c.RetentionDays))
	}
	if c.Grouping != nil {
		if err := s.setTopicGrouping(ctx, workspaceID, id, *c.Grouping); err != nil {
			return Topic{}, err
		}
	}
	if len(sets) > 0 {
		//nolint:gosec // G202: only fixed column names and $N placeholders are concatenated
		query := `UPDATE topics SET ` + strings.Join(sets, ", ") +
			` WHERE workspace_id = ` + a.add(workspaceID) + ` AND id = ` + a.add(id)
		res, err := s.writer.ExecContext(ctx, query, a...)
		if err != nil {
			return Topic{}, err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			if err == nil {
				err = ErrNotFound
			}
			return Topic{}, err
		}
	}
	return scanTopic(s.writer.QueryRowContext(ctx, topicSelect+` WHERE t.workspace_id = $1 AND t.id = $2`, workspaceID, id))
}

// SetGrant creates or replaces a user's grant on a topic. Gaining read
// access puts the topic in the user's inbox (messages stored so far count
// as read); losing it takes the topic out unless the user can still read it
// through its visibility or as an admin.
func (s *SQLite) SetGrant(ctx context.Context, topicID, userID int64, g Grant) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var before Grant
	err = tx.QueryRowContext(ctx, `SELECT can_read, can_publish FROM topic_access WHERE topic_id = $1 AND user_id = $2`,
		topicID, userID).Scan(&before.CanRead, &before.CanPublish)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	err = nil
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO topic_access (topic_id, user_id, can_read, can_publish) VALUES ($1, $2, $3, $4)
		ON CONFLICT (topic_id, user_id) DO UPDATE SET can_read = excluded.can_read, can_publish = excluded.can_publish`,
		topicID, userID, g.CanRead, g.CanPublish); err != nil {
		return err
	}
	switch {
	case g.CanRead && !before.CanRead:
		_, err = subscribe(ctx, tx, userID, topicID, false, 0)
	case !g.CanRead && before.CanRead:
		err = dropUnreadable(ctx, tx, userID, topicID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteGrant removes a user's grant; ErrNotFound if there was none. The
// topic leaves the user's inbox unless they can still read it (see SetGrant).
func (s *SQLite) DeleteGrant(ctx context.Context, topicID, userID int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM topic_access WHERE topic_id = $1 AND user_id = $2`, topicID, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	if err := dropUnreadable(ctx, tx, userID, topicID); err != nil {
		return err
	}
	return tx.Commit()
}

// TakeTopic records that the topic's creator no longer runs it.
func (s *SQLite) TakeTopic(ctx context.Context, topicID, by, at int64) error {
	_, err := s.writer.ExecContext(ctx,
		`INSERT INTO topics_taken_over (topic_id, taken_at, taken_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, topicID, at, by)
	return err
}

// ListGrants lists who has a grant on the topic, by username.
func (s *SQLite) ListGrants(ctx context.Context, topicID int64) ([]TopicGrant, error) {
	rows, err := s.reader.QueryContext(ctx, `
		SELECT a.user_id, u.username, u.display_name, a.can_read, a.can_publish
		FROM topic_access a JOIN users u ON u.id = a.user_id
		WHERE a.topic_id = $1 ORDER BY u.username`, topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopicGrant
	for rows.Next() {
		var g TopicGrant
		if err := rows.Scan(&g.UserID, &g.Username, &g.DisplayName, &g.CanRead, &g.CanPublish); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// nullBool scans a nullable integer column into a bool (NULL is false).
type nullBool struct{ b *bool }

func (n *nullBool) Scan(v any) error {
	var i sql.NullInt64
	if err := i.Scan(v); err != nil {
		return err
	}
	*n.b = i.Valid && i.Int64 != 0
	return nil
}

// nullInt stores 0 as NULL.
func nullInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// setGrouping stores a topic's grouping (topic_grouping).
func setGrouping(ctx context.Context, q queryer, topicID int64, g Grouping) error {
	_, err := q.ExecContext(ctx, `INSERT INTO topic_grouping (topic_id, repeats, quiet_minutes) VALUES ($1, $2, $3)
		ON CONFLICT (topic_id) DO UPDATE SET repeats = excluded.repeats, quiet_minutes = excluded.quiet_minutes`,
		topicID, g.Repeats, g.QuietMinutes)
	return err
}

// setTopicGrouping stores the grouping of a topic of the workspace;
// ErrNotFound if it has no such topic.
func (s *SQLite) setTopicGrouping(ctx context.Context, workspaceID, id int64, g Grouping) error {
	var n int
	if err := s.writer.QueryRowContext(ctx, `SELECT count(*) FROM topics WHERE workspace_id = $1 AND id = $2`, workspaceID, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return setGrouping(ctx, s.writer, id, g)
}
