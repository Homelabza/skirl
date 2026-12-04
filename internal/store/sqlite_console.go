// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
)

// DeleteTopic removes the topic; the foreign keys take its grants,
// subscriptions and scoped tokens. Its messages (and with them deliveries
// and read state) go first, a batch at a time (deleteMessages), so a large
// topic does not hold the database for the whole delete.
func (s *SQLite) DeleteTopic(ctx context.Context, workspaceID, id int64) error {
	var n int
	if err := s.writer.QueryRowContext(ctx, `SELECT count(*) FROM topics WHERE workspace_id = $1 AND id = $2`, workspaceID, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := s.deleteMessages(ctx, `topic_id = $1`, id); err != nil {
		return err
	}
	res, err := s.writer.ExecContext(ctx, `DELETE FROM topics WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	return nil
}

// CountMessages counts a topic's stored messages.
func (s *SQLite) CountMessages(ctx context.Context, topicID int64) (int, error) {
	var n int
	err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE topic_id = $1`, topicID).Scan(&n)
	return n, err
}

// AdminTopics lists every topic with its counts.
func (s *SQLite) AdminTopics(ctx context.Context, workspaceID int64) ([]TopicSummary, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+topicCols+`,
		(SELECT count(*) FROM messages m WHERE m.topic_id = t.id AND `+visible+`),
		(SELECT count(*) FROM subscriptions su WHERE su.topic_id = t.id),
		COALESCE((SELECT max(m.time) FROM messages m WHERE m.topic_id = t.id AND `+visible+`), 0)`+topicFrom+
		` WHERE t.workspace_id = $1 ORDER BY lower(t.name)`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopicSummary
	for rows.Next() {
		var ts TopicSummary
		t, err := scanTopic(rows, &ts.Messages, &ts.Subscribers, &ts.LastMessageTime)
		if err != nil {
			return nil, err
		}
		ts.Topic = t
		out = append(out, ts)
	}
	return out, rows.Err()
}

// CountsPerUser counts devices by state and live tokens per user.
func (s *SQLite) CountsPerUser(ctx context.Context, workspaceID, now int64) (map[int64]UserCounts, error) {
	out := map[int64]UserCounts{}
	get := func(id int64) UserCounts {
		c, ok := out[id]
		if !ok {
			c = UserCounts{DevicesByState: map[string]int{}}
		}
		return c
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT d.user_id, `+deviceState+`, count(*) FROM devices d WHERE d.workspace_id = $1 GROUP BY 1, 2`, workspaceID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var state string
		var n int
		if err := rows.Scan(&id, &state, &n); err != nil {
			_ = rows.Close()
			return nil, err
		}
		c := get(id)
		c.DevicesByState[state] = n
		out[id] = c
	}
	_ = rows.Close()
	rows, err = s.reader.QueryContext(ctx, `SELECT user_id, count(*) FROM tokens WHERE workspace_id = $1
		AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > $2) GROUP BY user_id`, workspaceID, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		c := get(id)
		c.Tokens = n
		out[id] = c
	}
	return out, rows.Err()
}

// Overview counts what the admin console's first page shows.
func (s *SQLite) Overview(ctx context.Context, workspaceID, now int64) (Overview, error) {
	o := Overview{DevicesByState: map[string]int{}}
	day, week := now-24*3600, now-7*24*3600
	if err := s.reader.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM users WHERE workspace_id = $1),
		(SELECT count(*) FROM topics WHERE workspace_id = $1),
		(SELECT count(*) FROM messages m WHERE m.workspace_id = $1 AND m.time >= $2 AND `+visible+`),
		(SELECT count(*) FROM messages m WHERE m.workspace_id = $1 AND m.time >= $3 AND `+visible+`),
		(SELECT count(DISTINCT s.user_id) FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE u.workspace_id = $1 AND COALESCE(u.disabled_at, 0) = 0 AND s.expires_at > $4),
		(SELECT count(*) FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE u.workspace_id = $1 AND COALESCE(u.disabled_at, 0) = 0 AND s.expires_at > $4)`, workspaceID, day, week, now).
		Scan(&o.Users, &o.Topics, &o.Messages24h, &o.Messages7d, &o.SignedIn, &o.Sessions); err != nil {
		return o, err
	}
	if err := s.groupCount(ctx, &o.DevicesByState, `SELECT `+deviceState+`, count(*) FROM devices d WHERE d.workspace_id = $1 GROUP BY 1`, workspaceID); err != nil {
		return o, err
	}
	var err error
	if o.Deliveries24h, err = s.DeliveryCounts(ctx, workspaceID, day); err != nil {
		return o, err
	}
	if o.Deliveries7d, err = s.DeliveryCounts(ctx, workspaceID, week); err != nil {
		return o, err
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT t.name, count(*) AS n FROM messages m JOIN topics t ON t.id = m.topic_id
		WHERE m.workspace_id = $1 AND m.time >= $2 AND `+visible+` GROUP BY t.id ORDER BY n DESC, lower(t.name) LIMIT 5`, workspaceID, week)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	for rows.Next() {
		var b BusyTopic
		if err := rows.Scan(&b.Name, &b.Messages); err != nil {
			return o, err
		}
		o.Busiest = append(o.Busiest, b)
	}
	return o, rows.Err()
}

func (s *SQLite) groupCount(ctx context.Context, dst *map[string]int, query string, args ...any) error {
	rows, err := s.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return err
		}
		(*dst)[k] = n
	}
	return rows.Err()
}

// DeliveryLog lists message deliveries, newest first, after the cursor.
func (s *SQLite) DeliveryLog(ctx context.Context, workspaceID int64, f DeliveryFilter) ([]DeliveryLogRow, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	// A test notification belongs to no message or topic: its message and
	// topic are empty, and a topic filter leaves it out.
	rows, err := s.reader.QueryContext(ctx, `SELECT x.id, COALESCE(x.message_seq, 0), x.device_id, x.status, x.reason, x.attempts,
		x.created_at, x.sent_at, x.received_at, COALESCE(m.id, ''), m.title, COALESCE(m.body, ''), COALESCE(t.name, ''), d.user_id, u.username, d.label,
		COALESCE(da.answer, ''), `+handlerCols+`, `+groupCols+`
		FROM deliveries x
		LEFT JOIN delivery_handlers dh ON dh.delivery_id = x.id
		LEFT JOIN delivery_answers da ON da.delivery_id = x.id
		LEFT JOIN delivery_groups dgp ON dgp.delivery_id = x.id
		LEFT JOIN messages m ON m.seq = x.message_seq
		LEFT JOIN topics t ON t.id = m.topic_id
		JOIN devices d ON d.id = x.device_id
		JOIN users u ON u.id = d.user_id
		WHERE d.workspace_id = $1 AND ($2 = '' OR x.status = $2) AND ($3 = 0 OR d.user_id = $3)
		  AND ($4 = 0 OR t.id = $4) AND ($5 = 0 OR x.device_id = $5) AND ($6 = 0 OR x.id < $6)
		ORDER BY x.id DESC LIMIT $7`,
		workspaceID, f.Status, f.UserID, f.TopicID, f.DeviceID, f.Before, f.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeliveryLogRow
	for rows.Next() {
		var r DeliveryLogRow
		var title sql.NullString
		if err := rows.Scan(append([]any{&r.ID, &r.MessageSeq, &r.DeviceID, &r.Status, &r.Reason, &r.Attempts, &r.CreatedAt, &r.SentAt,
			&r.ReceivedAt, &r.MessageID, &title, &r.MessageBody, &r.Topic, &r.UserID, &r.Username, &r.DeviceLabel, &r.Answer},
			append(handlerDest(&r.Handler), groupDest(&r.Delivery)...)...)...); err != nil {
			return nil, err
		}
		r.MessageTitle = title.String
		out = append(out, r)
	}
	return out, rows.Err()
}
