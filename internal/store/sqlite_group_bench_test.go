// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"fmt"
	"testing"
)

// BenchmarkGroups times what repeat groups add (RC7): a list of 50 rows
// and the topic counts over the 200,000 messages of BenchmarkListInbox200k,
// first with no group, then with a group of 375 the newest in one of the
// listed topics; and one insert: in a topic that does not group, starting
// a group, and joining a group of 375.
//
//	go test -run '^$' -bench Groups -benchtime 2000x ./internal/store/
func BenchmarkGroups(b *testing.B) {
	s, u, inbox, _ := seedInbox(b, 200_000)
	ctx := context.Background()
	ids := make([]int64, len(inbox))
	for i, t := range inbox {
		ids[i] = t.ID
	}
	const now = 2_000_000
	list := func(name string, q InboxQuery) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if ms, err := s.ListInbox(ctx, q); err != nil || len(ms) != 51 {
					b.Fatal(len(ms), err)
				}
			}
		})
	}
	stats := func(name string) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := s.TopicStats(ctx, u.ID, ids, now); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	all := InboxQuery{UserID: u.ID, Topics: inbox, Limit: 51, Now: now}
	one := InboxQuery{UserID: u.ID, Topics: inbox[:1], Limit: 51, Now: now}
	list("list-50/none", all)
	list("list-50-one-topic/none", one)
	stats("topic-stats/none")

	add := func(topic int64, id, title, body string) *Message {
		m := &Message{ID: id, WorkspaceID: 1, TopicID: topic, Time: now, Expires: 1 << 40, Title: title, Body: body, Priority: 3, GroupSender: "t1"}
		if err := s.InsertMessage(ctx, m); err != nil {
			b.Fatal(err)
		}
		return m
	}
	for i := range 375 {
		add(inbox[0].ID, fmt.Sprintf("g%011d", i), "Integrity checksum changed.", fmt.Sprintf("File /etc/f%d", i))
	}
	list("list-50/group-375", all)
	list("list-50-one-topic/group-375", one)
	stats("topic-stats/group-375")

	insert := func(name string, topic int64, title func(int) string) {
		b.Run(name, func(b *testing.B) {
			i := 0
			for b.Loop() {
				i++
				m := add(topic, fmt.Sprintf("%s%07d", name[7:9], i), title(i), "File /etc/x")
				b.StopTimer()
				// Taken away again, so a joined group stays at 375.
				if _, err := s.DeleteSequence(ctx, topic, m.ID, now); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
	off := inbox[1].ID
	if _, err := s.writer.Exec(`INSERT INTO topic_grouping (topic_id, repeats, quiet_minutes) VALUES ($1, 0, 15)
		ON CONFLICT (topic_id) DO UPDATE SET repeats = 0`, off); err != nil {
		b.Fatal(err)
	}
	insert("insert-off", off, func(i int) string { return "Integrity checksum changed." })
	insert("insert-new", inbox[2].ID, func(i int) string { return fmt.Sprintf("Subject %d", i) })
	insert("insert-join-375", inbox[0].ID, func(int) string { return "Integrity checksum changed." })
}
