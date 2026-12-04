// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
	"testing"
)

// A topic's grouping (topic_grouping, RC7) comes with every read of the
// topic; a topic without a row (every topic from before 1.0.0-rc.7) groups
// as DefaultGrouping says; a new topic gets a row of its own.
func TestTopicGroupingComesWithEveryTopicRead(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	off := Grouping{Repeats: false, QuietMinutes: 30}
	made, _, err := f.s.CreateTopic(ctx, Topic{WorkspaceID: f.ws, Name: "quiet", CreatedAt: 1, Grouping: off}, f.u.ID)
	if err != nil || made.Grouping != off {
		t.Fatalf("created: %+v %v", made.Grouping, err)
	}
	if f.t1.Grouping != DefaultGrouping {
		t.Fatalf("a topic made without a grouping: %+v", f.t1.Grouping)
	}
	var rows int
	_ = f.s.reader.QueryRow(`SELECT count(*) FROM topic_grouping`).Scan(&rows)
	if rows != 3 {
		t.Fatalf("%d grouping rows for 3 new topics", rows)
	}
	// From before the upgrade: no row, the built-in default (the SQL's
	// literal 15 is DefaultGroupQuiet).
	if _, err := f.s.writer.Exec(`DELETE FROM topic_grouping WHERE topic_id = $1`, f.t2.ID); err != nil {
		t.Fatal(err)
	}
	if tp, err := f.s.TopicByName(ctx, f.ws, "two"); err != nil || tp.Grouping != DefaultGrouping {
		t.Fatalf("no row: %+v %v", tp.Grouping, err)
	}
	five := Grouping{Repeats: true, QuietMinutes: 5}
	if tp, err := f.s.UpdateTopic(ctx, f.ws, f.t2.ID, TopicChange{Grouping: &five}); err != nil || tp.Grouping != five {
		t.Fatalf("updated: %+v %v", tp.Grouping, err)
	}
	if _, err := f.s.UpdateTopic(ctx, f.ws+1, f.t2.ID, TopicChange{Grouping: &off}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another workspace's topic: %v", err)
	}
	reads := map[string]func() Grouping{
		"TopicForUser": func() Grouping { tp, _, _ := f.s.TopicForUser(ctx, f.ws, "quiet", f.u.ID); return tp.Grouping },
		"ListTopics": func() Grouping {
			ts, _ := f.s.ListTopics(ctx, f.ws)
			return find(ts, "quiet")
		},
		"ListTopicsForUser": func() Grouping {
			ts, _, _ := f.s.ListTopicsForUser(ctx, f.ws, f.u.ID)
			return find(ts, "quiet")
		},
		"Subscriptions": func() Grouping {
			subs, _ := f.s.Subscriptions(ctx, f.ws, f.u.ID)
			var ts []Topic
			for _, s := range subs {
				ts = append(ts, s.Topic)
			}
			return find(ts, "quiet")
		},
		"AdminTopics": func() Grouping {
			sums, _ := f.s.AdminTopics(ctx, f.ws)
			var ts []Topic
			for _, s := range sums {
				ts = append(ts, s.Topic)
			}
			return find(ts, "quiet")
		},
	}
	for name, read := range reads {
		if g := read(); g != off {
			t.Errorf("%s: %+v", name, g)
		}
	}
}

func find(ts []Topic, name string) Grouping {
	for _, t := range ts {
		if t.Name == name {
			return t.Grouping
		}
	}
	return Grouping{}
}
