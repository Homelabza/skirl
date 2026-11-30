// SPDX-License-Identifier: AGPL-3.0-only

package store

import "context"

// The senders of each topic, by the template they post with (SEC3, A3;
// migrations/0031_topic_senders.sql).

// TopicSender is one template that has posted to a topic: when first and
// last, and the revision its sender's files say they are ("" when the
// sender does not say; a release's name, as an older Skirl stored it,
// which internal/api reads as its revision).
type TopicSender struct {
	TopicID  int64
	Template string
	Files    string
	FirstAt  int64
	LastAt   int64
}

// SenderStore records and lists the senders of topics.
type SenderStore interface {
	// NoteSender records that template posted to the topic at at, with the
	// files its sender reported ("" keeps what was known).
	NoteSender(ctx context.Context, topicID int64, template, files string, at int64) error
	// TopicSenders lists the senders of the given topics, newest first in each.
	TopicSenders(ctx context.Context, topicIDs []int64) (map[int64][]TopicSender, error)
}

// NoteSender records that template posted to the topic at at.
func (s *SQLite) NoteSender(ctx context.Context, topicID int64, template, files string, at int64) error {
	_, err := s.writer.ExecContext(ctx, `INSERT INTO topic_senders (topic_id, template, files, first_at, last_at)
		SELECT $1, $2, $3, $4, $4 WHERE EXISTS (SELECT 1 FROM topics WHERE id = $1)
		ON CONFLICT (topic_id, template) DO UPDATE SET last_at = max(last_at, excluded.last_at),
			files = CASE WHEN excluded.files = '' THEN files ELSE excluded.files END`, topicID, template, files, at)
	return err
}

// TopicSenders lists the senders of the given topics, the most recent first.
func (s *SQLite) TopicSenders(ctx context.Context, topicIDs []int64) (map[int64][]TopicSender, error) {
	out := map[int64][]TopicSender{}
	if len(topicIDs) == 0 {
		return out, nil
	}
	want := make(map[int64]bool, len(topicIDs))
	for _, id := range topicIDs {
		want[id] = true
	}
	// One small table, read whole: a topic has a few senders at most.
	rows, err := s.reader.QueryContext(ctx, `SELECT topic_id, template, files, first_at, last_at FROM topic_senders ORDER BY topic_id, last_at DESC, template`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t TopicSender
		if err := rows.Scan(&t.TopicID, &t.Template, &t.Files, &t.FirstAt, &t.LastAt); err != nil {
			return nil, err
		}
		if want[t.TopicID] {
			out[t.TopicID] = append(out[t.TopicID], t)
		}
	}
	return out, rows.Err()
}
