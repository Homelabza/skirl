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
	err = q.QueryRowContext(ctx, `SELECT n.time, l.group_seq, l.began FROM message_groups l CROSS JOIN messages n ON n.seq = l.seq
		WHERE l.key = $1 AND l.seq < $2 AND `+member("n", "$3")+` ORDER BY l.seq DESC LIMIT 1`, key, m.Seq, m.Time).
		Scan(&last, &nGroup, &nBegan)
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

// groupStats reads each group's messages still in it at now: how many,
// and the times of the oldest and the newest.
func groupStats(ctx context.Context, q queryer, groupSeqs []int64, now int64) (map[int64]Group, error) {
	out := make(map[int64]Group, len(groupSeqs))
	if len(groupSeqs) == 0 {
		return out, nil
	}
	var a args
	n := a.add(now)
	rows, err := q.QueryContext(ctx, `SELECT l.group_seq, count(*), min(n.time), max(n.time)
		FROM message_groups l CROSS JOIN messages n ON n.seq = l.seq
		WHERE l.group_seq IN (`+topicList(groupSeqs, &a)+`) AND `+member("n", n)+` GROUP BY l.group_seq`, a...)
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
	rows, err := q.QueryContext(ctx, `SELECT l.seq, l.group_seq FROM message_groups l CROSS JOIN messages n ON n.seq = l.seq
		WHERE l.seq IN (`+topicList(seqs, &a)+`) AND `+member("n", n), a...)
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
