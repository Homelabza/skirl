// SPDX-License-Identifier: AGPL-3.0-only

package store

import "context"

// Sequences (docs/specs/M6b.md, section 3).

// inSequence matches the messages of sequence $2 in topic $1: those that
// name it, and the one whose own id it is.
const inSequence = `m.topic_id = $1 AND m.event = 'message' AND (m.sequence_id = $2 OR (m.sequence_id = '' AND m.id = $2))`

// sequenceRows is inSequence for DELETE, which takes no table alias.
const sequenceRows = `topic_id = $1 AND event = 'message' AND (sequence_id = $2 OR (sequence_id = '' AND id = $2))`

// updates counts the earlier versions of m's sequence (a column of inbox
// rows): those that name the sequence, plus the first message when the
// sequence is its id. Two counts, not one with an OR: an OR here kept SQLite
// from using an index, so every inbox row scanned all the older messages of
// its topic, and a page of 50 in a topic of 200,000 took seconds (found by
// test/load; TestInboxQueriesUseIndexes guards it). The two never overlap:
// the first needs a non-empty sequence_id, the second an empty one.
const updates = `((SELECT count(*) FROM messages o WHERE o.topic_id = m.topic_id
	AND o.sequence_id = (CASE WHEN m.sequence_id = '' THEN m.id ELSE m.sequence_id END)
	AND o.seq < m.seq AND o.event = 'message' AND o.scheduled = 0)
	+ (SELECT count(*) FROM messages o WHERE m.sequence_id != '' AND o.id = m.sequence_id
	AND o.sequence_id = '' AND o.topic_id = m.topic_id AND o.seq < m.seq AND o.event = 'message' AND o.scheduled = 0))`

// SequenceVersions lists a sequence's delivered, unexpired messages, newest
// first, each with its group.
func (s *SQLite) SequenceVersions(ctx context.Context, topicID int64, sequence string, now int64) ([]*Message, error) {
	ms, err := s.query(ctx, `SELECT `+messageColumns+` FROM messages m JOIN topics t ON t.id = m.topic_id
		WHERE `+inSequence+` AND m.scheduled = 0 AND m.expires > $3 ORDER BY m.seq DESC`, args{topicID, sequence, now})
	if err != nil {
		return nil, err
	}
	return ms, fillGroups(ctx, s.reader, ms, now)
}

// DeleteSequence removes every message of a sequence, scheduled ones too,
// with their deliveries and read marks (they cascade); their files expire
// now, so they count no more and the next sweep removes them. It reports
// how many messages went.
func (s *SQLite) DeleteSequence(ctx context.Context, topicID int64, sequence string, now int64) (int64, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE attachments SET expires = min(expires, $3)
		WHERE message_id IN (SELECT id FROM messages WHERE `+sequenceRows+`)`, topicID, sequence, now); err != nil {
		return 0, err
	}
	// Where they were, for since=<their id> (ntfy keeps the rows): nothing
	// they said, only until they would have expired.
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO deleted_messages (id, topic_id, seq, expires)
		SELECT id, topic_id, seq, expires FROM messages WHERE `+sequenceRows, topicID, sequence); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE `+sequenceRows, topicID, sequence)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if n > 0 {
		s.forget(ctx)
	}
	return n, nil
}

// DeleteScheduledSequence removes a sequence's messages that are still
// waiting for their time: an update replaces them, as in ntfy.
func (s *SQLite) DeleteScheduledSequence(ctx context.Context, topicID int64, sequence string) (int64, error) {
	res, err := s.writer.ExecContext(ctx, `DELETE FROM messages WHERE `+sequenceRows+` AND scheduled = 1`, topicID, sequence)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err == nil && n > 0 {
		s.forget(ctx)
	}
	return n, err
}

// SubscriberIDs lists the users with the topic in their inbox.
func (s *SQLite) SubscriberIDs(ctx context.Context, topicID int64) ([]int64, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT user_id FROM subscriptions WHERE topic_id = $1 ORDER BY user_id`, topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SequenceDevices lists the devices that were sent a version of a sequence
// (the push service took it, or the device confirmed it). A delete takes
// the delivery rows, so this is read before it (docs/specs/T4.md, item 2).
func (s *SQLite) SequenceDevices(ctx context.Context, topicID int64, sequence string) ([]Device, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices d `+workerJoin+` WHERE d.id IN (
		SELECT dl.device_id FROM deliveries dl JOIN messages m ON m.seq = dl.message_seq
		WHERE `+inSequence+` AND dl.status IN ('sent', 'received')) ORDER BY d.id`, topicID, sequence)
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

// SequenceEvent is a clear or a delete of a sequence.
type SequenceEvent struct {
	TopicID  int64
	Sequence string
	Event    string // EventClear or EventDelete
	Time     int64
}

// notSentAgain holds for an event row m whose sequence has no message
// newer than it. Two NOT EXISTS, not one with an OR, and +v.time (which no
// index may serve), so each finds the newer message by the sequence or the
// id, not among the topic's messages since (see updates;
// TestSequenceEventQueriesUseIndexes).
const notSentAgain = `NOT EXISTS (SELECT 1 FROM messages v WHERE v.topic_id = m.topic_id AND v.sequence_id = m.sequence_id
		AND v.event = 'message' AND v.scheduled = 0 AND +v.time > m.time)
	AND NOT EXISTS (SELECT 1 FROM messages v WHERE v.id = m.sequence_id AND v.sequence_id = '' AND v.topic_id = m.topic_id
		AND v.event = 'message' AND v.scheduled = 0 AND +v.time > m.time)`

// RecentSequenceEvents lists the clears and deletes in the topics at or
// after since, newest first, at most limit: one per sequence (its latest),
// and none for a sequence sent again after it.
func (s *SQLite) RecentSequenceEvents(ctx context.Context, topicIDs []int64, since int64, limit int) ([]SequenceEvent, error) {
	if len(topicIDs) == 0 || limit <= 0 {
		return nil, nil
	}
	var a args
	in := topicList(topicIDs, &a)
	//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated
	rows, err := s.reader.QueryContext(ctx, `SELECT m.topic_id, m.sequence_id, m.event, max(m.time) FROM messages m
		WHERE m.topic_id IN (`+in+`) AND m.time >= `+a.add(since)+` AND m.event IN ('message_clear', 'message_delete')
		AND `+notSentAgain+`
		GROUP BY m.topic_id, m.sequence_id ORDER BY max(m.time) DESC, max(m.seq) DESC LIMIT `+a.add(limit), a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SequenceEvent
	for rows.Next() {
		var e SequenceEvent
		if err := rows.Scan(&e.TopicID, &e.Sequence, &e.Event, &e.Time); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
