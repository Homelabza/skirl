// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
)

// Migration 0031 (SEC3, A3): the senders of each topic.

func fillTopicSenders(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db, fmt.Sprintf(`INSERT INTO topic_senders (topic_id, template, files, first_at, last_at) VALUES (%d, 'wazuh', '1.0.0-test.13', %d, %d)`, d.alerts, d.now-60, d.now))
}

func checkTopicSenders(t *testing.T, s *SQLite, d *upgradeData) {
	t.Helper()
	got, err := s.TopicSenders(context.Background(), []int64{d.alerts})
	if err != nil {
		t.Fatal(err)
	}
	want := []TopicSender{{TopicID: d.alerts, Template: "wazuh", Files: "1.0.0-test.13", FirstAt: d.now - 60, LastAt: d.now}}
	if fmt.Sprint(got[d.alerts]) != fmt.Sprint(want) {
		t.Errorf("topic senders: %+v, want %+v", got[d.alerts], want)
	}
}

func TestNoteSender(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	a, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "a"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, _, _ := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "b"}, 0)
	for _, n := range []struct {
		topic          int64
		template, file string
		at             int64
	}{
		{a.ID, "wazuh", "", 100},
		{a.ID, "wazuh", "1.0.0-test.13", 200},
		{a.ID, "wazuh", "", 150}, // late, saying nothing: neither goes back nor forgets the files
		{a.ID, "grafana", "", 300},
		{b.ID, "generic", "", 50},
		{999, "wazuh", "", 50}, // no such topic: nothing
	} {
		if err := s.NoteSender(ctx, n.topic, n.template, n.file, n.at); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.TopicSenders(ctx, []int64{a.ID, 999})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprint([]TopicSender{{a.ID, "grafana", "", 300, 300}, {a.ID, "wazuh", "1.0.0-test.13", 100, 200}})
	if fmt.Sprint(got[a.ID]) != want || len(got) != 1 {
		t.Fatalf("got %+v, want %s and nothing else", got, want)
	}
	if none, err := s.TopicSenders(ctx, nil); err != nil || len(none) != 0 {
		t.Fatalf("no topics: %v %v", none, err)
	}
}
