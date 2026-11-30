// SPDX-License-Identifier: AGPL-3.0-only

package store

import "context"

// Deleting what people sent (SEC2 DATA1): a deleted message is gone from
// the tables, the search index (migration 0022), the pages of the file
// (secure_delete) and the write-ahead log (forget); large deletes go a
// batch at a time.

// deleteBatch is how many messages one transaction of a large delete
// removes. Each delete takes its words out of the search index at once
// (migration 0022), which costs up to half a millisecond a message, so a
// large delete is a run of short transactions: publishes wait for one
// batch, never for the whole delete.
const deleteBatch = 500

// forget follows a delete of something people sent (messages, captures):
// the delete zeroed it in the pages (secure_delete), but the write-ahead
// log still holds the pages as they were before. A passive checkpoint
// copies the log into the database file, and the next write then starts
// the log afresh, cut to nothing (journal_size_limit 0), so the old copies
// go with it. Passive waits for nobody: a reader still on the old pages
// keeps them until a later checkpoint, at most minutes. Its failure is no
// failure of the delete, and a later checkpoint does the same.
func (s *SQLite) forget(ctx context.Context) {
	_, _ = s.writer.ExecContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`)
}

// deleteMessages removes the messages that where (a condition on
// messages, with $1 bound to arg) selects, a batch per transaction, and
// counts them.
func (s *SQLite) deleteMessages(ctx context.Context, where string, arg any) (int64, error) {
	var total int64
	defer func() {
		if total > 0 {
			s.forget(ctx)
		}
	}()
	for {
		//nolint:gosec // G202: where is fixed SQL of this package's callers; every value is bound
		res, err := s.writer.ExecContext(ctx, `DELETE FROM messages WHERE seq IN (SELECT seq FROM messages WHERE `+where+` LIMIT $2)`,
			arg, deleteBatch)
		if err != nil {
			return total, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += n
		if n < deleteBatch {
			return total, nil
		}
	}
}

// DeleteExpired removes messages whose expiry is at or before now.
func (s *SQLite) DeleteExpired(ctx context.Context, now int64) (int64, error) {
	n, err := s.deleteMessages(ctx, `expires <= $1`, now)
	if err != nil {
		return n, err
	}
	if _, err := s.writer.ExecContext(ctx, `DELETE FROM deleted_messages WHERE expires <= $1`, now); err != nil {
		return n, err
	}
	if _, err := s.writer.ExecContext(ctx, `DELETE FROM sequence_owners WHERE expires <= $1`, now); err != nil {
		return n, err
	}
	return n, nil
}
