// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// What the repeats tests (groups_test.go) stand on: a clock whose timers
// fire as the test moves it, the pushes the fake push service took, and
// messages grouped as the store groups them.

// stepClock is a clock the test moves; a wait fires once the clock has
// moved past it, whenever it was asked for.
type stepClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []stepTimer
}

type stepTimer struct {
	at time.Time
	c  chan time.Time
}

func newStepClock() *stepClock { return &stepClock{now: time.Unix(1_800_000_000, 0)} }

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *stepClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.timers = append(c.timers, stepTimer{at: c.now.Add(d), c: ch})
	return ch
}

func (c *stepClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	kept := c.timers[:0]
	for _, t := range c.timers {
		if t.at.After(c.now) {
			kept = append(kept, t)
		} else {
			t.c <- c.now
		}
	}
	c.timers = kept
}

// raw is the env's database, for what no store method writes.
func (e *env) raw() *sql.DB {
	e.t.Helper()
	if e.db == nil {
		db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: e.path}).EscapedPath()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
		if err != nil {
			e.t.Fatal(err)
		}
		e.t.Cleanup(func() { _ = db.Close() })
		e.db = db
	}
	return e.db
}

// setGrouping sets the env topic's grouping (topic_grouping).
func (e *env) setGrouping(on bool, quietMinutes int) {
	e.t.Helper()
	if _, err := e.raw().Exec(`INSERT INTO topic_grouping (topic_id, repeats, quiet_minutes) VALUES ($1, $2, $3)
		ON CONFLICT (topic_id) DO UPDATE SET repeats = excluded.repeats, quiet_minutes = excluded.quiet_minutes`,
		e.topic.ID, on, quietMinutes); err != nil {
		e.t.Fatal(err)
	}
	e.topic.Grouping = store.Grouping{Repeats: on, QuietMinutes: quietMinutes}
}

// groupAsStored puts a message just stored into its repeats group as the
// store does from 1.0.0-rc.7 on (docs/specs/RC7.md, section 1), when the
// store has not: the same topic, priority as it counts and subject, the
// newest of them still stored younger than the quiet time and the group
// younger than its longest life. Once InsertMessage groups (it sets
// m.Group), this does nothing.
func (e *env) groupAsStored(m *store.Message) {
	e.t.Helper()
	if m.Group != nil || !e.topic.Grouping.Repeats || m.SequenceID != "" {
		return
	}
	subject := strings.TrimSpace(m.Title)
	if subject == "" {
		subject = strings.TrimSpace(m.Body)
	}
	key := fmt.Sprintf("test:%d:%d:%s", m.TopicID, effectivePriority(m.Priority), subject)
	db := e.raw()
	var groupSeq, began, newest int64
	err := db.QueryRow(`SELECT g.group_seq, g.began, m.time FROM message_groups g JOIN messages m ON m.seq = g.seq
		WHERE g.key = $1 AND m.deleted_at IS NULL AND m.expires > $2 ORDER BY g.seq DESC LIMIT 1`, key, m.Time).Scan(&groupSeq, &began, &newest)
	open := err == nil && m.Time-newest < int64(e.topic.Grouping.QuietMinutes)*60 && m.Time-began < int64(store.GroupLongestLife/time.Second)
	if !open {
		groupSeq, began = m.Seq, m.Time
	}
	if _, err := db.Exec(`INSERT INTO message_groups (seq, key, group_seq, began) VALUES ($1, $2, $3, $4)`, m.Seq, key, groupSeq, began); err != nil {
		e.t.Fatal(err)
	}
	g := store.Group{Seq: groupSeq, Last: m.Time}
	if err := db.QueryRow(`SELECT count(*), min(m.time) FROM message_groups g JOIN messages m ON m.seq = g.seq
		WHERE g.group_seq = $1 AND m.deleted_at IS NULL AND m.expires > $2`, groupSeq, m.Time).Scan(&g.Count, &g.First); err != nil {
		e.t.Fatal(err)
	}
	m.Group = &g
}

// groupEnv is an env with a step clock, its topic grouping repeats, and
// every push the fake push service takes kept, by device.
type groupEnv struct {
	*env
	step   *stepClock
	mu     sync.Mutex
	pushes []received
	byPath map[string]int64
}

func newGroupEnv(t *testing.T) *groupEnv {
	t.Helper()
	step := newStepClock()
	e := newEnv(t, func(c *Config) { c.Clock = step })
	g := &groupEnv{env: e, step: step, byPath: map[string]int64{}}
	e.fake.mu.Lock()
	e.fake.now = step.Now
	e.fake.answerWith = func(r received) (int, string) {
		g.mu.Lock()
		g.pushes = append(g.pushes, r)
		g.mu.Unlock()
		return 201, ""
	}
	e.fake.mu.Unlock()
	e.setGrouping(true, store.DefaultGroupQuiet)
	return g
}

// deviceAs registers a device of u whose browser says ua.
func (g *groupEnv) deviceAs(u store.User, ua, platform string) store.Device {
	g.t.Helper()
	d, sub := g.device(u)
	if _, err := g.raw().Exec(`UPDATE devices SET user_agent = $1, platform = $2 WHERE id = $3`, ua, platform, d.ID); err != nil {
		g.t.Fatal(err)
	}
	d.UserAgent, d.Platform = ua, platform
	g.mu.Lock()
	g.byPath[strings.TrimPrefix(sub.endpoint, g.fake.URL)] = d.ID
	g.mu.Unlock()
	return d
}

// member is another person with read access to the topic, subscribed.
func (g *groupEnv) member(name string, read bool) store.User {
	g.t.Helper()
	ctx := context.Background()
	u := store.User{WorkspaceID: g.ws, Username: name, PasswordHash: "h", Role: store.RoleMember, CreatedAt: 1}
	if err := g.st.CreateUser(ctx, &u); err != nil {
		g.t.Fatal(err)
	}
	if read {
		if err := g.st.SetGrant(ctx, g.topic.ID, u.ID, store.Grant{CanRead: true}); err != nil {
			g.t.Fatal(err)
		}
	}
	if _, err := g.st.Subscribe(ctx, u.ID, g.topic.ID, false, 1); err != nil {
		g.t.Fatal(err)
	}
	return u
}

// send stores a message at the clock's time, groups it, notifies the
// service and waits until what it set off is over.
func (g *groupEnv) send(title, body string, priority int) *store.Message {
	g.t.Helper()
	g.n++
	now := g.step.Now().Unix()
	m := &store.Message{ID: fmt.Sprintf("msg%09d", g.n), WorkspaceID: g.ws, TopicID: g.topic.ID, Topic: g.topic.Name,
		Time: now, Expires: now + 30*86400, Title: title, Body: body, Priority: priority}
	if err := g.st.InsertMessage(context.Background(), m); err != nil {
		g.t.Fatal(err)
	}
	g.groupAsStored(m)
	g.svc.Notify(m, g.topic)
	g.settle()
	return m
}

// wait moves the clock and waits until what that set off is over.
func (g *groupEnv) wait(d time.Duration) {
	g.t.Helper()
	g.step.advance(d)
	g.settle()
}

// settle waits until every message is planned, every push has had its
// first attempt and no trailing update that is due is still to run.
func (g *groupEnv) settle() {
	g.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		now := g.step.Now()
		g.svc.book.mu.Lock()
		due := false
		for _, lg := range g.svc.book.groups {
			if !lg.due.IsZero() && !lg.due.After(now) {
				due = true
			}
		}
		g.svc.book.mu.Unlock()
		if !due && g.svc.idle() {
			return
		}
		if time.Now().After(deadline) {
			g.t.Fatal("pushes did not settle")
		}
		time.Sleep(time.Millisecond)
	}
}

// taken is what each device was pushed, in order.
func (g *groupEnv) taken() map[int64][]Payload {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[int64][]Payload{}
	for _, r := range g.pushes {
		out[g.byPath[r.path]] = append(out[g.byPath[r.path]], r.payload)
	}
	return out
}

// headersTo is the headers of the pushes to a device, in order.
func (g *groupEnv) headersTo(id int64) []map[string]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []map[string]string
	for _, r := range g.pushes {
		if g.byPath[r.path] == id {
			out = append(out, map[string]string{"Urgency": r.header.Get("Urgency"), "TTL": r.header.Get("TTL"), "Topic": r.header.Get("Topic")})
		}
	}
	return out
}

// alertsAndUpdates counts a device's pushes of a group by kind.
func alertsAndUpdates(ps []Payload, groupSeq int64) (alerts, updates int) {
	for _, p := range ps {
		gd := p.Notification.Data.Skirl.Group
		switch {
		case gd == nil || gd.Seq != groupSeq:
		case gd.Update:
			updates++
		default:
			alerts++
		}
	}
	return alerts, updates
}

// groupRows counts a device's delivery_groups rows of a group, by status,
// "/grouped" after it for a repeat on a device already alerted: "sent"
// (its alert), "skipped" (for a reason of its own), "skipped/grouped",
// "sent/grouped" (an update).
func (g *groupEnv) groupRows(groupSeq, deviceID int64) map[string]int {
	g.t.Helper()
	rows, err := g.raw().Query(`SELECT l.status, dg.grouped, count(*) FROM deliveries l
		JOIN delivery_groups dg ON dg.delivery_id = l.id JOIN message_groups mg ON mg.seq = l.message_seq
		WHERE mg.group_seq = $1 AND l.device_id = $2 GROUP BY 1, 2`, groupSeq, deviceID)
	if err != nil {
		g.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var grouped bool
		var n int
		if err := rows.Scan(&st, &grouped, &n); err != nil {
			g.t.Fatal(err)
		}
		k := st
		if grouped {
			k += "/grouped"
		}
		out[k] += n
	}
	return out
}
