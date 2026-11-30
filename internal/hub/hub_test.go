// SPDX-License-Identifier: AGPL-3.0-only

package hub

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

var (
	alerts = KeyFor(1, "Alerts")
	backup = KeyFor(1, "backup")
	other  = KeyFor(2, "alerts") // same topic name, other workspace
)

func msg(id string) *store.Message { return &store.Message{ID: id} }

func recv(t *testing.T, s *Subscriber) *store.Message {
	t.Helper()
	select {
	case m, ok := <-s.C():
		if !ok {
			t.Fatal("channel closed")
		}
		return m
	case <-time.After(time.Second):
		t.Fatal("no message")
		return nil
	}
}

func assertEmpty(t *testing.T, s *Subscriber) {
	t.Helper()
	select {
	case m := <-s.C():
		t.Fatalf("unexpected message %v", m)
	default:
	}
}

func TestFanOut(t *testing.T) {
	h := New(0)
	a1, a2 := h.Subscribe(alerts), h.Subscribe(alerts)
	b := h.Subscribe(backup)
	o := h.Subscribe(other)
	defer func() { a1.Close(); a2.Close(); b.Close(); o.Close() }()

	h.Publish(alerts, msg("m1"))
	if recv(t, a1).ID != "m1" || recv(t, a2).ID != "m1" {
		t.Fatal("both alerts subscribers should get m1")
	}
	assertEmpty(t, b)
	assertEmpty(t, o) // keys include the workspace
}

func TestMultiTopicSubscriber(t *testing.T) {
	h := New(0)
	s := h.Subscribe(alerts, backup, alerts) // duplicate ignored
	defer s.Close()
	if h.Subscribers(alerts) != 1 {
		t.Fatalf("duplicate key registered twice")
	}
	h.Publish(alerts, msg("a"))
	h.Publish(backup, msg("b"))
	if recv(t, s).ID != "a" || recv(t, s).ID != "b" {
		t.Fatal("want a then b")
	}
	assertEmpty(t, s)
}

func TestSlowSubscriberIsDropped(t *testing.T) {
	h := New(2)
	slow, fast := h.Subscribe(alerts), h.Subscribe(alerts)
	defer fast.Close()

	start := time.Now()
	for i := 0; i < 10; i++ {
		h.Publish(alerts, msg(fmt.Sprint(i))) // must never block on slow
		if got := recv(t, fast); got.ID != fmt.Sprint(i) {
			t.Fatalf("fast subscriber got %s, want %d", got.ID, i)
		}
	}
	if time.Since(start) > time.Second {
		t.Fatal("Publish blocked on a slow subscriber")
	}

	n := 0
	for range slow.C() { // closed after the buffered messages
		n++
	}
	if n != 2 || !slow.Dropped() {
		t.Fatalf("slow subscriber got %d messages, dropped=%v; want 2 and true", n, slow.Dropped())
	}
	if n := h.Subscribers(alerts); n != 1 {
		t.Fatalf("%d subscribers registered; want only the fast one", n)
	}
	if fast.Dropped() {
		t.Fatal("fast subscriber was dropped")
	}
}

func TestCloseIsIdempotentAndUnregisters(t *testing.T) {
	h := New(0)
	s := h.Subscribe(alerts, backup)
	s.Close()
	s.Close()
	if _, ok := <-s.C(); ok {
		t.Fatal("channel not closed")
	}
	if s.Dropped() {
		t.Error("Close is not a drop")
	}
	if h.Subscribers(alerts) != 0 || h.Subscribers(backup) != 0 || len(h.subs) != 0 {
		t.Fatal("subscriber not removed from every key")
	}
	h.Publish(alerts, msg("after close")) // must not panic
}

// Run with -race: publishers, subscribers and closers all at once.
func TestConcurrentPublishSubscribeClose(t *testing.T) {
	h := New(4)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for p := 0; p < 4; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
					h.Publish(alerts, msg(fmt.Sprint(i)))
				}
			}
		}()
	}
	for i := 0; i < 200; i++ {
		s := h.Subscribe(alerts, backup)
		if i%2 == 0 {
			<-s.C()
		}
		s.Close()
	}
	close(stop)
	wg.Wait()
	if h.Subscribers(alerts) != 0 {
		t.Fatalf("%d subscribers leaked", h.Subscribers(alerts))
	}
}

func recvEvent(t *testing.T, s *Subscriber) Event {
	t.Helper()
	select {
	case e, ok := <-s.Events():
		if !ok {
			t.Fatal("events closed")
		}
		return e
	case <-time.After(time.Second):
		t.Fatal("no event")
		return Event{}
	}
}

func TestUserEvents(t *testing.T) {
	h := New(2)
	ann, bob, far := User{1, 10}, User{1, 11}, User{2, 10}
	a1 := h.SubscribeUser(ann, alerts)
	a2 := h.SubscribeUser(ann)
	b := h.SubscribeUser(bob, backup)
	f := h.SubscribeUser(far)
	plain := h.Subscribe(alerts)
	defer plain.Close()
	if plain.Events() != nil {
		t.Fatal("a topic subscriber has an events channel")
	}

	// Messages still go by topic.
	h.Publish(alerts, msg("m1"))
	if recv(t, a1).ID != "m1" || recv(t, plain).ID != "m1" {
		t.Fatal("topic fan-out")
	}
	assertEmpty(t, a2)

	// A user event reaches every stream of that user, and nobody else's.
	h.PublishUser(ann, Event{Name: "read", Data: 1})
	if recvEvent(t, a1).Name != "read" || recvEvent(t, a2).Name != "read" {
		t.Fatal("user event")
	}
	select {
	case e := <-b.Events():
		t.Fatalf("bob got %v", e)
	case e := <-f.Events():
		t.Fatalf("another workspace's ann got %v", e)
	default:
	}

	// A workspace event reaches every user stream of the workspace.
	h.PublishWorkspace(1, Event{Name: "topics"})
	for _, s := range []*Subscriber{a1, a2, b} {
		if recvEvent(t, s).Name != "topics" {
			t.Fatal("workspace event")
		}
	}
	select {
	case e := <-f.Events():
		t.Fatalf("other workspace got %v", e)
	default:
	}

	// A stream whose event buffer is full is dropped; closing removes it.
	for i := 0; i < 3; i++ {
		h.PublishUser(bob, Event{Name: "read"})
	}
	for range b.Events() {
	}
	if !b.Dropped() {
		t.Fatal("slow user stream not dropped")
	}
	a1.Close()
	a1.Close()
	h.PublishUser(ann, Event{Name: "read"})
	if recvEvent(t, a2).Name != "read" {
		t.Fatal("remaining stream")
	}
	a2.Close()
	f.Close()
	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(h.users) != 0 {
		t.Fatalf("users left: %v", h.users)
	}
}

// Deleting a person ends every stream they hold, ntfy-compatible ones and
// event streams alike, and any they open afterwards; nobody else's.
func TestEndUser(t *testing.T) {
	h := New(4)
	ann, bob := User{1, 10}, User{1, 11}
	ntfy := h.SubscribeAs(ann, alerts)
	events := h.SubscribeUser(ann, backup)
	anon := h.SubscribeAs(User{WorkspaceID: 1}, alerts) // no one: anonymous
	bobs := h.SubscribeAs(bob, alerts)
	defer anon.Close()
	defer bobs.Close()

	h.EndUser(ann)
	for name, s := range map[string]*Subscriber{"ntfy-compatible": ntfy, "event stream": events} {
		if _, ok := <-s.C(); ok || s.Dropped() {
			t.Errorf("ann's %s still open (or ended as dropped)", name)
		}
	}
	if _, ok := <-events.Events(); ok {
		t.Error("ann's events still open")
	}
	h.Publish(alerts, msg("after"))
	h.PublishUser(ann, Event{Name: "read"})
	if recv(t, anon).ID != "after" || recv(t, bobs).ID != "after" {
		t.Fatal("other streams")
	}
	// A request that passed its access check before the delete opens its
	// stream after it: ended at once.
	late := h.SubscribeAs(ann, alerts)
	if _, ok := <-late.C(); ok {
		t.Error("a stream opened for a deleted person stayed open")
	}
	late.Close()
	if lateEvents := h.SubscribeUser(ann); lateEvents.Events() == nil {
		t.Error("an ended event stream has no events channel")
	} else if _, ok := <-lateEvents.Events(); ok {
		t.Error("an event stream opened for a deleted person stayed open")
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(h.held[ann]) != 0 || len(h.users[ann]) != 0 || len(h.held[bob]) != 1 || len(h.subs[alerts]) != 2 {
		t.Fatalf("left: held %v, users %v", h.held, h.users)
	}
}

// SEC2: ending a browser session ends the streams it opened at once
// (DEV1's endings; AUTHZ4's session cases).
func TestEndSessions(t *testing.T) {
	h := New(4)
	ann, bob := User{1, 10}, User{1, 11}
	laptop := h.SubscribeSession(ann, "s-laptop", alerts)
	laptop2 := h.SubscribeSession(ann, "s-laptop", backup) // a second tab
	phone := h.SubscribeSession(ann, "s-phone", alerts)
	script := h.SubscribeAs(ann, alerts) // a token's ntfy stream
	bobs := h.SubscribeSession(bob, "s-bob", alerts)
	defer bobs.Close()
	closed := func(s *Subscriber) bool {
		select {
		case _, ok := <-s.C():
			return !ok
		default:
			return false
		}
	}

	h.EndSession("s-laptop")
	if !closed(laptop) || !closed(laptop2) || closed(phone) || closed(script) || closed(bobs) {
		t.Fatal("EndSession: wrong streams ended")
	}
	again := h.SubscribeSession(ann, "s-again", alerts)
	h.EndSessions(ann, "s-again") // a password change made in s-again
	if !closed(phone) || closed(again) || closed(script) || closed(bobs) {
		t.Fatal("EndSessions with keep: wrong streams ended")
	}
	h.EndSessions(ann, "")
	if !closed(again) || closed(script) {
		t.Fatal("EndSessions: wrong streams ended")
	}
	// Disabled: every stream of hers, the token's too; but not for good.
	h.EndStreams(ann)
	if !closed(script) || closed(bobs) {
		t.Fatal("EndStreams: wrong streams ended")
	}
	later := h.SubscribeSession(ann, "s-later", alerts)
	defer later.Close()
	if closed(later) {
		t.Fatal("a stream opened after EndStreams ended at once")
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(h.sessions) != 2 || len(h.sessions["s-bob"]) != 1 || len(h.sessions["s-later"]) != 1 {
		t.Fatalf("sessions left: %v", h.sessions)
	}
}
