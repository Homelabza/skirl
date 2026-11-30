// SPDX-License-Identifier: AGPL-3.0-only

//go:build fuzz

package store

// SEC1 input fuzz target (docs/specs/SEC1.md, "Input handling"): the
// search box's words, as the API splits them (strings.Fields, at most 8
// words and 200 bytes: internal/api/native_inbox.go searchWords), through
// fts5Words into a real FTS5 MATCH. The store promises that "nothing a user
// types is ever read as that syntax": any SQL error is a failure, and so is
// a search slower than 2 s.
//
//	go test -tags fuzz -run '^$' -fuzz '^FuzzSearchMatch$' -fuzztime 5m -parallel 2 ./internal/store/

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func FuzzSearchMatch(f *testing.F) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, filepath.Join(f.TempDir(), "fts.db"))
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { _ = s.Close() })
	ws, err := s.DefaultWorkspace(ctx)
	if err != nil {
		f.Fatal(err)
	}
	topic, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "one", CreatedAt: 1}, 0)
	if err != nil {
		f.Fatal(err)
	}
	u := User{WorkspaceID: ws.ID, Username: "ann", PasswordHash: "h", Role: RoleMember, CreatedAt: 10}
	if err := s.CreateUser(ctx, &u); err != nil {
		f.Fatal(err)
	}
	for i, body := range []string{"disk full on nas", "backup finished", "the quick brown fox", "ünïcödé 日本語 text", "NEAR AND OR NOT"} {
		m := &Message{ID: "fuzzmessage" + string(rune('a'+i)), WorkspaceID: ws.ID, TopicID: topic.ID, Time: 100, Expires: 1 << 40,
			Title: body, Body: body, Tags: []string{"warning"}}
		if err := s.InsertMessage(ctx, m); err != nil {
			f.Fatal(err)
		}
	}
	for _, q := range []string{"disk", "disk full", `"disk"`, "dis*", "NEAR(disk full)", "title:disk", "-disk", "^disk", "{title}: disk",
		"disk OR backup", "a AND b NOT c", "日本", "ünï", `"`, `""`, "*", "(", ")", ":", `a"b`, "́", "x y z w v u t s",
		"\U0001E030", "a\x00b", "ǅ", "�"} {
		f.Add(q, false)
	}
	f.Fuzz(func(t *testing.T, q string, unread bool) {
		if len(q) > 200 {
			return
		}
		words := strings.Fields(q)
		if len(words) == 0 || len(words) > 8 {
			return
		}
		start := time.Now()
		_, err := s.ListInbox(ctx, InboxQuery{UserID: u.ID, Topics: []InboxTopic{{ID: topic.ID}}, Search: words, Unread: unread, Limit: 51, Now: 200})
		if err != nil {
			t.Fatalf("search %q (match %q): %v", q, fts5Words(words), err)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("search %q took %v", q, d)
		}
	})
}
