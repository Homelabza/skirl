// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type inboxFixture struct {
	fixture
	u User
}

func newInboxFixture(t *testing.T) inboxFixture {
	t.Helper()
	f := newFixture(t)
	return inboxFixture{fixture: f, u: newUser(t, f.s, f.ws, "ann", RoleMember)}
}

const later = 1 << 40 // an expiry far away

// add stores a message with title, body, tags and priority.
func (f inboxFixture) add(t *testing.T, topic Topic, id, title, body string, prio int, tags ...string) *Message {
	t.Helper()
	m := &Message{ID: id, WorkspaceID: f.ws, TopicID: topic.ID, Time: 100, Expires: later,
		Title: title, Body: body, Priority: prio, Tags: tags}
	if err := f.s.InsertMessage(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (f inboxFixture) list(t *testing.T, q InboxQuery) string {
	t.Helper()
	if q.UserID == 0 {
		q.UserID = f.u.ID
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Now == 0 {
		q.Now = 200
	}
	ms, err := f.s.ListInbox(context.Background(), q)
	if err != nil {
		t.Fatalf("ListInbox %+v: %v", q, err)
	}
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.ID
		if !m.Read {
			out[i] += "*"
		}
	}
	return strings.Join(out, ",")
}

// topics returns the user's subscriptions as list input.
func (f inboxFixture) topics(t *testing.T) []InboxTopic {
	t.Helper()
	subs, err := f.s.Subscriptions(context.Background(), f.ws, f.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]InboxTopic, len(subs))
	for i, s := range subs {
		out[i] = InboxTopic{ID: s.ID, ReadThrough: s.ReadThroughSeq}
	}
	return out
}

func (f inboxFixture) stats(t *testing.T, ids ...int64) map[int64]TopicStats {
	t.Helper()
	st, err := f.s.TopicStats(context.Background(), f.u.ID, ids, 200)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func (f inboxFixture) marks(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.s.reader.QueryRow(`SELECT count(*) FROM read_marks WHERE user_id = $1`, f.u.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Read state: a mark wins; without one, the high-water mark decides.
func TestReadStateTruthTable(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	var ms []*Message
	for i := 1; i <= 6; i++ {
		ms = append(ms, f.add(t, f.t1, fmt.Sprintf("m%d", i), "", fmt.Sprintf("text %d", i), 0)) // not repeats
	}
	if _, err := f.s.Subscribe(ctx, f.u.ID, f.t1.ID, true, 1); err != nil {
		t.Fatal(err)
	}
	if got := f.list(t, InboxQuery{Topics: f.topics(t)}); got != "m6*,m5*,m4*,m3*,m2*,m1*" {
		t.Fatalf("subscribed from the start: %s", got)
	}
	// High-water mark at m3; m2 marked unread below it, m5 read above it.
	if err := f.s.MarkAllRead(ctx, f.u.ID, []int64{f.t1.ID}, ms[2].Seq); err != nil {
		t.Fatal(err)
	}
	set := func(m *Message, read bool) {
		t.Helper()
		if err := f.s.SetRead(ctx, f.u.ID, m, read); err != nil {
			t.Fatal(err)
		}
	}
	set(ms[1], false)
	set(ms[4], true)
	want := map[string]bool{"m1": true, "m2": false, "m3": true, "m4": false, "m5": true, "m6": false}
	for _, m := range ms {
		if got, err := f.s.IsRead(ctx, f.u.ID, m); err != nil || got != want[m.ID] {
			t.Errorf("IsRead(%s) = %v, %v; want %v", m.ID, got, err, want[m.ID])
		}
	}
	if got := f.list(t, InboxQuery{Topics: f.topics(t)}); got != "m6*,m5,m4*,m3,m2*,m1" {
		t.Fatalf("list: %s", got)
	}
	if got := f.list(t, InboxQuery{Topics: f.topics(t), Unread: true}); got != "m6*,m4*,m2*" {
		t.Fatalf("unread: %s", got)
	}
	if st := f.stats(t, f.t1.ID)[f.t1.ID]; !st.Subscribed || st.Unread != 3 || st.LastMessageTime != 100 {
		t.Fatalf("stats %+v", st)
	}
	// Setting a message to what the mark already says stores nothing.
	if n := f.marks(t); n != 2 {
		t.Fatalf("%d marks, want 2", n)
	}
	set(ms[1], true)  // below the mark, read: no mark needed
	set(ms[3], false) // above the mark, unread: no mark needed
	if n := f.marks(t); n != 1 {
		t.Fatalf("%d marks after resetting, want 1 (m5)", n)
	}

	// Mark all read through m4, older than the newest message: m2's mark
	// is covered and goes, the marks above (m5, m6) stay.
	set(ms[5], true)
	set(ms[1], false)
	if err := f.s.MarkAllRead(ctx, f.u.ID, []int64{f.t1.ID}, ms[3].Seq); err != nil {
		t.Fatal(err)
	}
	if got := f.list(t, InboxQuery{Topics: f.topics(t)}); got != "m6,m5,m4,m3,m2,m1" {
		t.Fatalf("after mark-all through m4: %s", got)
	}
	if n := f.marks(t); n != 2 {
		t.Fatalf("%d marks, want 2 (m5 and m6, above the mark)", n)
	}
	set(ms[5], false)
	// A mark-all never lowers the mark.
	if err := f.s.MarkAllRead(ctx, f.u.ID, []int64{f.t1.ID}, ms[0].Seq); err != nil {
		t.Fatal(err)
	}
	if got := f.list(t, InboxQuery{Topics: f.topics(t), Unread: true}); got != "m6*" {
		t.Fatalf("after an older mark-all: %s", got)
	}

	// Outside the inbox everything counts as read unless marked unread.
	other := f.add(t, f.t2, "o1", "", "x", 0)
	if got, _ := f.s.IsRead(ctx, f.u.ID, other); !got {
		t.Fatal("unsubscribed message unread")
	}
	set(other, false)
	q := InboxQuery{Topics: []InboxTopic{{ID: f.t2.ID, ReadThrough: NotSubscribed}}}
	if got := f.list(t, q); got != "o1*" {
		t.Fatalf("unsubscribed topic: %s", got)
	}
	q.Unread = true
	if got := f.list(t, q); got != "o1*" {
		t.Fatalf("unsubscribed topic, unread: %s", got)
	}
	if st := f.stats(t, f.t2.ID)[f.t2.ID]; st.Subscribed || st.Unread != 0 {
		t.Fatalf("unsubscribed stats %+v", st)
	}
}

func TestReadMarksGoWithExpiredMessages(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	_, _ = f.s.Subscribe(ctx, f.u.ID, f.t1.ID, false, 1)
	m := &Message{ID: "short", WorkspaceID: f.ws, TopicID: f.t1.ID, Time: 100, Expires: 150, Body: "x"}
	if err := f.s.InsertMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetRead(ctx, f.u.ID, m, true); err != nil {
		t.Fatal(err)
	}
	if f.marks(t) != 1 {
		t.Fatal("no mark")
	}
	if got := f.list(t, InboxQuery{Topics: f.topics(t), Now: 160}); got != "" {
		t.Fatalf("expired message listed: %s", got)
	}
	if _, err := f.s.MessageByID(ctx, f.ws, "short", 160); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired message by id: %v", err)
	}
	if _, err := f.s.DeleteExpired(ctx, 160); err != nil {
		t.Fatal(err)
	}
	if n := f.marks(t); n != 0 {
		t.Fatalf("%d marks left after the message expired", n)
	}
	if got := f.search(t, "x"); got != "" {
		t.Fatalf("expired message still in the search index: %s", got)
	}
}

func TestUnreadCountsAndFilters(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	_, _ = f.s.Subscribe(ctx, f.u.ID, f.t1.ID, true, 1)
	f.add(t, f.t1, "p0", "", "no priority", 0)
	f.add(t, f.t1, "p2", "", "low", 2)
	f.add(t, f.t1, "p4", "", "high", 4)
	p5 := f.add(t, f.t1, "p5", "", "urgent", 5)
	f.add(t, f.t2, "x5", "", "elsewhere", 5)

	st := f.stats(t, f.t1.ID, f.t2.ID)
	if s := st[f.t1.ID]; s.Unread != 4 || s.UnreadUrgent != 2 || !s.Subscribed {
		t.Fatalf("t1 %+v", s)
	}
	if s := st[f.t2.ID]; s.Unread != 0 || s.Subscribed || s.LastMessageTime != 100 {
		t.Fatalf("t2 %+v", s)
	}
	if err := f.s.SetRead(ctx, f.u.ID, p5, true); err != nil {
		t.Fatal(err)
	}
	if s := f.stats(t, f.t1.ID)[f.t1.ID]; s.Unread != 3 || s.UnreadUrgent != 1 {
		t.Fatalf("after reading p5: %+v", s)
	}
	topics := f.topics(t)
	if got := f.list(t, InboxQuery{Topics: topics, MinPriority: 4}); got != "p5,p4*" {
		t.Fatalf("min priority 4: %s", got)
	}
	if got := f.list(t, InboxQuery{Topics: topics, MinPriority: 3}); got != "p5,p4*,p0*" {
		t.Fatalf("min priority 3 (none counts as 3): %s", got)
	}
	if got := f.list(t, InboxQuery{Topics: topics, MinPriority: 4, Unread: true}); got != "p4*" {
		t.Fatalf("unread urgent: %s", got)
	}
	// Only the given topics: x5 is in t2.
	if got := f.list(t, InboxQuery{Topics: topics, MinPriority: 5}); got != "p5" {
		t.Fatalf("topics not respected: %s", got)
	}
	if got := f.list(t, InboxQuery{Topics: nil}); got != "" {
		t.Fatalf("no topics: %s", got)
	}
}

func TestInboxPaging(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	// More topics than one query covers, messages spread over them.
	var topics []InboxTopic
	var want []string
	for i := 0; i < inboxChunk*2+5; i++ {
		tp, _, err := f.s.CreateTopic(ctx, Topic{WorkspaceID: f.ws, Name: fmt.Sprintf("p%03d", i), CreatedAt: 1}, 0)
		if err != nil {
			t.Fatal(err)
		}
		topics = append(topics, InboxTopic{ID: tp.ID, ReadThrough: NotSubscribed})
		m := f.add(t, tp, fmt.Sprintf("m%03d", i), "", "x", 0)
		want = append([]string{m.ID}, want...)
	}
	var got []string
	var before int64
	for page := 0; ; page++ {
		ms, err := f.s.ListInbox(ctx, InboxQuery{UserID: f.u.ID, Topics: topics, Limit: 50, Before: before, Now: 200})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			got = append(got, m.ID)
		}
		if len(ms) < 50 {
			break
		}
		before = ms[len(ms)-1].Seq
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("paged:\n%v\nwant\n%v", got, want)
	}
}

func (f inboxFixture) search(t *testing.T, words ...string) string {
	t.Helper()
	return f.list(t, InboxQuery{Topics: []InboxTopic{{ID: f.t1.ID, ReadThrough: NotSubscribed}}, Search: words})
}

func TestSearch(t *testing.T) {
	f := newInboxFixture(t)
	f.add(t, f.t1, "backup", "Nightly backup finished", "pve-01 → offsite. 14 VMs, no errors.", 3, "floppy_disk", "pve")
	f.add(t, f.t1, "cafe", "Café opened", "The espresso machine is warm", 0)
	f.add(t, f.t1, "quote", `He said "hello"`, "and OR NOT NEAR(x y) title:secret * ^start", 0)
	f.add(t, f.t1, "plain", "Disk 3: reallocated sectors rising", "SMART attribute 5", 4, "warning")
	f.add(t, f.t2, "hidden", "Nightly backup elsewhere", "not in the given topics", 0)

	for _, c := range []struct {
		words []string
		want  string
	}{
		{[]string{"backup"}, "backup"},
		{[]string{"NIGHTLY", "finished"}, "backup"},    // case-insensitive, all words required
		{[]string{"nightly", "missing"}, ""},           // AND, not OR
		{[]string{"back"}, "backup"},                   // the last word is a prefix
		{[]string{"back", "finished"}, ""},             // only the last one
		{[]string{"cafe"}, "cafe"},                     // diacritics removed
		{[]string{"café"}, "cafe"},                     // either way
		{[]string{"esp"}, "cafe"},                      // body
		{[]string{"floppy_disk"}, "backup"},            // tags
		{[]string{"warning"}, "plain"},                 // tags
		{[]string{"offsite"}, "backup"},                // punctuation around words
		{[]string{`"hello"`}, "quote"},                 // quotes inside a word
		{[]string{`he`, `said`, `"hello`}, "quote"},    // an unbalanced quote
		{[]string{"OR"}, "quote"},                      // operators are words
		{[]string{"NOT"}, "quote"},                     //
		{[]string{"NEAR(x"}, "quote"},                  //
		{[]string{"title:secret"}, "quote"},            // no column filters
		{[]string{"*"}, ""},                            // no letters: matches nothing, no error
		{[]string{"^", "-", `""`}, ""},                 //
		{[]string{"AND"}, "quote"},                     // just a word ("and" in the body)
		{[]string{"disk", "3"}, "plain"},               // numbers
		{[]string{"reallocated", "sectors:"}, "plain"}, // trailing punctuation
		{[]string{"→"}, ""},                            // a symbol only
		{[]string{"pve-01"}, "backup"},                 // a hyphenated word is a phrase
		{[]string{"01", "pve"}, "backup"},              //
		{[]string{"x", "y"}, "quote"},                  //
		{[]string{strings.Repeat("a", 190)}, ""},       // long, no match
		{[]string{"nightly", "elsewhere"}, ""},         // only the given topics
	} {
		got := f.search(t, c.words...)
		got = strings.ReplaceAll(got, "*", "")
		if got != c.want {
			t.Errorf("search %q = %q, want %q", c.words, got, c.want)
		}
	}
	// Combined with unread and priority.
	ctx := context.Background()
	_, _ = f.s.Subscribe(ctx, f.u.ID, f.t1.ID, true, 1)
	m, _ := f.s.MessageByID(ctx, f.ws, "plain", 200)
	_ = f.s.SetRead(ctx, f.u.ID, m, true)
	q := InboxQuery{Topics: f.topics(t), Search: []string{"s"}}
	if got := f.list(t, q); got != "plain,quote*" {
		t.Fatalf("search s: %s", got)
	}
	q.Unread = true
	if got := f.list(t, q); got != "quote*" {
		t.Fatalf("search s, unread: %s", got)
	}
	q.Unread, q.MinPriority = false, 4
	if got := f.list(t, q); got != "plain" {
		t.Fatalf("search s, priority 4: %s", got)
	}
}

// Grants decide inbox membership: gaining read access subscribes (what is
// stored counts as read), losing it unsubscribes unless the topic stays
// readable.
func TestGrantsAndSubscriptions(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	admin := newUser(t, f.s, f.ws, "boss", RoleAdmin)
	old := f.add(t, f.t1, "old", "", "before the grant", 0)
	sub := func(u User, topic Topic) (bool, int64) {
		t.Helper()
		var r int64
		err := f.s.reader.QueryRow(`SELECT read_through_seq FROM subscriptions WHERE user_id = $1 AND topic_id = $2`, u.ID, topic.ID).Scan(&r)
		if errors.Is(err, sql.ErrNoRows) {
			return false, 0
		}
		if err != nil {
			t.Fatal(err)
		}
		return true, r
	}
	if err := f.s.SetGrant(ctx, f.t1.ID, f.u.ID, Grant{CanPublish: true}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := sub(f.u, f.t1); ok {
		t.Fatal("publish-only grant subscribed")
	}
	if err := f.s.SetGrant(ctx, f.t1.ID, f.u.ID, Grant{CanRead: true, CanPublish: true}); err != nil {
		t.Fatal(err)
	}
	if ok, r := sub(f.u, f.t1); !ok || r != old.Seq {
		t.Fatalf("read grant: subscribed %v at %d, want %d", ok, r, old.Seq)
	}
	// The user leaves; changing only the publish right does not bring the
	// topic back.
	if _, err := f.s.Unsubscribe(ctx, f.u.ID, f.t1.ID); err != nil {
		t.Fatal(err)
	}
	_ = f.s.SetGrant(ctx, f.t1.ID, f.u.ID, Grant{CanRead: true})
	if ok, _ := sub(f.u, f.t1); ok {
		t.Fatal("re-subscribed by a publish-only change")
	}
	_, _ = f.s.Subscribe(ctx, f.u.ID, f.t1.ID, false, 1)
	// Losing read through SetGrant, then through DeleteGrant.
	_ = f.s.SetGrant(ctx, f.t1.ID, f.u.ID, Grant{CanPublish: true})
	if ok, _ := sub(f.u, f.t1); ok {
		t.Fatal("still subscribed after losing read")
	}
	_ = f.s.SetGrant(ctx, f.t1.ID, f.u.ID, Grant{CanRead: true})
	if err := f.s.DeleteGrant(ctx, f.t1.ID, f.u.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := sub(f.u, f.t1); ok {
		t.Fatal("still subscribed after the grant went")
	}
	// Still readable through visibility, or as an admin: kept.
	_, _ = f.s.UpdateTopic(ctx, f.ws, f.t1.ID, TopicChange{Visibility: ptr(VisibilityPublicRead)})
	_ = f.s.SetGrant(ctx, f.t1.ID, f.u.ID, Grant{CanRead: true})
	_ = f.s.DeleteGrant(ctx, f.t1.ID, f.u.ID)
	if ok, _ := sub(f.u, f.t1); !ok {
		t.Fatal("public_read topic left the inbox")
	}
	_ = f.s.SetGrant(ctx, f.t2.ID, admin.ID, Grant{CanRead: true})
	_ = f.s.DeleteGrant(ctx, f.t2.ID, admin.ID)
	if ok, _ := sub(admin, f.t2); !ok {
		t.Fatal("admin lost a topic they can read anyway")
	}
	// The creator of a topic starts with everything unread.
	created, _, _ := f.s.CreateTopic(ctx, Topic{WorkspaceID: f.ws, Name: "mine", CreatedAt: 5}, f.u.ID)
	if ok, r := sub(f.u, created); !ok || r != 0 {
		t.Fatalf("creator: subscribed %v at %d", ok, r)
	}
	if again, err := f.s.Subscribe(ctx, f.u.ID, created.ID, false, 6); again || err != nil {
		t.Fatalf("second Subscribe: created %v, %v", again, err)
	}
	subs, _ := f.s.Subscriptions(ctx, f.ws, f.u.ID)
	if len(subs) != 2 || subs[0].Name != "mine" || !subs[0].Grant.CanRead || subs[1].Name != "one" || subs[1].Grant.CanRead {
		t.Fatalf("subscriptions %+v", subs)
	}
}
