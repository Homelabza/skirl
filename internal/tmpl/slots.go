// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"sync"
	"time"
)

// Render slots, shared fairly between senders. At most MaxRenders renders
// run at once. A publish that finds none free waits up to QueueWait, then
// is refused (429). A slot that comes free goes to the waiting publish whose
// sender holds the fewest slots, the first to come among equals: so one
// sender cannot keep a second slot while another sender waits, however many
// publishes it sends. (A slot is never taken from a render that holds it;
// every render ends by its deadline, Timeout, so the wait is short.)
//
// Senders come in groups, compared first: the person a token or a session
// is of, or everyone who sends without either. So a person's hundred tokens
// share one person's turn against others, and so do a thousand addresses
// sending to a topic that anyone may send to; within a group, each token,
// session or address is a sender of its own.

// Sender is who a publish is from, for sharing the slots (WithSender).
type Sender struct {
	Group string // the person ("user:3"), or "anonymous"
	Name  string // the token ("token:12"), the person, or the address
}

type senderKey struct{}

// WithSender is ctx for a publish from s. Publishes without one share the
// zero Sender.
func WithSender(ctx context.Context, s Sender) context.Context {
	return context.WithValue(ctx, senderKey{}, s)
}

func senderOf(ctx context.Context) Sender {
	s, _ := ctx.Value(senderKey{}).(Sender)
	return s
}

type slots struct {
	mu      sync.Mutex
	free    int
	groups  map[string]int // group → slots held
	held    map[Sender]int // sender → slots held
	waiting []*waiter      // in the order they came
}

type waiter struct {
	sender  Sender
	ready   chan struct{} // closed when the slot is handed over
	granted bool
}

func newSlots(n int) *slots {
	return &slots{free: n, groups: map[string]int{}, held: map[Sender]int{}}
}

func (s *slots) take(who Sender) {
	s.groups[who.Group]++
	s.held[who]++
}

// acquire takes a slot for who, waiting up to wait. It reports false when
// none came in time or ctx ended first.
func (s *slots) acquire(ctx context.Context, who Sender, wait time.Duration) bool {
	s.mu.Lock()
	if s.free > 0 { // then nobody waits: a freed slot goes to a waiter first
		s.free--
		s.take(who)
		s.mu.Unlock()
		return true
	}
	w := &waiter{sender: who, ready: make(chan struct{})}
	s.waiting = append(s.waiting, w)
	s.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-w.ready:
		return true
	case <-timer.C:
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if w.granted { // handed over just as the wait ended: keep it
		return true
	}
	for i, x := range s.waiting {
		if x == w {
			s.waiting = append(s.waiting[:i], s.waiting[i+1:]...)
			break
		}
	}
	return false
}

// release gives who's slot back: to the waiter whose group, then whose
// sender, holds the fewest, else to the free ones.
func (s *slots) release(who Sender) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.groups[who.Group]--; s.groups[who.Group] <= 0 {
		delete(s.groups, who.Group)
	}
	if s.held[who]--; s.held[who] <= 0 {
		delete(s.held, who)
	}
	if len(s.waiting) == 0 {
		s.free++
		return
	}
	best := 0
	for i, w := range s.waiting {
		b := s.waiting[best].sender
		if g, bg := s.groups[w.sender.Group], s.groups[b.Group]; g < bg || g == bg && s.held[w.sender] < s.held[b] {
			best = i
		}
	}
	w := s.waiting[best]
	s.waiting = append(s.waiting[:best], s.waiting[best+1:]...)
	s.take(w.sender)
	w.granted = true
	close(w.ready)
}
