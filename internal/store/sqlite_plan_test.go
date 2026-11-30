// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"strings"
	"testing"
)

// plan is SQLite's query plan for query, one detail per line.
func plan(t *testing.T, s *SQLite, query string, args ...any) []string {
	t.Helper()
	rows, err := s.reader.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, detail)
	}
	return out
}

// The per-row subqueries of the inbox look messages up by index, never by
// reading the table: otherwise each row of a page costs as much as the
// topic is long (test/load found the updates count doing that: a page took
// 50 ms at 5,000 messages, seconds at 200,000).
func TestInboxQueriesUseIndexes(t *testing.T) {
	s, _ := openTest(t)
	_, _ = s.writer.Exec(`ANALYZE`)
	for name, q := range map[string]string{
		"updates": `SELECT ` + updates + ` FROM messages m WHERE m.seq = $1`,
		"newest":  `SELECT 1 FROM messages m WHERE m.seq = $1 AND ` + newest,
	} {
		// Each lookup must pin the sequence (or the message id), not range
		// over the topic's older messages ("topic_id=? AND seq<?" is such a
		// range: it is what the old updates count did).
		for _, line := range plan(t, s, q, 1) {
			if !strings.HasPrefix(line, "SEARCH o") && !strings.HasPrefix(line, "SEARCH n") && !strings.HasPrefix(line, "SCAN o") && !strings.HasPrefix(line, "SCAN n") {
				continue
			}
			if !strings.Contains(line, "sequence_id=?") && !strings.Contains(line, "(id=?)") {
				t.Errorf("%s does not use the sequence or the id: %q", name, line)
			}
		}
	}
	for _, line := range plan(t, s, `SELECT m.seq FROM messages m WHERE `+inSequence, 1, "deploy-1") {
		if strings.HasPrefix(line, "SCAN m") && !strings.Contains(line, "INDEX") {
			t.Errorf("a sequence's messages are found by reading the table: %q", line)
		}
	}
}
