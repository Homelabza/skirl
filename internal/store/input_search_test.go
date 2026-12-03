// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// INPUT3 (attacker 3, a member): the search index was one index over every
// topic of the server, and a search walked every match newest first before
// it kept those in the caller's topics. A member who can read one small
// topic and searches a word common in topics they cannot read made the
// server walk every one of those matches, and held one of the four reader
// connections (readerPoolSize) for that long; four such searches at once
// stalled every read (subscribing, the inbox, sign-in, the health check).
// Passing means a search costs what the caller's own topics hold: under
// 50 ms here for a topic of 20 messages, whatever the rest of the server
// holds. (Searches at once are bounded in the API: internal/api's
// TestSearchesWaitTheirTurn.)
func TestSEC1_INPUT3_SearchCostsWhatOtherTopicsHold(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 200,000 messages")
	}
	if raceDetector {
		t.Skip("times queries: the race detector makes SQLite many times slower")
	}
	s, u, _, tiny := seedInbox(t, 200_000)
	ctx := context.Background()
	for _, words := range [][]string{{"backup"}, {"item"}, {"i"}, {"item", "item", "item", "item", "item", "item", "item", "i"}} {
		for _, unread := range []bool{false, true} {
			q := InboxQuery{UserID: u.ID, Topics: []InboxTopic{tiny}, Search: words, Unread: unread, Limit: 51, Now: 2}
			start := time.Now()
			if _, err := s.ListInbox(ctx, q); err != nil {
				t.Fatal(err)
			}
			d := time.Since(start)
			t.Logf("search %q (unread %v) in a topic of 20 messages, 200,000 elsewhere: %v", words, unread, d)
			if d > 50*time.Millisecond {
				t.Errorf("search %q (unread %v) took %v: it walked the matches in topics the caller cannot read", words, unread, d)
			}
		}
	}
}

// A search looks at no more than SearchRows matches and stops after
// SearchTime; then it says it was cut short, keeps what it found, and its
// Resume goes on where it stopped, so paging on finds every match exactly
// once. Here only the oldest message of a long topic is unread, so an
// unread search must look past every read match to find it.
func TestSearchCutShortAtItsBounds(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	var newest int64
	for i := range 250 {
		m := f.add(t, f.t1, fmt.Sprintf("cutmsg%05d", i), fmt.Sprintf("deploy %d", i), "deploy", 3) // each its own subject: no group
		newest = m.Seq
		if i == 0 {
			continue // the oldest stays unread
		}
	}
	if _, err := f.s.Subscribe(ctx, f.u.ID, f.t1.ID, true, 1); err != nil {
		t.Fatal(err)
	}
	oldest, err := f.s.ListInbox(ctx, InboxQuery{UserID: f.u.ID, Topics: []InboxTopic{{ID: f.t1.ID}}, Limit: 1, Before: newest - 248, Now: 200})
	if err != nil || len(oldest) != 1 {
		t.Fatalf("the oldest: %v %v", oldest, err)
	}
	// Everything above the oldest is read.
	if err := f.s.MarkAllRead(ctx, f.u.ID, []int64{f.t1.ID}, newest); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetRead(ctx, f.u.ID, oldest[0].Message, false); err != nil {
		t.Fatal(err)
	}
	topics := []InboxTopic{{ID: f.t1.ID, ReadThrough: newest}}
	q := InboxQuery{UserID: f.u.ID, Topics: topics, Search: []string{"deploy"}, Unread: true, Limit: 51, Now: 200, SearchRows: 100}
	pages := 0
	var found []string
	for {
		p, err := f.s.ListInboxPage(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, m := range p.Messages {
			found = append(found, m.ID)
		}
		if !p.CutShort {
			break
		}
		if p.Resume == 0 || (q.Before != 0 && p.Resume >= q.Before) || pages > 10 {
			t.Fatalf("page %d cut short without a way on: resume %d, before %d", pages, p.Resume, q.Before)
		}
		q.Before = p.Resume
	}
	if pages != 3 || len(found) != 1 || found[0] != "cutmsg00000" {
		t.Errorf("%d pages found %v; want 3 pages (100 matches each at most) finding cutmsg00000 once", pages, found)
	}

	// The time bound: a search out of time is cut short, not an error.
	q = InboxQuery{UserID: f.u.ID, Topics: topics, Search: []string{"deploy"}, Limit: 51, Now: 200, SearchTime: time.Nanosecond}
	p, err := f.s.ListInboxPage(ctx, q)
	if err != nil || !p.CutShort {
		t.Errorf("out of time: cut short %v, %d messages, %v", p.CutShort, len(p.Messages), err)
	}
	// The caller's own end is an error, as for every other query.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.s.ListInboxPage(cancelled, InboxQuery{UserID: f.u.ID, Topics: topics, Search: []string{"deploy"}, Limit: 51, Now: 200}); err == nil {
		t.Error("a search whose caller went away answered without an error")
	}
	// Without bounds reached: no cut, no resume.
	p, err = f.s.ListInboxPage(ctx, InboxQuery{UserID: f.u.ID, Topics: topics, Search: []string{"deploy"}, Limit: 300, Now: 200})
	if err != nil || p.CutShort || p.Resume != 0 || len(p.Messages) != 250 {
		t.Errorf("a whole search: cut %v resume %d, %d messages, %v", p.CutShort, p.Resume, len(p.Messages), err)
	}
}

// A search spread over more topics than one query names (searchChunk) keeps
// every topic's matches, and a word cannot match the topic column.
func TestSearchOverManyTopics(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	var topics []InboxTopic
	for i := range searchChunk*2 + 3 {
		tp, _, err := f.s.CreateTopic(ctx, Topic{WorkspaceID: f.ws, Name: fmt.Sprintf("many-%03d", i), CreatedAt: 1}, 0)
		if err != nil {
			t.Fatal(err)
		}
		topics = append(topics, InboxTopic{ID: tp.ID})
		f.add(t, tp, fmt.Sprintf("manymsg%05d", i), "", "spread", 3)
	}
	got, err := f.s.ListInbox(ctx, InboxQuery{UserID: f.u.ID, Topics: topics, Search: []string{"spread"}, Limit: 500, Now: 200})
	if err != nil || len(got) != len(topics) {
		t.Errorf("found %d of %d: %v", len(got), len(topics), err)
	}
	// The topic tokens are "t" and an id: a search for one finds nothing.
	got, err = f.s.ListInbox(ctx, InboxQuery{UserID: f.u.ID, Topics: topics, Search: []string{fmt.Sprintf("t%d", topics[0].ID)}, Limit: 500, Now: 200})
	if err != nil || len(got) != 0 {
		t.Errorf("a topic token matched: %d %v", len(got), err)
	}
}

// INPUT1 (low, fixed for free by the new search query): a NUL in a word
// ended the FTS5 expression where SQLite reads it, so the store failed
// with "unterminated string". Passing means a NUL separates words, as the
// tokenizer treats it, and the search answers.
func TestSearchWithNUL(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	f.add(t, f.t1, "nulmsg00001", "", "disk full", 3)
	for _, words := range [][]string{{"disk\x00full"}, {"disk\x00"}, {"\x00x"}, {"\x00"}} {
		if _, err := f.s.ListInbox(ctx, InboxQuery{UserID: f.u.ID, Topics: []InboxTopic{{ID: f.t1.ID}}, Search: words, Limit: 10, Now: 200}); err != nil {
			t.Errorf("search %q: %v", words, err)
		}
	}
	got, err := f.s.ListInbox(ctx, InboxQuery{UserID: f.u.ID, Topics: []InboxTopic{{ID: f.t1.ID}}, Search: []string{"disk\x00full"}, Limit: 10, Now: 200})
	if err != nil || len(got) != 1 {
		t.Errorf(`"disk\x00full" is the phrase "disk full": %v %v`, got, err)
	}
}
