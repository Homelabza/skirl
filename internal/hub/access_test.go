// SPDX-License-Identifier: AGPL-3.0-only

package hub

import (
	"sync"
	"testing"
)

// SEC3, AUTHZ4: access changed. Every open subscriber is told, whatever it
// subscribed to (a user's event stream with no topic, an anonymous one, a
// token's), and is Stale until it was Checked at the new generation or
// later.
func TestAccessChangedTellsEverySubscriber(t *testing.T) {
	h := New(4)
	ann := User{1, 10}
	subs := []*Subscriber{
		h.Subscribe(alerts),        // anonymous, a public topic
		h.SubscribeAs(ann, alerts), // a token's ntfy stream
		h.SubscribeUser(ann),       // an event stream with no topic
		h.SubscribeSession(ann, "s", backup),
	}
	g := h.Generation()
	for _, s := range subs {
		s.Checked(g)
		if s.Stale() {
			t.Fatal("stale before any change")
		}
	}
	h.AccessChanged()
	h.AccessChanged() // twice before anyone looked: one signal is enough
	if h.Generation() != g+2 {
		t.Fatalf("generation %d, want %d", h.Generation(), g+2)
	}
	for i, s := range subs {
		select {
		case <-s.Recheck():
		default:
			t.Errorf("subscriber %d was not told", i)
		}
		select {
		case <-s.Recheck():
			t.Errorf("subscriber %d was told twice", i)
		default:
		}
		if !s.Stale() {
			t.Errorf("subscriber %d is not stale", i)
		}
		s.Checked(g + 1) // checked during the second change
		if !s.Stale() {
			t.Errorf("subscriber %d checked before the last change is not stale", i)
		}
		s.Checked(h.Generation())
		s.Checked(g) // an older check never undoes a newer one
		if s.Stale() {
			t.Errorf("subscriber %d is stale after its check", i)
		}
		s.Close()
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(h.all) != 0 {
		t.Fatalf("%d subscribers left in all", len(h.all))
	}
}

// A subscriber never Checked is stale as soon as anything changed: one that
// forgets to record its check checks again rather than never.
func TestUncheckedSubscriberIsStaleAfterAChange(t *testing.T) {
	h := New(4)
	s := h.Subscribe(alerts)
	defer s.Close()
	if s.Stale() {
		t.Fatal("stale with nothing changed")
	}
	h.AccessChanged()
	if !s.Stale() {
		t.Fatal("not stale after a change")
	}
}

// BeforePublish runs before the message is handed to anyone, so a
// subscriber that receives it sees the generation it moved to: what makes
// "nothing is delivered after the change" hold for a change the API did
// not see happen (another process).
func TestBeforePublishRunsFirst(t *testing.T) {
	h := New(4)
	s := h.Subscribe(alerts)
	defer s.Close()
	s.Checked(h.Generation())
	h.BeforePublish(h.AccessChanged) // as if the epoch had moved
	h.Publish(alerts, msg("m1"))
	recv(t, s)
	if !s.Stale() {
		t.Fatal("the subscriber got the message before the generation moved")
	}
}

// AccessChanged is safe beside subscribing, publishing and closing.
func TestAccessChangedConcurrently(t *testing.T) {
	h := New(64)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				h.AccessChanged()
			}
		}
	})
	for range 4 {
		wg.Go(func() {
			for range 200 {
				s := h.SubscribeAs(User{1, 10}, alerts)
				h.Publish(alerts, msg("m"))
				s.Checked(h.Generation())
				_ = s.Stale()
				s.Close()
			}
		})
	}
	for range 200 {
		h.Publish(backup, msg("b"))
	}
	close(stop)
	wg.Wait()
}
