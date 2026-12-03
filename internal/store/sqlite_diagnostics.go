// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
)

// SeeClient upserts one browser's report, writing an unchanged row again
// only once it is minAge seconds old.
func (s *SQLite) SeeClient(ctx context.Context, c ClientSeen, minAge int64) (bool, error) {
	res, err := s.writer.ExecContext(ctx, `
		INSERT INTO client_seen (workspace_id, user_id, platform, installed, push, seen_at) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (user_id, platform, installed) DO UPDATE SET push = excluded.push, seen_at = excluded.seen_at
		WHERE client_seen.push <> excluded.push OR client_seen.seen_at <= excluded.seen_at - $7`,
		c.WorkspaceID, c.UserID, c.Platform, c.Installed, c.Push, c.SeenAt, minAge)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ClientsSeen lists the workspace's rows, newest first.
func (s *SQLite) ClientsSeen(ctx context.Context, workspaceID int64) ([]ClientSeen, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT workspace_id, user_id, platform, installed, push, seen_at
		FROM client_seen WHERE workspace_id = $1 ORDER BY seen_at DESC, user_id, platform`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClientSeen
	for rows.Next() {
		var c ClientSeen
		if err := rows.Scan(&c.WorkspaceID, &c.UserID, &c.Platform, &c.Installed, &c.Push, &c.SeenAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// AllDevices lists every device with its owner and waiting count.
func (s *SQLite) AllDevices(ctx context.Context, workspaceID int64) ([]AdminDevice, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+deviceCols+`, u.username, u.display_name,
		(SELECT count(*) FROM deliveries x WHERE x.device_id = d.id AND x.status = 'sent')
		FROM devices d `+workerJoin+` JOIN users u ON u.id = d.user_id
		WHERE d.workspace_id = $1 ORDER BY u.username, d.created_at DESC, d.id DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AdminDevice
	for rows.Next() {
		var a AdminDevice
		if err := rows.Scan(append(deviceDest(&a.Device), &a.Username, &a.DisplayName, &a.Waiting)...); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeviceInWorkspace returns any user's device.
func (s *SQLite) DeviceInWorkspace(ctx context.Context, workspaceID, id int64) (Device, error) {
	return scanDevice(s.reader.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices d `+workerJoin+`
		WHERE d.workspace_id = $1 AND d.id = $2`, workspaceID, id))
}

// RecentDeliveries sums up the newest messages with deliveries. A repeats
// group is one item (RC7), its newest message that has deliveries, summed
// up over the whole group (fillGroupDeliveries).
func (s *SQLite) RecentDeliveries(ctx context.Context, workspaceID int64, limit int) ([]MessageDeliveries, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT m.seq, m.id, t.name, m.time, COALESCE(g.group_seq, 0) FROM messages m
		JOIN topics t ON t.id = m.topic_id LEFT JOIN message_groups g ON g.seq = m.seq
		WHERE m.workspace_id = $1 AND EXISTS (SELECT 1 FROM deliveries x WHERE x.message_seq = m.seq)
		AND NOT EXISTS (SELECT 1 FROM message_groups n WHERE g.group_seq IS NOT NULL AND n.group_seq = g.group_seq AND n.seq > m.seq
			AND EXISTS (SELECT 1 FROM deliveries nx WHERE nx.message_seq = n.seq))
		ORDER BY m.seq DESC LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	var out []MessageDeliveries
	var groups []int64
	for rows.Next() {
		md := MessageDeliveries{Counts: map[string]int{}}
		var group int64
		if err := rows.Scan(&md.Seq, &md.ID, &md.Topic, &md.Time, &group); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, md)
		groups = append(groups, group)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if groups[i] != 0 {
			err = s.fillGroupDeliveries(ctx, &out[i], groups[i])
		} else {
			err = s.fillDeliveries(ctx, &out[i])
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *SQLite) fillDeliveries(ctx context.Context, md *MessageDeliveries) error {
	rows, err := s.reader.QueryContext(ctx, `SELECT x.status, x.reason, d.label, d.platform, u.username
		FROM deliveries x JOIN devices d ON d.id = x.device_id JOIN users u ON u.id = d.user_id
		WHERE x.message_seq = $1 ORDER BY u.username, d.id`, md.Seq)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var dd DeliveryDetail
		if err := rows.Scan(&dd.Status, &dd.Reason, &dd.DeviceLabel, &dd.Platform, &dd.Username); err != nil {
			return err
		}
		md.Counts[dd.Status]++
		if dd.Status != DeliveryReceived {
			md.NotReceived = append(md.NotReceived, dd)
		}
	}
	return rows.Err()
}

// DeliveryCounts counts deliveries since a time, by status: messages' and
// test notifications' (which belong to no message), by their device's
// workspace.
func (s *SQLite) DeliveryCounts(ctx context.Context, workspaceID, since int64) (map[string]int, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT x.status, count(*) FROM deliveries x
		JOIN devices d ON d.id = x.device_id
		WHERE d.workspace_id = $1 AND x.created_at >= $2 GROUP BY x.status`, workspaceID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	if err := rows.Err(); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return out, nil
}

// TestsSince counts the test notifications since a time that went out.
func (s *SQLite) TestsSince(ctx context.Context, workspaceID, since int64) (int, error) {
	var n int
	err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM deliveries x JOIN devices d ON d.id = x.device_id
		WHERE d.workspace_id = $1 AND x.created_at >= $2 AND x.message_seq IS NULL AND x.status <> $3`,
		workspaceID, since, DeliverySkipped).Scan(&n)
	return n, err
}

// FailedDevices lists the devices whose deliveries since a time failed,
// tests included, with their owners, by reason: the most failures first.
func (s *SQLite) FailedDevices(ctx context.Context, workspaceID, since int64) ([]FailedDevice, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT d.id, d.label, u.username, x.reason, COALESCE(da.answer, '') AS answer, count(*) AS n
		FROM deliveries x
		JOIN devices d ON d.id = x.device_id JOIN users u ON u.id = d.user_id
		LEFT JOIN delivery_answers da ON da.delivery_id = x.id
		WHERE d.workspace_id = $1 AND x.created_at >= $2 AND x.status = 'failed'
		GROUP BY d.id, x.reason, answer ORDER BY n DESC, u.username, d.id, x.reason, answer`, workspaceID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FailedDevice
	for rows.Next() {
		var f FailedDevice
		if err := rows.Scan(&f.DeviceID, &f.Label, &f.Username, &f.Reason, &f.Answer, &f.Failed); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// MessagesSince counts the messages published since a time that readers
// see (not clears and deletes, nor those waiting for their time).
func (s *SQLite) MessagesSince(ctx context.Context, workspaceID, since int64) (int, error) {
	var n int
	err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM messages m WHERE m.workspace_id = $1 AND m.time >= $2 AND `+visible,
		workspaceID, since).Scan(&n)
	return n, err
}
