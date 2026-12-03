// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
)

// What the push side reads and writes of repeats groups (RC7; migration
// 0036, delivery_groups). Every delivery of a message in a group has a
// delivery_groups row: grouped = 0 for one that alerted its device (or was
// skipped for a reason of its own), 1 for a repeat on a device already
// alerted, which is skipped as grouped or pushed quietly as an update of
// the notification there. closed_at is set on the delivery whose
// notification the device reported closed. The rows go with their
// delivery, so a delete, a device's removal and the retention job take
// them as they take the delivery.

// GroupDelivery is a delivery of one of a group's stored messages, as the
// push side reads it to decide what a repeat does on a device.
type GroupDelivery struct {
	ID         int64
	MessageSeq int64
	MessageID  string
	DeviceID   int64
	Status     string
	CreatedAt  int64
	SentAt     int64
	Grouped    bool
	ClosedAt   int64
}

// ClosedDelivery is what CloseDelivery recorded: the device, its owner and
// the group whose notification it closed.
type ClosedDelivery struct {
	DeviceID, UserID, GroupSeq int64
}

// OpenGroup is a group that may still be repeating: its newest stored
// message is younger than its topic's quiet time.
type OpenGroup struct {
	Seq     int64
	TopicID int64
	Topic   string
}

// groupJoin brings a delivery's delivery_groups row to deliveries l, and
// groupCols reads it (none: not grouped, not closed).
const (
	groupJoin = `LEFT JOIN delivery_groups dgp ON dgp.delivery_id = l.id`
	groupCols = `COALESCE(dgp.grouped, 0), COALESCE(dgp.closed_at, 0)`
)

func groupDest(d *Delivery) []any { return []any{&d.Grouped, &d.ClosedAt} }

// storedNow is a message still stored at the time bound to it: delivered,
// not deleted, not expired.
const storedNow = `m.deleted_at IS NULL AND m.scheduled = 0 AND m.expires > `

// groupRow writes the delivery_groups row of a delivery just inserted when
// its message is in a group (tx is CreateDeliveries'). inGroup caches the
// answer for the message: every row of one plan is of one message.
func groupRow(ctx context.Context, tx *sql.Tx, d *Delivery, inGroup map[int64]bool) error {
	if d.MessageSeq == 0 {
		return nil
	}
	in, ok := inGroup[d.MessageSeq]
	if !ok {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM message_groups WHERE seq = $1)`, d.MessageSeq).Scan(&in); err != nil {
			return err
		}
		inGroup[d.MessageSeq] = in
	}
	if !in {
		d.Grouped = false
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO delivery_groups (delivery_id, grouped) VALUES ($1, $2)`, d.ID, d.Grouped)
	return err
}

// GroupDeliveries lists the deliveries of the group's stored messages to
// the devices (every device when deviceIDs is nil), oldest first.
func (s *SQLite) GroupDeliveries(ctx context.Context, groupSeq int64, deviceIDs []int64) ([]GroupDelivery, error) {
	if deviceIDs != nil && len(deviceIDs) == 0 {
		return nil, nil
	}
	var a args
	q := `SELECT l.id, l.message_seq, m.id, l.device_id, l.status, l.created_at, l.sent_at, ` + groupCols + `
		FROM message_groups g JOIN messages m ON m.seq = g.seq
		JOIN deliveries l ON l.message_seq = g.seq ` + groupJoin + `
		WHERE g.group_seq = ` + a.add(groupSeq) + ` AND m.deleted_at IS NULL`
	if deviceIDs != nil {
		q += ` AND l.device_id IN (` + topicList(deviceIDs, &a) + `)`
	}
	rows, err := s.writer.QueryContext(ctx, q+` ORDER BY l.id`, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GroupDelivery
	for rows.Next() {
		var g GroupDelivery
		if err := rows.Scan(&g.ID, &g.MessageSeq, &g.MessageID, &g.DeviceID, &g.Status, &g.CreatedAt, &g.SentAt, &g.Grouped, &g.ClosedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// DeliveriesPushed says which of the deliveries still exist and were
// pushed or are on their way: queued, sent or received.
func (s *SQLite) DeliveriesPushed(ctx context.Context, ids []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	var a args
	//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated
	rows, err := s.writer.QueryContext(ctx, `SELECT id FROM deliveries WHERE id IN (`+topicList(ids, &a)+`)
		AND status IN ('queued', 'sent', 'received')`, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// QueueGrouped turns a repeat's delivery that was skipped as grouped into
// a queued one with the receipt hash: the device's update, sent later.
// False when it is gone or no longer skipped.
func (s *SQLite) QueueGrouped(ctx context.Context, id int64, receiptHash string) (bool, error) {
	res, err := s.writer.ExecContext(ctx, `UPDATE deliveries SET status = 'queued', reason = '', receipt_hash = $2
		WHERE id = $1 AND status = 'skipped'
		AND EXISTS (SELECT 1 FROM delivery_groups dg WHERE dg.delivery_id = deliveries.id AND dg.grouped = 1)`, id, receiptHash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// CloseDelivery records that the person closed the notification of the
// delivery with this receipt hash (the device said so), when it is a
// delivery of a message in a group not closed before. The zero value
// otherwise: an unknown hash, a message in no group, a report sent again.
func (s *SQLite) CloseDelivery(ctx context.Context, receiptHash string, now int64) (ClosedDelivery, error) {
	var c ClosedDelivery
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	err = tx.QueryRowContext(ctx, `UPDATE delivery_groups SET closed_at = $2
		WHERE closed_at = 0 AND delivery_id = (SELECT id FROM deliveries WHERE receipt_hash = $1)
		RETURNING delivery_id`, receiptHash, max(now, 1)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	err = tx.QueryRowContext(ctx, `SELECT l.device_id, d.user_id, g.group_seq FROM deliveries l
		JOIN devices d ON d.id = l.device_id JOIN message_groups g ON g.seq = l.message_seq
		WHERE l.id = $1`, id).Scan(&c.DeviceID, &c.UserID, &c.GroupSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return ClosedDelivery{}, nil
	}
	if err != nil {
		return ClosedDelivery{}, err
	}
	return c, tx.Commit()
}

// AwaitedClose says whether a close report for the delivery with this
// receipt hash would be kept: it is a delivery of a message in a group,
// not closed yet. It only reads.
func (s *SQLite) AwaitedClose(ctx context.Context, receiptHash string) (bool, error) {
	var ok bool
	err := s.reader.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM deliveries l
		JOIN delivery_groups dg ON dg.delivery_id = l.id WHERE l.receipt_hash = $1 AND dg.closed_at = 0)`, receiptHash).Scan(&ok)
	return ok, err
}

// MessageWithGroup returns a stored message by its seq with its group as
// it is at now (Group nil for a message in none); ErrNotFound when it is
// gone.
func (s *SQLite) MessageWithGroup(ctx context.Context, seq, now int64) (*Message, error) {
	var a args
	ms, err := s.query(ctx, `SELECT `+messageColumns+` FROM messages m JOIN topics t ON t.id = m.topic_id
		WHERE m.seq = `+a.add(seq)+` AND `+storedNow+a.add(now), a)
	if err != nil {
		return nil, err
	}
	if len(ms) != 1 {
		return nil, ErrNotFound
	}
	m := ms[0]
	var groupSeq int64
	err = s.writer.QueryRowContext(ctx, `SELECT group_seq FROM message_groups WHERE seq = $1`, seq).Scan(&groupSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	g, err := s.groupNow(ctx, groupSeq, now)
	if err != nil {
		return nil, err
	}
	m.Group = &g
	return m, nil
}

// groupNow is a group as it is at now: how many of its messages are still
// stored, and the times of the oldest and newest of them.
func (s *SQLite) groupNow(ctx context.Context, groupSeq, now int64) (Group, error) {
	g := Group{Seq: groupSeq}
	err := s.writer.QueryRowContext(ctx, `SELECT count(*), COALESCE(min(m.time), 0), COALESCE(max(m.time), 0)
		FROM message_groups mg JOIN messages m ON m.seq = mg.seq
		WHERE mg.group_seq = $1 AND `+storedNow+`$2`, groupSeq, now).Scan(&g.Count, &g.First, &g.Last)
	return g, err
}

// OpenGroups lists the workspace's groups whose newest stored message is
// younger than its topic's quiet time at now: those a restart may owe an
// update (push.Service.Start).
func (s *SQLite) OpenGroups(ctx context.Context, workspaceID, now int64) ([]OpenGroup, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT g.group_seq, t.id, t.name FROM messages m
		JOIN message_groups g ON g.seq = m.seq JOIN topics t ON t.id = m.topic_id
		LEFT JOIN topic_grouping tg ON tg.topic_id = t.id
		WHERE m.workspace_id = $1 AND m.time >= $2 AND `+storedNow+`$3
		GROUP BY g.group_seq, t.id, t.name
		HAVING max(m.time) > $3 - COALESCE(max(tg.quiet_minutes), $4) * 60
		ORDER BY g.group_seq`, workspaceID, now-int64(MaxGroupQuiet)*60, now, DefaultGroupQuiet)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpenGroup
	for rows.Next() {
		var g OpenGroup
		if err := rows.Scan(&g.Seq, &g.TopicID, &g.Topic); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GroupedSince counts the workspace's deliveries created at or after since
// that were repeats on a device already alerted for their group, by
// status: skipped ones were not pushed, the others were pushed quietly as
// updates of the notification there.
func (s *SQLite) GroupedSince(ctx context.Context, workspaceID, since int64) (map[string]int, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT l.status, count(*) FROM deliveries l
		JOIN delivery_groups dg ON dg.delivery_id = l.id AND dg.grouped = 1
		JOIN devices d ON d.id = l.device_id
		WHERE d.workspace_id = $1 AND l.created_at >= $2 GROUP BY l.status`, workspaceID, since)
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
	return out, rows.Err()
}

// rank orders what a push came to on a device: the best is kept for the
// device in a group's summary (fillGroupDeliveries).
var rank = map[string]int{DeliveryReceived: 4, DeliverySent: 3, DeliveryQueued: 2, DeliveryFailed: 1}

// fillGroupDeliveries sums up a group's deliveries by device (Recent
// deliveries on Diagnostics): each device once, as what the group came to
// there (its best push: received, sent, queued, failed; else why it was
// skipped), with the repeats grouped (not pushed: the device's
// notification shows them) and the quiet updates counted apart.
func (s *SQLite) fillGroupDeliveries(ctx context.Context, md *MessageDeliveries, groupSeq int64) error {
	g, err := s.groupNow(ctx, groupSeq, md.Time)
	if err != nil {
		return err
	}
	if g.Count < 2 {
		return s.fillDeliveries(ctx, md) // a group of one is an ordinary message
	}
	md.Group = &g
	md.Deliveries, md.Failures = map[string]int{}, map[string]int{}
	rows, err := s.reader.QueryContext(ctx, `SELECT x.status, x.reason, COALESCE(dg.grouped, 0), d.id, d.label, d.platform, u.username
		FROM message_groups mg JOIN deliveries x ON x.message_seq = mg.seq LEFT JOIN delivery_groups dg ON dg.delivery_id = x.id
		JOIN devices d ON d.id = x.device_id JOIN users u ON u.id = d.user_id
		WHERE mg.group_seq = $1 ORDER BY u.username, d.id, x.id`, groupSeq)
	if err != nil {
		return err
	}
	defer rows.Close()
	type outcome struct {
		DeliveryDetail
		pushed bool
	}
	var order []int64
	by := map[int64]*outcome{}
	for rows.Next() {
		var dd DeliveryDetail
		var grouped bool
		var device int64
		if err := rows.Scan(&dd.Status, &dd.Reason, &grouped, &device, &dd.DeviceLabel, &dd.Platform, &dd.Username); err != nil {
			return err
		}
		o := by[device]
		if o == nil {
			o = &outcome{}
			by[device] = o
			order = append(order, device)
		}
		pushed := dd.Status != DeliverySkipped
		switch {
		case grouped && !pushed:
			md.Grouped++
			if o.Status == "" {
				o.DeliveryDetail = dd
			}
			continue
		case grouped:
			md.Updates++
		}
		md.Deliveries[dd.Status]++
		if dd.Status == DeliveryFailed {
			md.Failures[dd.Reason]++
		}
		switch {
		case pushed && (!o.pushed || rank[dd.Status] > rank[o.Status]):
			o.DeliveryDetail, o.pushed = dd, true
		case !pushed && !o.pushed:
			o.DeliveryDetail = dd // the newest reason it was skipped
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range order {
		o := by[id]
		md.Counts[o.Status]++
		if o.Status != DeliveryReceived {
			md.NotReceived = append(md.NotReceived, o.DeliveryDetail)
		}
	}
	return nil
}
