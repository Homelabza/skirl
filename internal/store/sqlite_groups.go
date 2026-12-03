// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Repeat groups (groups.go; migration 0036). Every message stays a row of
// its own; message_groups says which group it is in. A message is still
// one of its group (member) while it is stored (not expired, not deleted)
// and no update sent under its id replaced it (ntfy lets any message be
// updated by its id: the update is a message of its own, and the list
// shows it instead). Deletes and the retention job take a message's row
// with it (ON DELETE CASCADE), so nothing here outlives its message.

// member holds for the message aliased n, of a message_groups row, that is
// still one of its group at now (a placeholder). A grouped message has no
// sequence id, so its sequence is its id: a later version names that.
func member(n, now string) string {
	return n + `.expires > ` + now + ` AND ` + n + `.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM messages rv
		WHERE rv.topic_id = ` + n + `.topic_id AND rv.sequence_id = ` + n + `.id AND rv.seq > ` + n + `.seq
		AND rv.event = 'message' AND rv.scheduled = 0)`
}

// headJoin and joinedHead together hold for a message m that a list shows
// and counts: m is in no group, or no later message is still one of its
// group at now (a placeholder). A list shows a group as one row, its
// newest message, and counts it once (RC7). m's own group row is joined
// (one seek: a subquery per row cost a list of 50 with no group at all a
// third more, BenchmarkGroups), and the later rows of its group are looked
// for only when it has one: by (group_seq, seq), then their messages by
// seq, in that order (CROSS JOIN).
const headJoin = ` LEFT JOIN message_groups gh ON gh.seq = m.seq`

func joinedHead(now string) string {
	return `(gh.seq IS NULL OR NOT EXISTS (SELECT 1 FROM message_groups gl CROSS JOIN messages gn ON gn.seq = gl.seq
		WHERE gl.group_seq = gh.group_seq AND gl.seq > gh.seq AND ` + member("gn", now) + `))`
}

// topicGrouping is the topic's setting: its row, or DefaultGrouping.
func topicGrouping(ctx context.Context, q queryer, topicID int64) (Grouping, error) {
	g := DefaultGrouping
	err := q.QueryRowContext(ctx, `SELECT repeats, quiet_minutes FROM topic_grouping WHERE topic_id = $1`, topicID).
		Scan(&g.Repeats, &g.QuietMinutes)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultGrouping, nil
	}
	return g, err
}

// groupable reports whether m may be in a group at all: a delivered
// message (not a clear or delete, not one waiting for its time), stored,
// sent without a sequence id (one with an id replaces its predecessor
// already).
func groupable(m *Message) bool {
	return m.EventName() == EventMessage && !m.Scheduled && m.SequenceID == "" && m.Expires > 0
}

// newestOfKind is N: the newest message of key $1 below seq $2 still one
// of its group at $3 (through message_groups_key, newest first).
var newestOfKind = `SELECT n.time, l.group_seq, l.began FROM message_groups l CROSS JOIN messages n ON n.seq = l.seq
	WHERE l.key = $1 AND l.seq < $2 AND ` + member("n", "$3") + ` ORDER BY l.seq DESC LIMIT 1`

// groupMessage puts m, just inserted through q (in the insert's
// transaction), in its group: the open group of its kind, or a new one,
// and sets m.Group. The newest message of its kind still one of its
// group (N) decides: the group is open while m comes less than the quiet
// time after N and less than GroupLongestLife after the group began.
// SQLite has one writer, so nothing else inserts between the read and the
// write (docs/SPEC.md, section 6, says what PostgreSQL needs).
func groupMessage(ctx context.Context, q queryer, m *Message) error {
	m.Group = nil
	if !groupable(m) {
		return nil
	}
	g, err := topicGrouping(ctx, q, m.TopicID)
	if err != nil || !g.Repeats {
		return err
	}
	key := GroupKey(m.TopicID, m.Priority, GroupSubject(m.Title, m.Body), m.GroupSender)
	groupSeq, began := m.Seq, m.Time
	var last, nGroup, nBegan int64
	err = q.QueryRowContext(ctx, newestOfKind, key, m.Seq, m.Time).Scan(&last, &nGroup, &nBegan)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	case m.Time-last < int64(g.QuietMinutes)*60 && m.Time-nBegan < int64(GroupLongestLife/time.Second):
		groupSeq, began = nGroup, nBegan
	}
	if _, err := q.ExecContext(ctx, `INSERT INTO message_groups (seq, key, group_seq, began) VALUES ($1, $2, $3, $4)`,
		m.Seq, key, groupSeq, began); err != nil {
		return err
	}
	stats, err := groupStats(ctx, q, []int64{groupSeq}, m.Time)
	if err != nil {
		return err
	}
	if st, ok := stats[groupSeq]; ok {
		m.Group = &st
	}
	return nil
}

// groupStatsQuery counts the messages still in the groups in (a list of
// placeholders) at now, by group (message_groups_group).
func groupStatsQuery(in, now string) string {
	return `SELECT l.group_seq, count(*), min(n.time), max(n.time) FROM message_groups l CROSS JOIN messages n ON n.seq = l.seq
		WHERE l.group_seq IN (` + in + `) AND ` + member("n", now) + ` GROUP BY l.group_seq`
}

// groupStats reads each group's messages still in it at now: how many,
// and the times of the oldest and the newest.
func groupStats(ctx context.Context, q queryer, groupSeqs []int64, now int64) (map[int64]Group, error) {
	out := make(map[int64]Group, len(groupSeqs))
	if len(groupSeqs) == 0 {
		return out, nil
	}
	var a args
	n := a.add(now)
	rows, err := q.QueryContext(ctx, groupStatsQuery(topicList(groupSeqs, &a), n), a...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var g Group
		if err := rows.Scan(&g.Seq, &g.Count, &g.First, &g.Last); err != nil {
			return nil, err
		}
		out[g.Seq] = g
	}
	return out, rows.Err()
}

// groupsOfQuery finds which of the messages in (a list of placeholders)
// are still one of a group at now, and which (by their keys).
func groupsOfQuery(in, now string) string {
	return `SELECT l.seq, l.group_seq FROM message_groups l CROSS JOIN messages n ON n.seq = l.seq
		WHERE l.seq IN (` + in + `) AND ` + member("n", now)
}

// fillGroups sets Group on each of ms that is still one of a group at now.
func fillGroups(ctx context.Context, q queryer, ms []*Message, now int64) error {
	if len(ms) == 0 {
		return nil
	}
	seqs := make([]int64, len(ms))
	for i, m := range ms {
		seqs[i] = m.Seq
	}
	var a args
	n := a.add(now)
	rows, err := q.QueryContext(ctx, groupsOfQuery(topicList(seqs, &a), n), a...)
	if err != nil {
		return err
	}
	in := map[int64]int64{}
	var groups []int64
	for rows.Next() {
		var seq, gs int64
		if err := rows.Scan(&seq, &gs); err != nil {
			_ = rows.Close()
			return err
		}
		in[seq] = gs
		groups = append(groups, gs)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	stats, err := groupStats(ctx, q, groups, now)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if st, ok := stats[in[m.Seq]]; ok && in[m.Seq] != 0 {
			m.Group = &st
		}
	}
	return nil
}

// sequenceSender is the sender of the sequence sid of topicID as repeats
// count it (SenderKey): who claimed it when its message was published.
// A scheduled message was claimed under its own id then, so it is grouped
// by its sender when it is delivered. "" if nobody claimed it.
func sequenceSender(ctx context.Context, q queryer, topicID int64, sid string) (string, error) {
	var o SequenceOwner
	err := q.QueryRowContext(ctx, `SELECT kind, user_id, token_id FROM sequence_owners WHERE topic_id = $1 AND sequence_id = $2`,
		topicID, sid).Scan(&o.Kind, &o.UserID, &o.TokenID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return SenderKey(o), nil
}

// groupSeqs lists the messages of group q.Group in q's topic still in it,
// newest first, below q.Before: the group's own page (GroupPage).
func (s *SQLite) groupSeqs(ctx context.Context, q InboxQuery) ([]int64, error) {
	var a args
	ids := make([]int64, len(q.Topics))
	for i, t := range q.Topics {
		ids[i] = t.ID
	}
	w := `l.group_seq = ` + a.add(q.Group) + ` AND m.topic_id IN (` + topicList(ids, &a) + `) AND ` + member("m", a.add(q.Now))
	if q.Before > 0 {
		w += ` AND l.seq < ` + a.add(q.Before)
	}
	return s.seqs(ctx, groupPageQuery(w, a.add(q.Limit)), a)
}

// groupPageQuery is a group's messages where w, newest first, at most
// limit (message_groups_group, newest first: no sort).
func groupPageQuery(w, limit string) string {
	return `SELECT l.seq FROM message_groups l CROSS JOIN messages m ON m.seq = l.seq WHERE ` + w + `
		ORDER BY l.seq DESC LIMIT ` + limit
}

// SetGroupRead marks every message still in group groupSeq of topicID
// read or unread for the user, as SetRead does one: a mark only where it
// differs from what the high-water mark says.
func (s *SQLite) SetGroupRead(ctx context.Context, userID, topicID, groupSeq int64, read bool, now int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	through := NotSubscribed
	err = tx.QueryRowContext(ctx, `SELECT read_through_seq FROM subscriptions WHERE user_id = $1 AND topic_id = $2`, userID, topicID).Scan(&through)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	members := `SELECT l.seq FROM message_groups l CROSS JOIN messages n ON n.seq = l.seq
		WHERE l.group_seq = $2 AND n.topic_id = $3 AND ` + member("n", "$4")
	// Where the high-water mark already says so, no mark; elsewhere one.
	//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated; every value is bound
	if _, err := tx.ExecContext(ctx, `DELETE FROM read_marks WHERE user_id = $1 AND message_seq IN (`+members+`)
		AND (message_seq <= $5) = $6`, userID, groupSeq, topicID, now, through, read); err != nil {
		return err
	}
	//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated; every value is bound
	if _, err := tx.ExecContext(ctx, `INSERT INTO read_marks (user_id, message_seq, read)
		SELECT $1, seq, $6 FROM (`+members+`) WHERE (seq <= $5) != $6
		ON CONFLICT (user_id, message_seq) DO UPDATE SET read = excluded.read`, userID, groupSeq, topicID, now, through, read); err != nil {
		return err
	}
	return tx.Commit()
}

// GroupingSaved counts what grouping saved (GroupingQuery). Both counts go
// from the messages of the window (messages_workspace_time, or
// messages_topic_time for one topic) to their group row and their
// deliveries by index: a day of messages, not every delivery ever made.
func (s *SQLite) GroupingSaved(ctx context.Context, q GroupingQuery) (GroupingSaved, error) {
	var a args
	ws, since := a.add(q.WorkspaceID), a.add(q.Since)
	w := `m.workspace_id = ` + ws + ` AND m.time >= ` + since
	if q.TopicID != 0 {
		w = `m.topic_id = ` + a.add(q.TopicID) + ` AND m.time >= ` + since + ` AND m.workspace_id = ` + ws
	}
	devices := ``
	if q.UserID != 0 {
		devices = ` AND x.device_id IN (SELECT id FROM devices WHERE user_id = ` + a.add(q.UserID) + `)`
	}
	var out GroupingSaved
	err := s.reader.QueryRowContext(ctx, groupingSavedQuery(w, since, devices), a...).Scan(&out.Repeats, &out.Saved)
	return out, err
}

// groupingSavedQuery counts, of the messages where w, those that joined a
// group, and their deliveries made from since on that did not alert,
// where devices (a condition on x, or "").
func groupingSavedQuery(w, since, devices string) string {
	return `SELECT
		(SELECT count(*) FROM messages m CROSS JOIN message_groups g ON g.seq = m.seq WHERE ` + w + ` AND g.seq != g.group_seq),
		(SELECT count(*) FROM messages m CROSS JOIN deliveries x ON x.message_seq = m.seq
			CROSS JOIN delivery_groups dg ON dg.delivery_id = x.id
			WHERE ` + w + ` AND x.created_at >= ` + since + ` AND dg.grouped = 1` + devices + `)`
}
