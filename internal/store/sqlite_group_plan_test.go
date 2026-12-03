// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"strings"
	"testing"
)

// The queries of repeat groups (RC7) find rows by index, never by reading
// a table: a list shows a group of 375 for the cost of 375 index lookups,
// and a message in no group costs one; an insert reads the newest of its
// kind, not every one.
func TestGroupQueriesUseIndexes(t *testing.T) {
	s, _ := openTest(t)
	_, _ = s.writer.Exec(`ANALYZE`)
	queries := map[string]struct {
		query string
		args  []any
		want  []string // a line of the plan must contain each
	}{
		"head": {`SELECT 1 FROM messages m` + headJoin + ` WHERE m.seq = $1 AND ` + joinedHead("$2"), []any{1, 2},
			[]string{"SEARCH gh USING INTEGER PRIMARY KEY", "SEARCH gl USING INDEX message_groups_group (group_seq=? AND seq>?)",
				"SEARCH gn USING INTEGER PRIMARY KEY", "SEARCH rv USING INDEX messages_sequence (topic_id=? AND sequence_id=? AND seq>?)"}},
		"newest of its kind": {newestOfKind, []any{"k", 1, 2},
			[]string{"SEARCH l USING INDEX message_groups_key (key=? AND seq<?)", "SEARCH n USING INTEGER PRIMARY KEY"}},
		"counts": {groupStatsQuery("$1, $2", "$3"), []any{1, 2, 3},
			[]string{"SEARCH l USING INDEX message_groups_group (group_seq=?)", "SEARCH n USING INTEGER PRIMARY KEY"}},
		"of a page": {groupsOfQuery("$1, $2", "$3"), []any{1, 2, 3},
			[]string{"SEARCH l USING INTEGER PRIMARY KEY (rowid=?)", "SEARCH n USING INTEGER PRIMARY KEY"}},
		"the group's page": {groupPageQuery(`l.group_seq = $1 AND m.topic_id IN ($2) AND `+member("m", "$3")+` AND l.seq < $4`, "$5"),
			[]any{1, 2, 3, 4, 5}, []string{"SEARCH l USING INDEX message_groups_group (group_seq=? AND seq<?)"}},
	}
	// A topic's arm of the list (listSeqs) still walks the topic's index
	// newest first, and stops at its limit.
	var a args
	arm := `SELECT m.seq FROM messages m` + headJoin + ` WHERE m.topic_id = ` + a.add(1) + ` AND ` + live(&a, 2) + ` AND ` +
		joinedHead(a.add(2)) + ` ORDER BY m.seq DESC LIMIT ` + a.add(51)
	queries["a topic's list"] = struct {
		query string
		args  []any
		want  []string
	}{arm, a, []string{"SEARCH m USING INDEX messages_topic_seq (topic_id=?)", "SEARCH gh USING INTEGER PRIMARY KEY"}}
	// What grouping saved: a day of the workspace's or the topic's
	// messages, then their group rows and deliveries by key.
	for name, w := range map[string]string{
		"saved, workspace": `m.workspace_id = $1 AND m.time >= $2`,
		"saved, topic":     `m.topic_id = $3 AND m.time >= $2 AND m.workspace_id = $1`,
	} {
		queries[name] = struct {
			query string
			args  []any
			want  []string
		}{groupingSavedQuery(w, "$2", ` AND x.device_id IN (SELECT id FROM devices WHERE user_id = $4)`), []any{1, 2, 3, 4},
			[]string{"SEARCH g USING INTEGER PRIMARY KEY", "SEARCH x USING INDEX deliveries_message (message_seq=?)",
				"SEARCH dg USING INTEGER PRIMARY KEY", "AND time>?)"}}
	}
	for name, q := range queries {
		lines := plan(t, s, q.query, q.args...)
		got := strings.ReplaceAll(strings.Join(lines, "\n"), "COVERING ", "")
		for _, want := range q.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q in the plan:\n%s", name, want, got)
			}
		}
		for _, line := range lines {
			if strings.HasPrefix(line, "SCAN") && line != "SCAN CONSTANT ROW" || strings.Contains(line, "TEMP B-TREE") {
				t.Errorf("%s reads a table or sorts: %q\n%s", name, line, got)
			}
		}
	}
}
