// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
)

// QuietHours is a user's quiet hours (docs/specs/M6b.md, section 7). Start
// and End are minutes of the day in Timezone; a period begins at Start on
// each day in Days (bit 1<<time.Weekday) and ends at the next End. During
// one, a message below MinPriority is not pushed.
type QuietHours struct {
	Enabled     bool
	Start, End  int
	Days        int
	Timezone    string
	MinPriority int
}

// DefaultQuietHours is a user's before they set any: off, 22:00 to 07:00
// every day, still notifying from priority 5.
func DefaultQuietHours() QuietHours {
	return QuietHours{Start: 22 * 60, End: 7 * 60, Days: 0x7f, MinPriority: 5}
}

// QuietHours returns the user's quiet hours, or the defaults.
func (s *SQLite) QuietHours(ctx context.Context, userID int64) (QuietHours, error) {
	q := DefaultQuietHours()
	err := s.reader.QueryRowContext(ctx, `SELECT enabled, start_minute, end_minute, days, timezone, min_priority
		FROM quiet_hours WHERE user_id = $1`, userID).Scan(&q.Enabled, &q.Start, &q.End, &q.Days, &q.Timezone, &q.MinPriority)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultQuietHours(), nil
	}
	return q, err
}

// SetQuietHours stores the user's quiet hours.
func (s *SQLite) SetQuietHours(ctx context.Context, userID int64, q QuietHours, now int64) error {
	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO quiet_hours (user_id, enabled, start_minute, end_minute, days, timezone, min_priority, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (user_id) DO UPDATE SET enabled = excluded.enabled, start_minute = excluded.start_minute,
			end_minute = excluded.end_minute, days = excluded.days, timezone = excluded.timezone,
			min_priority = excluded.min_priority, updated_at = excluded.updated_at`,
		userID, q.Enabled, q.Start, q.End, q.Days, q.Timezone, q.MinPriority, now)
	return err
}
