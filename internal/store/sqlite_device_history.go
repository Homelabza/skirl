// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"modernc.org/sqlite"
)

// A device's history (SEC3 A2, migration 0028): what the server knew of a
// browser for its person, kept when the device row goes with its session,
// and given back when the same person registers the same subscription
// again. It holds hashes of the subscription, never the endpoint or keys.

// DeviceHash is the hex SHA-256 of a push endpoint: how a history knows its
// browser again, and how a browser finds its own device row in a list.
func DeviceHash(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])
}

// keysHash is the hex SHA-256 of a subscription's keys, as migration 0028
// makes it: p256dh, a space, auth.
func keysHash(p256dh, auth string) string { return DeviceHash(p256dh + " " + auth) }

// skirl_sha256(text) is DeviceHash in SQL, for migration 0028. Registered
// for every connection this package's driver opens.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("skirl_sha256", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		switch v := args[0].(type) {
		case nil:
			return nil, nil
		case string:
			return DeviceHash(v), nil
		case []byte:
			return DeviceHash(string(v)), nil
		default:
			return nil, fmt.Errorf("skirl_sha256: %T is not text", v)
		}
	})
}

// history is a device_histories row, as registration reads it.
type history struct {
	id, createdAt, lastSent, lastReceived, workerSeen int64
	keys, label, workerBuild                          string
	renamed                                           bool
}

func findHistory(ctx context.Context, tx *sql.Tx, userID int64, endpointHash string) (history, bool, error) {
	var h history
	err := tx.QueryRowContext(ctx, `SELECT id, keys_hash, label, renamed, created_at, last_sent_at, last_received_at, worker_build, worker_seen_at
		FROM device_histories WHERE user_id = $1 AND endpoint_hash = $2`, userID, endpointHash).
		Scan(&h.id, &h.keys, &h.label, &h.renamed, &h.createdAt, &h.lastSent, &h.lastReceived, &h.workerBuild, &h.workerSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return history{}, false, nil
	}
	return h, err == nil, err
}

// newHistory makes the history of a device row that has none.
func newHistory(ctx context.Context, tx *sql.Tx, d *Device) error {
	eh := DeviceHash(d.Endpoint)
	// A history of this endpoint with other keys is of another
	// subscription that had it: it is not this browser's.
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_histories WHERE user_id = $1 AND endpoint_hash = $2`, d.UserID, eh); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `INSERT INTO device_histories (user_id, endpoint_hash, keys_hash, label, created_at)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`, d.UserID, eh, keysHash(d.P256dh, d.Auth), d.Label, d.CreatedAt).Scan(&d.HistoryID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO device_links (device_id, history_id) VALUES ($1, $2)
		ON CONFLICT (device_id) DO UPDATE SET history_id = excluded.history_id`, d.ID, d.HistoryID)
	return err
}

// rekeyHistory points a history at a new subscription of the same browser
// (a new push key, or one the push service replaced).
func rekeyHistory(ctx context.Context, tx *sql.Tx, historyID, userID int64, endpoint, p256dh, auth string) error {
	eh := DeviceHash(endpoint)
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_histories WHERE user_id = $1 AND endpoint_hash = $2 AND id <> $3`,
		userID, eh, historyID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE device_histories SET endpoint_hash = $1, keys_hash = $2 WHERE id = $3`,
		eh, keysHash(p256dh, auth), historyID)
	return err
}

// setDeviceKey records the push key a device's subscription was made with
// ("" leaves what it had).
func setDeviceKey(ctx context.Context, tx *sql.Tx, deviceID int64, public string) error {
	if public == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO device_push_keys (device_id, public_key) VALUES ($1, $2)
		ON CONFLICT (device_id) DO UPDATE SET public_key = excluded.public_key`, deviceID, public)
	return err
}

// deviceEvent adds a line to a device's history and keeps the newest
// EventsKept of its kind. A confirmation, or a failure for the same
// reason, within an hour of the last of its kind moves that line instead:
// a device that gets a notification a minute keeps a history of more than
// its last five minutes.
func deviceEvent(ctx context.Context, tx *sql.Tx, deviceID, at int64, kind, detail string) error {
	var historyID int64
	err := tx.QueryRowContext(ctx, `SELECT history_id FROM device_links WHERE device_id = $1`, deviceID).Scan(&historyID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // registered by an older release: no history to keep it in
	}
	if err != nil {
		return err
	}
	return historyEvent(ctx, tx, historyID, at, kind, detail)
}

func historyEvent(ctx context.Context, tx *sql.Tx, historyID, at int64, kind, detail string) error {
	if kind == EventConfirmed || kind == EventFailed {
		var id, last int64
		var was string
		err := tx.QueryRowContext(ctx, `SELECT id, at, detail FROM device_events WHERE history_id = $1 AND kind = $2
			ORDER BY at DESC, id DESC LIMIT 1`, historyID, kind).Scan(&id, &last, &was)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && at >= last && at-last < 3600 && (kind == EventConfirmed || was == detail) {
			_, err := tx.ExecContext(ctx, `UPDATE device_events SET at = $1, detail = $2 WHERE id = $3`, at, detail, id)
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_events (history_id, at, kind, detail) VALUES ($1, $2, $3, $4)`,
		historyID, at, kind, detail); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM device_events WHERE history_id = $1 AND kind = $2 AND id NOT IN
		(SELECT id FROM device_events WHERE history_id = $1 AND kind = $2 ORDER BY at DESC, id DESC LIMIT $3)`, historyID, kind, EventsKept)
	return err
}

// DeviceFailed keeps a failure worth a fresh test on the device's history.
func (s *SQLite) DeviceFailed(ctx context.Context, id, at int64, reason string) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE device_histories SET failed_at = max(failed_at, $1), failed_reason = $2
		WHERE id = (SELECT history_id FROM device_links WHERE device_id = $3)`, at, reason, id); err != nil {
		return err
	}
	if err := deviceEvent(ctx, tx, id, at, EventFailed, reason); err != nil {
		return err
	}
	return tx.Commit()
}

// DeviceHistories reads the history lines of the devices, newest first.
func (s *SQLite) DeviceHistories(ctx context.Context, deviceIDs []int64) (map[int64][]DeviceEvent, error) {
	out := map[int64][]DeviceEvent{}
	for chunk := range slices.Chunk(deviceIDs, 400) {
		var a args
		//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated
		rows, err := s.reader.QueryContext(ctx, `SELECT l.device_id, e.at, e.kind, e.detail FROM device_events e
			JOIN device_links l ON l.history_id = e.history_id WHERE l.device_id IN (`+topicList(chunk, &a)+`)
			ORDER BY e.at DESC, e.id DESC`, a...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var e DeviceEvent
			if err := rows.Scan(&id, &e.At, &e.Kind, &e.Detail); err != nil {
				_ = rows.Close()
				return nil, err
			}
			out[id] = append(out[id], e)
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// restarted is the state of a failing device that registered again: it
// has a new subscription, and keeps what it confirmed before.
func restarted(lastReceived int64) string {
	if lastReceived > 0 {
		return DeviceReceiving
	}
	return DeviceWaiting
}

// MoveDevice gives a device a new subscription in place (SEC3 DEV3).
func (s *SQLite) MoveDevice(ctx context.Context, id int64, endpoint, p256dh, auth, vapidKey string, now int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	d, err := scanDevice(tx.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices d `+workerJoin+` WHERE d.id = $1`, id))
	if err != nil {
		return err
	}
	if err := moveRow(ctx, tx, d, endpoint, p256dh, auth, vapidKey, now); err != nil {
		return err
	}
	return tx.Commit()
}

// moveRow puts a new subscription on device d's row: its endpoint, keys
// and push key, and its history follows. A failing device starts again.
func moveRow(ctx context.Context, tx *sql.Tx, d Device, endpoint, p256dh, auth, vapidKey string, now int64) error {
	var other int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM devices WHERE push_endpoint = $1 AND id <> $2`, endpoint, d.ID).Scan(&other)
	if err == nil {
		return ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	state, reason := d.State, d.StateReason
	if state == DeviceFailing {
		state, reason = restarted(d.LastReceivedAt), ""
	}
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET push_endpoint = $1, push_p256dh = $2, push_auth = $3, state = $4, state_reason = $5
		WHERE id = $6`, endpoint, p256dh, auth, state, reason, d.ID); err != nil {
		return err
	}
	if err := setDeviceKey(ctx, tx, d.ID, vapidKey); err != nil {
		return err
	}
	if d.HistoryID == 0 {
		d.Endpoint, d.P256dh, d.Auth = endpoint, p256dh, auth
		return newHistory(ctx, tx, &d)
	}
	if err := rekeyHistory(ctx, tx, d.HistoryID, d.UserID, endpoint, p256dh, auth); err != nil {
		return err
	}
	detail := ""
	if vapidKey != "" && d.VAPIDKey != "" && vapidKey != d.VAPIDKey {
		detail = "new push key"
	}
	return historyEvent(ctx, tx, d.HistoryID, now, EventNewSubscription, detail)
}

// DeviceByReceipt finds a delivery by its receipt hash, with its device.
func (s *SQLite) DeviceByReceipt(ctx context.Context, receiptHash string) (Delivery, Device, error) {
	var l Delivery
	var d Device
	err := s.reader.QueryRowContext(ctx, `SELECT `+deliveryCols+`, `+deviceCols+`
		FROM deliveries l JOIN devices d ON d.id = l.device_id `+workerJoin+` `+handlerJoin+`
		WHERE l.receipt_hash = $1`, receiptHash).Scan(append(deliveryDest(&l), deviceDest(&d)...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Delivery{}, Device{}, ErrNotFound
	}
	return l, d, err
}

// RotatePushKeys replaces the push key pair (SEC3 DEV3).
func (s *SQLite) RotatePushKeys(ctx context.Context, workspaceID int64, private, public, reason string, now int64) (int, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	get := func(key string) (string, error) {
		var v string
		err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM settings WHERE workspace_id = $1 AND key = $2), '')`,
			workspaceID, key).Scan(&v)
		return v, err
	}
	curPriv, err := get(SettingPushPrivate)
	if err != nil {
		return 0, err
	}
	curPub, err := get(SettingPushPublic)
	if err != nil {
		return 0, err
	}
	prevPub, err := get(SettingPushPreviousPublic)
	if err != nil {
		return 0, err
	}
	// Every device says which key it was made with before the current one
	// stops being current.
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO device_push_keys (device_id, public_key)
		SELECT id, $1 FROM devices WHERE workspace_id = $2`, curPub, workspaceID); err != nil {
		return 0, err
	}
	gone := 0
	if prevPub != "" {
		// Two replacements while devices were still on the first: no key
		// they can be reached with is left.
		res, err := tx.ExecContext(ctx, `UPDATE devices SET state = 'failing', state_reason = $1
			WHERE workspace_id = $2 AND id IN (SELECT device_id FROM device_push_keys WHERE public_key = $3)`, reason, workspaceID, prevPub)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		gone = int(n)
	}
	for k, v := range map[string]string{
		SettingPushPreviousPrivate: curPriv, SettingPushPreviousPublic: curPub,
		SettingPushPrivate: private, SettingPushPublic: public, SettingPushRotatedAt: fmt.Sprint(now),
	} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (workspace_id, key, value) VALUES ($1, $2, $3)
			ON CONFLICT (workspace_id, key) DO UPDATE SET value = excluded.value`, workspaceID, k, v); err != nil {
			return 0, err
		}
	}
	return gone, tx.Commit()
}

// RetirePushKey removes the previous pair once no device uses it.
func (s *SQLite) RetirePushKey(ctx context.Context, workspaceID int64) (bool, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var prevPub string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM settings WHERE workspace_id = $1 AND key = $2), '')`,
		workspaceID, SettingPushPreviousPublic).Scan(&prevPub); err != nil {
		return false, err
	}
	if prevPub != "" {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device_push_keys k JOIN devices d ON d.id = k.device_id
			WHERE d.workspace_id = $1 AND k.public_key = $2 AND d.state <> 'failing'`, workspaceID, prevPub).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return false, nil
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE workspace_id = $1 AND key IN ($2, $3)`,
		workspaceID, SettingPushPreviousPrivate, SettingPushPreviousPublic); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// DevicesOnKey counts the devices made with a push key.
func (s *SQLite) DevicesOnKey(ctx context.Context, workspaceID int64, public string) (int, error) {
	var n int
	err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM device_push_keys k JOIN devices d ON d.id = k.device_id
		WHERE d.workspace_id = $1 AND k.public_key = $2 AND d.state <> 'failing'`, workspaceID, public).Scan(&n)
	return n, err
}
