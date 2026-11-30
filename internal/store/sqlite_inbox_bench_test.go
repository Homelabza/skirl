// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
)

// benchWords make up titles and bodies; "rare" appears in one message in
// a thousand.
var benchWords = []string{"backup", "disk", "nightly", "camera", "door", "smtp", "build", "passed", "failed",
	"update", "image", "storage", "report", "weekly", "sector", "probe", "offsite", "container"}

// seedInbox stores n messages over 20 topics in one transaction (the
// triggers keep the search index current, as for single inserts) and
// subscribes a user to 10 of them, half read, with a few hundred read
// marks. A tiny 21st topic, also subscribed, holds 20 messages.
func seedInbox(tb testing.TB, n int) (*SQLite, User, []InboxTopic, InboxTopic) {
	tb.Helper()
	s, _ := openTestTB(tb)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	u := User{WorkspaceID: ws.ID, Username: "bench", PasswordHash: "h", Role: RoleMember, CreatedAt: 1}
	if err := s.CreateUser(ctx, &u); err != nil {
		tb.Fatal(err)
	}
	var topics []Topic
	for i := 0; i < 21; i++ {
		t, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: fmt.Sprintf("topic-%02d", i), CreatedAt: 1}, 0)
		if err != nil {
			tb.Fatal(err)
		}
		topics = append(topics, t)
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		tb.Fatal(err)
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO messages (id, workspace_id, topic_id, time, expires, title, body, priority, tags)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`)
	if err != nil {
		tb.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	word := func() string { return benchWords[rng.IntN(len(benchWords))] }
	for i := 0; i < n+20; i++ {
		topic := topics[i%20]
		if i >= n {
			topic = topics[20]
		}
		body := word() + " " + word() + " " + word() + fmt.Sprintf(" item %d", i)
		if i%1000 == 7 {
			body += " rare"
		}
		var prio any
		if p := rng.IntN(6); p > 0 {
			prio = p
		}
		if _, err := stmt.ExecContext(ctx, fmt.Sprintf("m%011d", i), ws.ID, topic.ID, int64(1_000_000+i), int64(1)<<40,
			word()+" "+word(), body, prio, `["`+word()+`"]`); err != nil {
			tb.Fatal(err)
		}
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
	var inbox []InboxTopic
	for i, t := range topics {
		if i%2 == 1 && i != 20 {
			continue // subscribed to the even ones and the tiny one
		}
		if _, err := s.Subscribe(ctx, u.ID, t.ID, true, 1); err != nil {
			tb.Fatal(err)
		}
	}
	// Half read: the high-water mark in the middle, plus some marks both ways.
	var mid int64
	_ = s.reader.QueryRow(`SELECT seq FROM messages ORDER BY seq LIMIT 1 OFFSET $1`, n/2).Scan(&mid)
	subs, _ := s.Subscriptions(ctx, ws.ID, u.ID)
	ids := make([]int64, len(subs))
	for i, st := range subs {
		ids[i] = st.ID
	}
	if err := s.MarkAllRead(ctx, u.ID, ids, mid); err != nil {
		tb.Fatal(err)
	}
	for i := 0; i < 300; i++ {
		m, err := s.MessageByID(ctx, ws.ID, fmt.Sprintf("m%011d", rng.IntN(n)), 0)
		if err == nil {
			_ = s.SetRead(ctx, u.ID, m, i%2 == 0)
		}
	}
	subs, _ = s.Subscriptions(ctx, ws.ID, u.ID)
	var tiny InboxTopic
	for _, st := range subs {
		it := InboxTopic{ID: st.ID, ReadThrough: st.ReadThroughSeq}
		inbox = append(inbox, it)
		if st.ID == topics[20].ID {
			tiny = it
		}
	}
	return s, u, inbox, tiny
}

// BenchmarkListInbox200k times GET /messages' store call with 200,000
// stored messages: go test -run '^$' -bench ListInbox ./internal/store/
func BenchmarkListInbox200k(b *testing.B) {
	s, u, inbox, tiny := seedInbox(b, 200_000)
	ctx := context.Background()
	base := InboxQuery{UserID: u.ID, Topics: inbox, Limit: 51, Now: 2}
	var oldest int64
	_ = s.reader.QueryRow(`SELECT seq FROM messages ORDER BY seq LIMIT 1 OFFSET 200`).Scan(&oldest)
	cases := []struct {
		name string
		q    func(InboxQuery) InboxQuery
	}{
		{"all", func(q InboxQuery) InboxQuery { return q }},
		{"unread", func(q InboxQuery) InboxQuery { q.Unread = true; return q }},
		{"urgent", func(q InboxQuery) InboxQuery { q.MinPriority = 4; return q }},
		{"unread-urgent", func(q InboxQuery) InboxQuery { q.Unread, q.MinPriority = true, 4; return q }},
		{"one-topic", func(q InboxQuery) InboxQuery { q.Topics = q.Topics[:1]; return q }},
		{"tiny-topic", func(q InboxQuery) InboxQuery { q.Topics = []InboxTopic{tiny}; return q }},
		{"deep-page", func(q InboxQuery) InboxQuery { q.Before = oldest; return q }},
		{"search-common", func(q InboxQuery) InboxQuery { q.Search = []string{"backup"}; return q }},
		{"search-prefix", func(q InboxQuery) InboxQuery { q.Search = []string{"nightly", "sec"}; return q }},
		{"search-rare", func(q InboxQuery) InboxQuery { q.Search = []string{"rare"}; return q }},
		{"search-none", func(q InboxQuery) InboxQuery { q.Search = []string{"zzzz"}; return q }},
	}
	for _, c := range cases {
		q := c.q(base)
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := s.ListInbox(ctx, q); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	ids := make([]int64, len(inbox))
	for i, t := range inbox {
		ids[i] = t.ID
	}
	b.Run("topic-stats", func(b *testing.B) {
		for b.Loop() {
			if _, err := s.TopicStats(ctx, u.ID, ids, 2); err != nil {
				b.Fatal(err)
			}
		}
	})
}
