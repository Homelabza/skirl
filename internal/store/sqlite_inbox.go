// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"math"
	"slices"
	"strings"
)

// inboxChunk bounds how many topics one list query covers. Each topic is
// one arm of a UNION ALL, and SQLite allows 500 arms per statement.
const inboxChunk = 64

// subscribe inserts a subscription unless there is one. Its high-water mark
// is the topic's newest message (so what is stored counts as read), or 0.
func subscribe(ctx context.Context, q queryer, userID, topicID int64, fromStart bool, now int64) (bool, error) {
	// INSERT ... SELECT needs a WHERE before ON CONFLICT (an SQLite parsing rule).
	res, err := q.ExecContext(ctx, `
		INSERT INTO subscriptions (user_id, topic_id, read_through_seq, created_at)
		SELECT $1, $2, CASE WHEN $3 THEN 0 ELSE COALESCE((SELECT MAX(seq) FROM messages WHERE topic_id = $2), 0) END,
		       CASE WHEN $4 > 0 THEN $4 ELSE CAST(strftime('%s', 'now') AS INTEGER) END
		WHERE true
		ON CONFLICT (user_id, topic_id) DO NOTHING`, userID, topicID, fromStart, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// dropUnreadable removes a subscription the user can no longer read through
// a grant, unless the topic's visibility or the user's role still lets them.
func dropUnreadable(ctx context.Context, q queryer, userID, topicID int64) error {
	_, err := q.ExecContext(ctx, `
		DELETE FROM subscriptions WHERE user_id = $1 AND topic_id = $2
		AND NOT EXISTS (SELECT 1 FROM topics WHERE id = $2 AND visibility IN ($3, $4))
		AND NOT EXISTS (SELECT 1 FROM users WHERE id = $1 AND role = $5)`,
		userID, topicID, VisibilityPublicRead, VisibilityPublic, RoleAdmin)
	return err
}

// Subscribe adds a topic to the user's inbox.
func (s *SQLite) Subscribe(ctx context.Context, userID, topicID int64, fromStart bool, now int64) (bool, error) {
	return subscribe(ctx, s.writer, userID, topicID, fromStart, now)
}

// Unsubscribe removes a topic from the user's inbox.
func (s *SQLite) Unsubscribe(ctx context.Context, userID, topicID int64) (bool, error) {
	res, err := s.writer.ExecContext(ctx, `DELETE FROM subscriptions WHERE user_id = $1 AND topic_id = $2`, userID, topicID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Subscriptions lists the user's subscribed topics with their grant.
func (s *SQLite) Subscriptions(ctx context.Context, workspaceID, userID int64) ([]SubscribedTopic, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+topicCols+`, a.can_read, a.can_publish, s.read_through_seq`+topicFrom+`
		JOIN subscriptions s ON s.topic_id = t.id AND s.user_id = $2
		LEFT JOIN topic_access a ON a.topic_id = t.id AND a.user_id = $2
		WHERE t.workspace_id = $1 ORDER BY lower(t.name)`, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SubscribedTopic
	for rows.Next() {
		var st SubscribedTopic
		if st.Topic, err = scanTopic(rows, &nullBool{&st.Grant.CanRead}, &nullBool{&st.Grant.CanPublish}, &st.ReadThroughSeq); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// live is the condition for a message a list may show.
func live(a *args, now int64) string {
	return `m.expires > ` + a.add(now) + ` AND m.deleted_at IS NULL AND ` + visible + ` AND ` + newest
}

// TopicStats counts, per topic, the user's unread messages: those above
// the high-water mark, less the ones marked read there, plus the ones
// marked unread below it. Three grouped queries per chunk of topics: one
// index-only range scan per subscribed topic, one pass over the user's read
// marks, and one index lookup per topic for the newest message.
func (s *SQLite) TopicStats(ctx context.Context, userID int64, topicIDs []int64, now int64) (map[int64]TopicStats, error) {
	out := make(map[int64]TopicStats, len(topicIDs))
	for chunk := range slices.Chunk(topicIDs, 400) {
		if err := s.topicStats(ctx, userID, chunk, now, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *SQLite) topicStats(ctx context.Context, userID int64, ids []int64, now int64, out map[int64]TopicStats) error {
	var a args
	u, n, urgent := a.add(userID), a.add(now), a.add(UrgentPriority)
	in := topicList(ids, &a)
	alive := `m.expires > ` + n + ` AND m.deleted_at IS NULL AND ` + visible + ` AND ` + newest
	// A group of repeats counts once, as its newest message.
	counted := alive + ` AND ` + joinedHead(n)
	isUrgent := `COALESCE(m.priority, 3) >= ` + urgent
	queries := []string{
		// Topic, whether subscribed, newest message time.
		`SELECT t.id, s.user_id IS NOT NULL,
			COALESCE((SELECT m.time FROM messages m WHERE m.topic_id = t.id AND ` + alive + ` ORDER BY m.seq DESC LIMIT 1), 0), 0, 0,
			COALESCE(s.muted_until, 0), COALESCE(s.min_priority, 1)
		FROM topics t LEFT JOIN subscriptions s ON s.topic_id = t.id AND s.user_id = ` + u + ` WHERE t.id IN (` + in + `)`,
		// Everything above the high-water mark.
		`SELECT m.topic_id, 1, 0, count(*), sum(` + isUrgent + `)
		FROM subscriptions s JOIN messages m ON m.topic_id = s.topic_id AND m.seq > s.read_through_seq` + headJoin + `
		WHERE s.user_id = ` + u + ` AND s.topic_id IN (` + in + `) AND ` + counted + ` GROUP BY m.topic_id`,
		// Marks that differ: read above the mark (-1 each), unread below (+1 each).
		`SELECT m.topic_id, 1, 0, sum(CASE WHEN rm.read THEN -1 ELSE 1 END), sum(CASE WHEN rm.read THEN -1 ELSE 1 END * (` + isUrgent + `))
		FROM read_marks rm JOIN messages m ON m.seq = rm.message_seq
		JOIN subscriptions s ON s.user_id = rm.user_id AND s.topic_id = m.topic_id` + headJoin + `
		WHERE rm.user_id = ` + u + ` AND m.topic_id IN (` + in + `) AND ` + counted + `
		AND ((rm.read = 1 AND m.seq > s.read_through_seq) OR (rm.read = 0 AND m.seq <= s.read_through_seq))
		GROUP BY m.topic_id`,
	}
	for i, query := range queries {
		rows, err := s.reader.QueryContext(ctx, query, a...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, last, muted int64
			var sub bool
			var unread, urgentN, minPrio int
			dest := []any{&id, &sub, &last, &unread, &urgentN}
			if i == 0 {
				dest = append(dest, &muted, &minPrio)
			}
			if err := rows.Scan(dest...); err != nil {
				_ = rows.Close()
				return err
			}
			st := out[id]
			if i == 0 {
				st.Subscribed, st.LastMessageTime, st.MutedUntil, st.MinPriority = sub, last, muted, minPrio
			}
			st.Unread += unread
			st.UnreadUrgent += urgentN
			out[id] = st
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}

// ListInbox is ListInboxPage's messages.
func (s *SQLite) ListInbox(ctx context.Context, q InboxQuery) ([]InboxMessage, error) {
	p, err := s.ListInboxPage(ctx, q)
	return p.Messages, err
}

// ListInboxPage finds the matching Seqs (per topic through the (topic_id,
// seq) index, or through the search index), then reads those rows.
func (s *SQLite) ListInboxPage(ctx context.Context, q InboxQuery) (InboxPage, error) {
	if len(q.Topics) == 0 || q.Limit <= 0 {
		return InboxPage{}, nil
	}
	var seqs []int64
	var cut bool
	var resume int64
	if q.Group != 0 {
		found, err := s.groupSeqs(ctx, q)
		if err != nil {
			return InboxPage{}, err
		}
		seqs = found
	} else if len(q.Search) > 0 {
		words := fts5Words(q.Search)
		if words == "" {
			return InboxPage{}, nil // nothing a word could match
		}
		found, r, err := s.search(ctx, q, words)
		if err != nil {
			return InboxPage{}, err
		}
		seqs, cut, resume = found, r > 0, r
		if cut {
			// Below resume some topic's matches were not looked at: what
			// another found there would leave a gap before the next page.
			seqs = slices.DeleteFunc(seqs, func(seq int64) bool { return seq < resume })
		}
	} else {
		for chunk := range slices.Chunk(q.Topics, inboxChunk) {
			found, err := s.listSeqs(ctx, q, chunk)
			if err != nil {
				return InboxPage{}, err
			}
			seqs = append(seqs, found...)
		}
	}
	slices.Sort(seqs)
	seqs = slices.Compact(seqs)
	slices.Reverse(seqs)
	if len(seqs) > q.Limit {
		seqs = seqs[:q.Limit]
	}
	ms, err := s.inboxRows(ctx, q, seqs)
	p := InboxPage{Messages: ms, CutShort: cut}
	if cut && resume != math.MaxInt64 && (q.Before == 0 || resume < q.Before) {
		p.Resume = resume
	}
	return p, err
}

// filters is what every arm of a list query checks besides the topic.
func filters(q InboxQuery, a *args) string {
	w := live(a, q.Now)
	if q.Before > 0 {
		w += ` AND m.seq < ` + a.add(q.Before)
	}
	if q.MinPriority > 0 {
		w += ` AND COALESCE(m.priority, 3) >= ` + a.add(q.MinPriority)
	}
	return w
}

// listSeqs takes, for each topic, its newest matching messages, so each
// topic costs at most Limit index entries however many messages others
// hold, plus the older messages of the groups it shows (a few index
// lookups each: joinedHead). With Unread, a topic contributes what lies above its
// high-water mark, and one more arm adds the messages marked unread below
// it.
func (s *SQLite) listSeqs(ctx context.Context, q InboxQuery, topics []InboxTopic) ([]int64, error) {
	var a args
	var arms []string
	for _, t := range topics {
		w := `m.topic_id = ` + a.add(t.ID) + ` AND ` + filters(q, &a) + ` AND ` + joinedHead(a.add(q.Now))
		if q.Unread {
			if t.ReadThrough == NotSubscribed {
				continue // nothing above an infinite mark
			}
			w += ` AND m.seq > ` + a.add(t.ReadThrough) + ` AND NOT EXISTS (SELECT 1 FROM read_marks rm
				WHERE rm.user_id = ` + a.add(q.UserID) + ` AND rm.message_seq = m.seq AND rm.read = 1)`
		}
		arms = append(arms, `SELECT seq FROM (SELECT m.seq FROM messages m`+headJoin+` WHERE `+w+
			` ORDER BY m.seq DESC LIMIT `+a.add(q.Limit)+`)`)
	}
	if q.Unread {
		below := make([]string, 0, len(topics))
		for _, t := range topics {
			below = append(below, `(m.topic_id = `+a.add(t.ID)+` AND m.seq <= `+a.add(t.ReadThrough)+`)`)
		}
		arms = append(arms, `SELECT seq FROM (SELECT m.seq FROM read_marks rm JOIN messages m ON m.seq = rm.message_seq`+headJoin+`
			WHERE rm.user_id = `+a.add(q.UserID)+` AND rm.read = 0 AND `+filters(q, &a)+` AND `+joinedHead(a.add(q.Now))+`
			AND (`+strings.Join(below, " OR ")+`)
			ORDER BY m.seq DESC LIMIT `+a.add(q.Limit)+`)`)
	}
	return s.seqs(ctx, strings.Join(arms, " UNION ALL "), a)
}

func (s *SQLite) seqs(ctx context.Context, query string, a args) ([]int64, error) {
	if query == "" {
		return nil, nil
	}
	rows, err := s.reader.QueryContext(ctx, query, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			return nil, err
		}
		out = append(out, seq)
	}
	return out, rows.Err()
}

// inboxRows reads the messages behind seqs, newest first, with the user's
// read state and their groups.
func (s *SQLite) inboxRows(ctx context.Context, q InboxQuery, seqs []int64) ([]InboxMessage, error) {
	if len(seqs) == 0 {
		return nil, nil
	}
	mark := make(map[int64]int64, len(q.Topics))
	for _, t := range q.Topics {
		mark[t.ID] = t.ReadThrough
	}
	var a args
	//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated; every value is bound
	query := `SELECT ` + messageColumns + `, rm.read, ` + updates + ` FROM messages m JOIN topics t ON t.id = m.topic_id
		LEFT JOIN read_marks rm ON rm.user_id = ` + a.add(q.UserID) + ` AND rm.message_seq = m.seq
		WHERE m.seq IN (` + topicList(seqs, &a) + `) ORDER BY m.seq DESC`
	rows, err := s.reader.QueryContext(ctx, query, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InboxMessage, 0, len(seqs))
	for rows.Next() {
		var rm sql.NullBool
		var n int
		m, err := scanMessage(rows, &rm, &n)
		if err == nil {
			s.linkFile(m)
		}
		if err != nil {
			return nil, err
		}
		read := m.Seq <= mark[m.TopicID]
		if rm.Valid {
			read = rm.Bool
		}
		out = append(out, InboxMessage{Message: m, Read: read, Updates: n})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ms := make([]*Message, len(out))
	for i, m := range out {
		ms[i] = m.Message
	}
	return out, fillGroups(ctx, s.reader, ms, q.Now)
}

// MessageByID returns an unexpired stored message.
func (s *SQLite) MessageByID(ctx context.Context, workspaceID int64, id string, now int64) (*Message, error) {
	var a args
	query := `SELECT ` + messageColumns + ` FROM messages m JOIN topics t ON t.id = m.topic_id
		WHERE m.id = ` + a.add(id) + ` AND m.workspace_id = ` + a.add(workspaceID) + ` AND m.expires > ` + a.add(now) +
		` AND m.deleted_at IS NULL AND ` + visible // an earlier version opens too
	ms, err := s.query(ctx, query, a)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, ErrNotFound
	}
	return ms[0], fillGroups(ctx, s.reader, ms, now)
}

// defaultRead is the read state a message has without a mark.
const defaultRead = `$2 <= COALESCE((SELECT read_through_seq FROM subscriptions WHERE user_id = $1 AND topic_id = $3), $4)`

// IsRead reports the user's read state of m.
func (s *SQLite) IsRead(ctx context.Context, userID int64, m *Message) (bool, error) {
	var read bool
	err := s.reader.QueryRowContext(ctx,
		`SELECT COALESCE((SELECT read FROM read_marks WHERE user_id = $1 AND message_seq = $2), `+defaultRead+`)`,
		userID, m.Seq, m.TopicID, NotSubscribed).Scan(&read)
	return read, err
}

// SetRead stores a mark only where read differs from what the high-water
// mark says, so marks stay exceptions.
func (s *SQLite) SetRead(ctx context.Context, userID int64, m *Message, read bool) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var def bool
	if err := tx.QueryRowContext(ctx, `SELECT `+defaultRead, userID, m.Seq, m.TopicID, NotSubscribed).Scan(&def); err != nil {
		return err
	}
	if def == read {
		_, err = tx.ExecContext(ctx, `DELETE FROM read_marks WHERE user_id = $1 AND message_seq = $2`, userID, m.Seq)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO read_marks (user_id, message_seq, read) VALUES ($1, $2, $3)
			ON CONFLICT (user_id, message_seq) DO UPDATE SET read = excluded.read`, userID, m.Seq, read)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// MarkAllRead raises the high-water marks and drops the marks below them.
// A mark never goes above the newest seq stored: no request can mark read
// a message that does not exist yet.
func (s *SQLite) MarkAllRead(ctx context.Context, userID int64, topicIDs []int64, through int64) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var newest int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(seq), 0) FROM messages`).Scan(&newest); err != nil {
		return err
	}
	through = min(through, newest)
	for chunk := range slices.Chunk(topicIDs, 400) {
		var a args
		u, th := a.add(userID), a.add(through)
		in := topicList(chunk, &a)
		//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated
		if _, err := tx.ExecContext(ctx, `UPDATE subscriptions SET read_through_seq = max(read_through_seq, `+th+`)
			WHERE user_id = `+u+` AND topic_id IN (`+in+`)`, a...); err != nil {
			return err
		}
		//nolint:gosec // G202: as above
		if _, err := tx.ExecContext(ctx, `DELETE FROM read_marks WHERE user_id = `+u+` AND message_seq <= `+th+`
			AND EXISTS (SELECT 1 FROM messages m WHERE m.seq = read_marks.message_seq AND m.topic_id IN (`+in+`))`, a...); err != nil {
			return err
		}
	}
	return tx.Commit()
}
