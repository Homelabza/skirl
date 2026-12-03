// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// deviceCols are read from devices d joined with what its worker reported
// (workerJoin, sqlite_workers.go): every query that reads them has both.
const deviceCols = `d.id, d.workspace_id, d.user_id, d.kind, d.label, d.user_agent, d.platform, d.installed, d.origin,
	d.push_endpoint, d.push_p256dh, d.push_auth, ` + deviceState + `, d.state_reason, d.created_at, d.last_seen_at,
	d.last_sent_at, d.last_received_at, ` + workerCols

// deviceState is a device's state as read (SEC3 A2): a device that ever
// confirmed a notification is receiving until its registration is gone.
// Until 1.0.0-test.13 every push turned a device "waiting" until its
// receipt came, so a laptop asleep, or a browser signed in again, read as
// not receiving; such rows still say "waiting" in the table, and read as
// what they are.
const deviceState = `CASE WHEN d.state = 'waiting' AND d.last_received_at > 0 THEN 'receiving' ELSE d.state END`

func deviceDest(d *Device) []any {
	return append([]any{&d.ID, &d.WorkspaceID, &d.UserID, &d.Kind, &d.Label, &d.UserAgent, &d.Platform, &d.Installed,
		&d.Origin, &d.Endpoint, &d.P256dh, &d.Auth, &d.State, &d.StateReason, &d.CreatedAt, &d.LastSeenAt,
		&d.LastSentAt, &d.LastReceivedAt}, workerDest(d)...)
}

func scanDevice(row interface{ Scan(...any) error }) (Device, error) {
	var d Device
	err := row.Scan(deviceDest(&d)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Device{}, ErrNotFound
	}
	return d, err
}

// ListDevices lists the user's devices, newest first.
func (s *SQLite) ListDevices(ctx context.Context, workspaceID, userID int64) ([]Device, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices d `+workerJoin+`
		WHERE d.workspace_id = $1 AND d.user_id = $2 ORDER BY d.created_at DESC, d.id DESC`, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeviceByID returns one of the user's devices.
func (s *SQLite) DeviceByID(ctx context.Context, workspaceID, userID, id int64) (Device, error) {
	return scanDevice(s.writer.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices d `+workerJoin+`
		WHERE d.workspace_id = $1 AND d.user_id = $2 AND d.id = $3`, workspaceID, userID, id))
}

// RenameDevice changes a device's label: the person's choice, which the
// browser registering again keeps (SEC3 A2).
func (s *SQLite) RenameDevice(ctx context.Context, workspaceID, userID, id int64, label string) (Device, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return Device{}, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE devices SET label = $1 WHERE workspace_id = $2 AND user_id = $3 AND id = $4`,
		label, workspaceID, userID, id)
	if err != nil {
		return Device{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return Device{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device_histories SET label = $1, renamed = 1
		WHERE id = (SELECT history_id FROM device_links WHERE device_id = $2)`, label, id); err != nil {
		return Device{}, err
	}
	if err := tx.Commit(); err != nil {
		return Device{}, err
	}
	return s.DeviceByID(ctx, workspaceID, userID, id)
}

// DeleteDevice removes a device and its deliveries, and its history: the
// person removed it, so the same browser registering again later is a new
// device.
func (s *SQLite) DeleteDevice(ctx context.Context, workspaceID, userID, id int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_histories WHERE id = (SELECT l.history_id FROM device_links l
		JOIN devices d ON d.id = l.device_id WHERE d.workspace_id = $1 AND d.user_id = $2 AND d.id = $3)`, workspaceID, userID, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE workspace_id = $1 AND user_id = $2 AND id = $3`,
		workspaceID, userID, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	return tx.Commit()
}

// SetDeviceState changes a device's state.
func (s *SQLite) SetDeviceState(ctx context.Context, id int64, state, reason string) error {
	_, err := s.writer.ExecContext(ctx, `UPDATE devices SET state = $1, state_reason = $2 WHERE id = $3`, state, reason, id)
	return err
}

// A device's state, and what may change it (the RC1 round's last review).
// A push service's refusal of a subscription for good (its registration
// is gone, or it was made with another push key) makes the device failing,
// in one statement that holds only while the device still has that
// subscription: a refusal of the subscription a browser has since replaced
// does not mark the new one. Once failing, nothing about that
// subscription starts it again: not the push service's acceptance of an
// earlier push answered late (DeliverySent), not the device's receipt for
// one (ReceiveDelivery), not the browser sending the same subscription
// again (registerAgain). Nothing new is planned for a failing device
// (push.decide), so these are about pushes planned before the refusal,
// and the refusal is the newer fact; and were a push service to take a
// retry of one after refusing its subscription, staying failing costs a
// tap on that device (turning notifications on again), where the other
// way round costs every notification after. Only a new subscription
// starts it again: a new endpoint (moveRow), new keys for the endpoint,
// or another push key than the one it was recorded with (registerAgain).
// The one writer runs these statements one at a time, each whole.

// DeviceGone marks a device failing when it still has the subscription at
// endpoint.
func (s *SQLite) DeviceGone(ctx context.Context, id int64, endpoint, reason string) (bool, error) {
	res, err := s.writer.ExecContext(ctx, `UPDATE devices SET state = 'failing', state_reason = $1
		WHERE id = $2 AND push_endpoint = $3`, reason, id, endpoint)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// PushTargets reads the subscribers of a topic with their grants and push
// settings, then their devices.
func (s *SQLite) PushTargets(ctx context.Context, workspaceID, topicID int64) ([]PushTarget, error) {
	d := DefaultQuietHours()
	rows, err := s.reader.QueryContext(ctx, `SELECT `+userCols+`, a.can_read, a.can_publish, s.muted_until, s.min_priority,
			COALESCE(q.enabled, 0), COALESCE(q.start_minute, $3), COALESCE(q.end_minute, $4), COALESCE(q.days, $5),
			COALESCE(q.timezone, ''), COALESCE(q.min_priority, $6)
		FROM subscriptions s JOIN users u ON u.id = s.user_id
		LEFT JOIN topic_access a ON a.topic_id = s.topic_id AND a.user_id = s.user_id
		LEFT JOIN quiet_hours q ON q.user_id = u.id
		WHERE s.topic_id = $1 AND u.workspace_id = $2 ORDER BY u.id`, topicID, workspaceID, d.Start, d.End, d.Days, d.MinPriority)
	if err != nil {
		return nil, err
	}
	var out []PushTarget
	byUser := map[int64]int{}
	for rows.Next() {
		var t PushTarget
		dest := append(userDest(&t.User), &nullBool{&t.Grant.CanRead}, &nullBool{&t.Grant.CanPublish}, &t.MutedUntil, &t.MinPriority,
			&t.Quiet.Enabled, &t.Quiet.Start, &t.Quiet.End, &t.Quiet.Days, &t.Quiet.Timezone, &t.Quiet.MinPriority)
		if err := rows.Scan(dest...); err != nil {
			_ = rows.Close()
			return nil, err
		}
		byUser[t.User.ID] = len(out)
		out = append(out, t)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(out))
	for _, t := range out {
		ids = append(ids, t.User.ID)
	}
	for chunk := range slices.Chunk(ids, 400) {
		var a args
		//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated
		drows, err := s.reader.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices d `+workerJoin+` WHERE d.user_id IN (`+topicList(chunk, &a)+`)
			ORDER BY d.id`, a...)
		if err != nil {
			return nil, err
		}
		for drows.Next() {
			d, err := scanDevice(drows)
			if err != nil {
				_ = drows.Close()
				return nil, err
			}
			i := byUser[d.UserID]
			out[i].Devices = append(out[i].Devices, d)
		}
		if err := drows.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CreateDeliveries inserts the rows in one transaction.
func (s *SQLite) CreateDeliveries(ctx context.Context, ds []*Delivery) error {
	if len(ds) == 0 {
		return nil
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	inGroup := map[int64]bool{}
	for _, d := range ds {
		// Deleted between being published and being planned (a sender that
		// deletes at once): nothing to deliver, which is no error. A device
		// removed meanwhile gets no row (its ID stays 0).
		var exists bool
		if d.MessageSeq != 0 {
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE seq = $1)`, d.MessageSeq).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrNotFound
			}
		}
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE id = $1)`, d.DeviceID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			d.ID = 0
			continue
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO deliveries (message_seq, device_id, status, reason, attempts, receipt_hash, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			nullInt(d.MessageSeq), d.DeviceID, d.Status, d.Reason, d.Attempts, nullString(d.ReceiptHash), d.CreatedAt,
		).Scan(&d.ID); err != nil {
			return err
		}
		// A delivery of a message in a repeats group (RC7).
		if err := groupRow(ctx, tx, d, inGroup); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeliverySent records an accepted push. A receipt can beat the push
// service's answer back; then the delivery stays received. The device
// keeps its state (SEC3 A2): one that confirmed a notification before is
// still receiving while this one waits for its receipt, and a failing one
// stays failing, as the acceptance is of a push planned before the refusal
// (see DeviceGone). Its last send only moves forward: answers come back
// in any order.
func (s *SQLite) DeliverySent(ctx context.Context, d *Delivery, now int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := tx.QueryRowContext(ctx, `UPDATE deliveries SET
			status = CASE WHEN status = 'received' THEN status ELSE 'sent' END,
			reason = '', attempts = $1, sent_at = $2
		WHERE id = $3 RETURNING status`, d.Attempts, now, d.ID).Scan(&d.Status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound // the device (and so the delivery) was removed meanwhile
		}
		return err
	}
	d.SentAt = now
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET last_sent_at = max(last_sent_at, $1) WHERE id = $2`,
		now, d.DeviceID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeliveryFailed records a delivery that will not be sent.
func (s *SQLite) DeliveryFailed(ctx context.Context, id int64, attempts int, reason string) error {
	_, err := s.writer.ExecContext(ctx, `UPDATE deliveries SET status = 'failed', reason = $1, attempts = $2
		WHERE id = $3 AND status <> 'received'`, reason, attempts, id)
	return err
}

// DeliveryAnswer keeps what the push service said of a delivery (T6).
func (s *SQLite) DeliveryAnswer(ctx context.Context, id int64, answer string) error {
	_, err := s.writer.ExecContext(ctx, `INSERT INTO delivery_answers (delivery_id, answer)
		SELECT id, $2 FROM deliveries WHERE id = $1
		ON CONFLICT (delivery_id) DO UPDATE SET answer = excluded.answer`, id, answer)
	return err
}

// SetReceiptHash replaces a delivery's receipt hash.
func (s *SQLite) SetReceiptHash(ctx context.Context, id int64, hash string) error {
	_, err := s.writer.ExecContext(ctx, `UPDATE deliveries SET receipt_hash = $1 WHERE id = $2`, hash, id)
	return err
}

// DeliveryAttempted counts an attempt that will be retried.
func (s *SQLite) DeliveryAttempted(ctx context.Context, id int64, attempts int) error {
	_, err := s.writer.ExecContext(ctx, `UPDATE deliveries SET attempts = $1 WHERE id = $2`, attempts, id)
	return err
}

// deliveryCols are read from deliveries l joined with what the device's
// worker reported of it and its repeats group row (handlerJoin,
// sqlite_workers.go).
const deliveryCols = `l.id, COALESCE(l.message_seq, 0), l.device_id, l.status, l.reason, l.attempts,
	COALESCE(l.receipt_hash, ''), l.created_at, l.sent_at, l.received_at, COALESCE(da.answer, ''), ` + handlerCols + `, ` + groupCols

func deliveryDest(d *Delivery) []any {
	return append(append([]any{&d.ID, &d.MessageSeq, &d.DeviceID, &d.Status, &d.Reason, &d.Attempts, &d.ReceiptHash,
		&d.CreatedAt, &d.SentAt, &d.ReceivedAt, &d.Answer}, handlerDest(&d.Handler)...), groupDest(d)...)
}

// DeliveryByID returns one delivery.
func (s *SQLite) DeliveryByID(ctx context.Context, id int64) (Delivery, error) {
	var d Delivery
	err := s.writer.QueryRowContext(ctx, `SELECT `+deliveryCols+` FROM deliveries l `+handlerJoin+` WHERE l.id = $1`, id).Scan(deliveryDest(&d)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Delivery{}, ErrNotFound
	}
	return d, err
}

// DeliveriesForMessage lists a message's deliveries to the user's devices.
func (s *SQLite) DeliveriesForMessage(ctx context.Context, userID, messageSeq int64) ([]DeliveryView, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+deliveryCols+`, d.label, d.platform, d.user_id
		FROM deliveries l JOIN devices d ON d.id = l.device_id `+handlerJoin+`
		WHERE l.message_seq = $1 AND d.user_id = $2 ORDER BY d.id`, messageSeq, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeliveryView
	for rows.Next() {
		var v DeliveryView
		if err := rows.Scan(append(deliveryDest(&v.Delivery), &v.DeviceLabel, &v.DevicePlatform, &v.UserID)...); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PendingDeliveries reads queued deliveries with their device and message.
func (s *SQLite) PendingDeliveries(ctx context.Context, since int64) ([]PendingDelivery, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+deliveryCols+`, `+deviceCols+`
		FROM deliveries l JOIN devices d ON d.id = l.device_id `+workerJoin+` `+handlerJoin+`
		WHERE l.status = 'queued' AND l.created_at >= $1 ORDER BY l.id`, since)
	if err != nil {
		return nil, err
	}
	var out []PendingDelivery
	for rows.Next() {
		var p PendingDelivery
		if err := rows.Scan(append(deliveryDest(&p.Delivery), deviceDest(&p.Device)...)...); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].MessageSeq == 0 {
			continue
		}
		var a args
		ms, err := s.query(ctx, `SELECT `+messageColumns+` FROM messages m JOIN topics t ON t.id = m.topic_id
			WHERE m.seq = `+a.add(out[i].MessageSeq), a)
		if err != nil {
			return nil, err
		}
		if len(ms) == 1 {
			out[i].Message = ms[0]
		}
	}
	return out, nil
}

// FailQueuedBefore gives up on queued deliveries older than t.
func (s *SQLite) FailQueuedBefore(ctx context.Context, t int64, reason string) (int64, error) {
	res, err := s.writer.ExecContext(ctx, `UPDATE deliveries SET status = 'failed', reason = $1
		WHERE status = 'queued' AND created_at < $2`, reason, t)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteTestDeliveries removes old test deliveries.
func (s *SQLite) DeleteTestDeliveries(ctx context.Context, t int64) (int64, error) {
	res, err := s.writer.ExecContext(ctx, `DELETE FROM deliveries WHERE message_seq IS NULL AND created_at < $1`, t)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetSubscriptionPush sets a subscription's push settings.
func (s *SQLite) SetSubscriptionPush(ctx context.Context, userID, topicID, mutedUntil int64, minPriority int) error {
	res, err := s.writer.ExecContext(ctx, `UPDATE subscriptions SET muted_until = $1, min_priority = $2
		WHERE user_id = $3 AND topic_id = $4`, mutedUntil, minPriority, userID, topicID)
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

// nullString stores "" as NULL.
func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
