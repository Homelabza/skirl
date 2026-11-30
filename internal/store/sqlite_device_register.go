// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
)

// RegisterDevice upserts by endpoint inside one transaction, so the device
// cap holds under concurrent registrations.
//
// A browser is known again by its subscription (SEC3 A2): the same person
// with the same endpoint and the same keys. Only the browser that holds the
// subscription has its keys, and a person's history is found only under
// that person, so neither someone who learns an endpoint nor another
// account in the same browser can reach it. A subscription made again (a
// new push key, or one the push service replaced) names the endpoint it
// replaces, which must be one of this person's.
func (s *SQLite) RegisterDevice(ctx context.Context, d *Device, max int) (bool, error) {
	if d.Kind == "" {
		d.Kind = DeviceWebPush
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	existing, err := scanDevice(tx.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices d `+workerJoin+` WHERE d.push_endpoint = $1`, d.Endpoint))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return false, err
	}
	if err == nil && existing.UserID == d.UserID && existing.WorkspaceID == d.WorkspaceID {
		if err := s.registerAgain(ctx, tx, existing, d); err != nil {
			return false, err
		}
		return false, tx.Commit()
	}
	moved := false
	if err == nil {
		// Another sign-in on the same browser: the endpoint moves here, but
		// only the browser itself has the subscription's keys. The old row
		// goes (its history stays its person's).
		if existing.P256dh != d.P256dh || existing.Auth != d.Auth {
			return false, ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE id = $1`, existing.ID); err != nil {
			return false, err
		}
		moved = true
	}
	if d.PreviousEndpoint != "" && d.PreviousEndpoint != d.Endpoint {
		// A row of this person's with the subscription this one replaces
		// takes the new one.
		prev, err := scanDevice(tx.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices d `+workerJoin+`
			WHERE d.push_endpoint = $1 AND d.user_id = $2 AND d.workspace_id = $3`, d.PreviousEndpoint, d.UserID, d.WorkspaceID))
		if err != nil && !errors.Is(err, ErrNotFound) {
			return false, err
		}
		if err == nil {
			if err := moveRow(ctx, tx, prev, d.Endpoint, d.P256dh, d.Auth, d.VAPIDKey, d.LastSeenAt); err != nil {
				return false, err
			}
			prev.Endpoint, prev.P256dh, prev.Auth = d.Endpoint, d.P256dh, d.Auth
			if prev.State == DeviceFailing { // as moveRow left it: a new subscription
				prev.State, prev.StateReason = restarted(prev.LastReceivedAt), ""
			}
			if err := s.registerAgain(ctx, tx, prev, d); err != nil {
				return false, err
			}
			return moved, tx.Commit()
		}
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM devices WHERE user_id = $1`, d.UserID).Scan(&n); err != nil {
		return false, err
	}
	if max > 0 && n >= max {
		return false, ErrLimit
	}
	h, back, err := s.returning(ctx, tx, d)
	if err != nil {
		return false, err
	}
	d.State, d.StateReason = DeviceWaiting, ""
	if back {
		// The name it had: the person's, or the one the app gave this
		// browser, which is what the app sends again.
		if h.label != "" {
			d.Label = h.label
		}
		d.Renamed = h.renamed
		if h.createdAt > 0 {
			d.CreatedAt = h.createdAt
		}
		d.LastSentAt, d.LastReceivedAt = h.lastSent, h.lastReceived
		d.State = restarted(h.lastReceived)
	}
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO devices (workspace_id, user_id, kind, label, user_agent, platform, installed, origin,
		                     push_endpoint, push_p256dh, push_auth, state, state_reason, created_at, last_seen_at,
		                     last_sent_at, last_received_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17) RETURNING id`,
		d.WorkspaceID, d.UserID, d.Kind, d.Label, d.UserAgent, d.Platform, d.Installed, d.Origin,
		d.Endpoint, d.P256dh, d.Auth, d.State, d.StateReason, d.CreatedAt, d.LastSeenAt, d.LastSentAt, d.LastReceivedAt).Scan(&d.ID); err != nil {
		return false, err
	}
	if back {
		d.HistoryID = h.id
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_links (device_id, history_id) VALUES ($1, $2)`, d.ID, h.id); err != nil {
			return false, err
		}
		if h.workerBuild != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO device_workers (device_id, worker_build, worker_seen_at) VALUES ($1, $2, $3)`,
				d.ID, h.workerBuild, h.workerSeen); err != nil {
				return false, err
			}
		}
		if err := historyEvent(ctx, tx, h.id, d.LastSeenAt, EventReturned, ""); err != nil {
			return false, err
		}
	} else if err := newHistory(ctx, tx, d); err != nil {
		return false, err
	}
	if err := s.finishRegistration(ctx, tx, d); err != nil {
		return false, err
	}
	return moved, tx.Commit()
}

// returning finds the history of the browser d registers: the same
// subscription (endpoint and keys) as before, or the one it names as
// replaced. A history of the endpoint with other keys is not this browser.
func (s *SQLite) returning(ctx context.Context, tx *sql.Tx, d *Device) (history, bool, error) {
	h, ok, err := findHistory(ctx, tx, d.UserID, DeviceHash(d.Endpoint))
	if err != nil || (ok && h.keys == keysHash(d.P256dh, d.Auth)) {
		return h, ok, err
	}
	if d.PreviousEndpoint == "" || d.PreviousEndpoint == d.Endpoint {
		return history{}, false, nil
	}
	h, ok, err = findHistory(ctx, tx, d.UserID, DeviceHash(d.PreviousEndpoint))
	if err != nil || !ok {
		return history{}, false, err
	}
	// Its row is gone (signed out meanwhile): the history takes the new
	// subscription. It must not be linked to a row any more.
	var linked int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device_links WHERE history_id = $1`, h.id).Scan(&linked); err != nil || linked > 0 {
		return history{}, false, err
	}
	if err := rekeyHistory(ctx, tx, h.id, d.UserID, d.Endpoint, d.P256dh, d.Auth); err != nil {
		return history{}, false, err
	}
	return h, true, nil
}

// registerAgain updates the row of a browser that registers its
// subscription again: new keys and details, the same row. A name the
// person chose stays. A failing device with a new subscription starts
// again, keeping what it confirmed: new keys, or another push key than
// the one it was recorded with. The same subscription again stays
// failing: it is the one the push service refused (see DeviceGone).
func (s *SQLite) registerAgain(ctx context.Context, tx *sql.Tx, existing Device, d *Device) error {
	label := d.Label
	if existing.Renamed {
		label = existing.Label
	}
	state, reason := existing.State, existing.StateReason
	same := existing.P256dh == d.P256dh && existing.Auth == d.Auth && (d.VAPIDKey == "" || d.VAPIDKey == existing.VAPIDKey)
	if state == DeviceFailing && !same {
		state, reason = restarted(existing.LastReceivedAt), ""
	}
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET push_p256dh = $1, push_auth = $2, label = $3, user_agent = $4,
		platform = $5, installed = $6, origin = $7, last_seen_at = $8, state = $9, state_reason = $10 WHERE id = $11`,
		d.P256dh, d.Auth, label, d.UserAgent, d.Platform, d.Installed, d.Origin, d.LastSeenAt, state, reason, existing.ID); err != nil {
		return err
	}
	d.ID, d.State, d.StateReason, d.CreatedAt, d.Label, d.Renamed = existing.ID, state, reason, existing.CreatedAt, label, existing.Renamed
	d.LastSentAt, d.LastReceivedAt = existing.LastSentAt, existing.LastReceivedAt
	d.WorkerBuild, d.WorkerSeenAt, d.LastError = existing.WorkerBuild, existing.WorkerSeenAt, existing.LastError
	d.HistoryID, d.ConfirmedBuild, d.FailedAt, d.FailedReason = existing.HistoryID, existing.ConfirmedBuild, existing.FailedAt, existing.FailedReason
	if d.HistoryID == 0 {
		if err := newHistory(ctx, tx, d); err != nil {
			return err
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE device_histories SET keys_hash = $1 WHERE id = $2`,
		keysHash(d.P256dh, d.Auth), d.HistoryID); err != nil {
		return err
	}
	return s.finishRegistration(ctx, tx, d)
}

// finishRegistration records the push key and the build the page
// reported, ties the device to its session, and reads back what the
// registration changed.
func (s *SQLite) finishRegistration(ctx context.Context, tx *sql.Tx, d *Device) error {
	if err := setDeviceKey(ctx, tx, d.ID, d.VAPIDKey); err != nil {
		return err
	}
	if err := recordBuild(ctx, tx, d.ID, d.ReportedBuild, d.LastSeenAt); err != nil {
		return err
	}
	if err := tieDevice(ctx, tx, d); err != nil {
		return err
	}
	got, err := scanDevice(tx.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices d `+workerJoin+` WHERE d.id = $1`, d.ID))
	if err != nil {
		return err
	}
	d.WorkerBuild, d.WorkerSeenAt, d.LastError = got.WorkerBuild, got.WorkerSeenAt, got.LastError
	d.HistoryID, d.ConfirmedBuild, d.FailedAt, d.FailedReason, d.Renamed = got.HistoryID, got.ConfirmedBuild, got.FailedAt, got.FailedReason, got.Renamed
	d.VAPIDKey = got.VAPIDKey
	return nil
}

// tieDevice records the session d was registered from (none keeps what it
// had), and fills d.SessionEndsAt.
func tieDevice(ctx context.Context, tx *sql.Tx, d *Device) error {
	if d.SessionHash == "" {
		return tx.QueryRowContext(ctx, `SELECT COALESCE(ds.session_hash, ''), COALESCE(s.expires_at, 0)
			FROM devices d LEFT JOIN device_sessions ds ON ds.device_id = d.id LEFT JOIN sessions s ON s.id_hash = ds.session_hash
			WHERE d.id = $1`, d.ID).Scan(&d.SessionHash, &d.SessionEndsAt)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_sessions (device_id, session_hash) VALUES ($1, $2)
		ON CONFLICT (device_id) DO UPDATE SET session_hash = excluded.session_hash`, d.ID, d.SessionHash); err != nil {
		return err
	}
	return tx.QueryRowContext(ctx, `SELECT expires_at FROM sessions WHERE id_hash = $1`, d.SessionHash).Scan(&d.SessionEndsAt)
}
