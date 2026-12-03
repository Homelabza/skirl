// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
)

// What a device's service worker reports of itself (docs/specs/T5.md,
// section 2; migration 0017): its build, with each receipt that says, and
// a step of its push handler that failed, beside the receipt. Both travel
// with the receipt token, so they reach the delivery it was made for and
// that delivery's device, and nothing else.

// workerJoin brings what a device's worker reported to devices d; a device
// without a row reads as one that never reported. It brings the session
// the device was registered from too (migration 0020): none for one
// registered before 1.0.0-test.12. And its history (migration 0028) and
// the push key its subscription was made with (0029).
const workerJoin = `LEFT JOIN device_workers dw ON dw.device_id = d.id
	LEFT JOIN device_sessions dss ON dss.device_id = d.id LEFT JOIN sessions dsx ON dsx.id_hash = dss.session_hash
	LEFT JOIN device_links dlk ON dlk.device_id = d.id LEFT JOIN device_histories dhi ON dhi.id = dlk.history_id
	LEFT JOIN device_push_keys dpk ON dpk.device_id = d.id`

const workerCols = `COALESCE(dw.worker_build, ''), COALESCE(dw.worker_seen_at, 0), COALESCE(dw.last_error_step, ''),
	COALESCE(dw.last_error, ''), COALESCE(dw.last_error_message, ''), COALESCE(dw.last_error_at, 0),
	COALESCE(dss.session_hash, ''), COALESCE(dsx.expires_at, 0),
	COALESCE(dhi.id, 0), COALESCE(dhi.confirmed_build, ''), COALESCE(dhi.failed_at, 0), COALESCE(dhi.failed_reason, ''),
	COALESCE(dhi.renamed, 0), COALESCE(dpk.public_key, '')`

func workerDest(d *Device) []any {
	return []any{&d.WorkerBuild, &d.WorkerSeenAt, &d.LastError.Step, &d.LastError.Error, &d.LastError.Message, &d.LastError.At,
		&d.SessionHash, &d.SessionEndsAt, &d.HistoryID, &d.ConfirmedBuild, &d.FailedAt, &d.FailedReason, &d.Renamed, &d.VAPIDKey}
}

// handlerJoin brings what the worker reported of a delivery to deliveries
// l, what the push service answered (delivery_answers, T6), and its
// repeats group row (delivery_groups, RC7: groupJoin).
const handlerJoin = `LEFT JOIN delivery_handlers dh ON dh.delivery_id = l.id LEFT JOIN delivery_answers da ON da.delivery_id = l.id ` + groupJoin

const handlerCols = `COALESCE(dh.handler_step, ''), COALESCE(dh.handler_error, ''), COALESCE(dh.handler_message, ''),
	COALESCE(dh.handler_at, 0)`

func handlerDest(e *WorkerError) []any {
	return []any{&e.Step, &e.Error, &e.Message, &e.At}
}

// ReceiveDelivery marks a delivery received by its receipt hash, and keeps
// the build its worker named. The worker may send the same receipt twice
// (it tries once more when the first fetch fails); the second finds the
// delivery received and changes nothing: not its time, not the device's
// state, which a later push may have set to waiting. A failing device
// stays failing: the receipt is for a push planned before the refusal (see
// DeviceGone). Its last receipt only moves forward.
func (s *SQLite) ReceiveDelivery(ctx context.Context, receiptHash string, now int64, build string) (int64, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var deviceID, userID int64
	err = tx.QueryRowContext(ctx, `UPDATE deliveries SET status = 'received', reason = '', received_at = $1
		WHERE receipt_hash = $2 AND status IN ('queued', 'sent', 'failed') RETURNING device_id`,
		now, receiptHash).Scan(&deviceID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if err := tx.QueryRowContext(ctx, `UPDATE devices SET
			state = CASE WHEN state = 'failing' THEN state ELSE 'receiving' END,
			state_reason = CASE WHEN state = 'failing' THEN state_reason ELSE '' END,
			last_received_at = max(last_received_at, $1)
		WHERE id = $2 RETURNING user_id`, now, deviceID).Scan(&userID); err != nil {
		return 0, err
	}
	if err := recordBuild(ctx, tx, deviceID, build, now); err != nil {
		return 0, err
	}
	if err := confirmed(ctx, tx, deviceID, now); err != nil {
		return 0, err
	}
	return userID, tx.Commit()
}

// AwaitedReceipt is one read by the receipt hash's unique index, on the
// reader (the request limit asks it first, for every receipt; RC6).
func (s *SQLite) AwaitedReceipt(ctx context.Context, receiptHash string) (receipt, report bool, err error) {
	err = s.reader.QueryRowContext(ctx, `SELECT l.status IN ('queued', 'sent', 'failed'), dh.delivery_id IS NULL
		FROM deliveries l LEFT JOIN delivery_handlers dh ON dh.delivery_id = l.id WHERE l.receipt_hash = $1`,
		receiptHash).Scan(&receipt, &report)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return receipt, report, err
}

// HandlerFailed keeps a failed step of the push handler on the delivery
// with this receipt hash and on its device.
func (s *SQLite) HandlerFailed(ctx context.Context, receiptHash string, e WorkerError, build string) (int64, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var deliveryID, deviceID, userID int64
	err = tx.QueryRowContext(ctx, `SELECT l.id, l.device_id, d.user_id FROM deliveries l JOIN devices d ON d.id = l.device_id
		WHERE l.receipt_hash = $1`, receiptHash).Scan(&deliveryID, &deviceID, &userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_handlers (delivery_id, handler_step, handler_error, handler_message, handler_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (delivery_id) DO UPDATE SET handler_step = excluded.handler_step, handler_error = excluded.handler_error,
			handler_message = excluded.handler_message, handler_at = excluded.handler_at`,
		deliveryID, e.Step, e.Error, e.Message, e.At); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_workers (device_id, last_error_step, last_error, last_error_message, last_error_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (device_id) DO UPDATE SET last_error_step = excluded.last_error_step, last_error = excluded.last_error,
			last_error_message = excluded.last_error_message, last_error_at = excluded.last_error_at`,
		deviceID, e.Step, e.Error, e.Message, e.At); err != nil {
		return 0, err
	}
	if err := recordBuild(ctx, tx, deviceID, build, e.At); err != nil {
		return 0, err
	}
	return userID, tx.Commit()
}

// recordBuild keeps the build a device's worker named, seen at now; ""
// (it named none) keeps what was there. A build other than the one before
// is a line of the device's history.
func recordBuild(ctx context.Context, tx *sql.Tx, deviceID int64, build string, now int64) error {
	if build == "" {
		return nil
	}
	var before string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT worker_build FROM device_workers WHERE device_id = $1), '')`,
		deviceID).Scan(&before); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_workers (device_id, worker_build, worker_seen_at) VALUES ($1, $2, $3)
		ON CONFLICT (device_id) DO UPDATE SET worker_build = excluded.worker_build, worker_seen_at = excluded.worker_seen_at`,
		deviceID, build, now); err != nil {
		return err
	}
	if before == "" || before == build {
		return nil
	}
	return deviceEvent(ctx, tx, deviceID, now, EventBuild, build)
}

// confirmed keeps a confirmation on the device's history: when, and the
// build its worker is known to run now (the one the receipt named, or the
// last it named).
func confirmed(ctx context.Context, tx *sql.Tx, deviceID, now int64) error {
	var build string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT worker_build FROM device_workers WHERE device_id = $1), '')`,
		deviceID).Scan(&build); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device_histories SET last_received_at = max(last_received_at, $1), confirmed_build = $2
		WHERE id = (SELECT history_id FROM device_links WHERE device_id = $3)`, now, build, deviceID); err != nil {
		return err
	}
	return deviceEvent(ctx, tx, deviceID, now, EventConfirmed, build)
}

// DeliveryInWorkspace returns one delivery with its device and owner.
func (s *SQLite) DeliveryInWorkspace(ctx context.Context, workspaceID, id int64) (DeliveryView, error) {
	var v DeliveryView
	err := s.reader.QueryRowContext(ctx, `SELECT `+deliveryCols+`, d.label, d.platform, d.user_id
		FROM deliveries l JOIN devices d ON d.id = l.device_id `+handlerJoin+`
		WHERE l.id = $1 AND d.workspace_id = $2`, id, workspaceID).Scan(append(deliveryDest(&v.Delivery), &v.DeviceLabel, &v.DevicePlatform, &v.UserID)...)
	if errors.Is(err, sql.ErrNoRows) {
		return DeliveryView{}, ErrNotFound
	}
	return v, err
}
