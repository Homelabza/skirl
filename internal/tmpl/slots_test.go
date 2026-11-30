// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"sync"
	"testing"
	"time"
)

// A slot that comes free goes to the waiting sender that holds the fewest:
// one sender cannot keep a second slot while another waits, however many
// publishes it queues.
func TestSlotsGoToTheSenderHoldingFewest(t *testing.T) {
	e := New(testFuncs())
	a := WithSender(context.Background(), Sender{Group: "user:1", Name: "token:1"})
	b := WithSender(context.Background(), Sender{Group: "user:2", Name: "token:2"})
	var held []*Render
	for range MaxRenders { // nobody else waits: a takes them all
		r, err := e.Begin(a, []byte("{}"), nil)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, r)
	}
	got := make(chan string, 32)
	var wg sync.WaitGroup
	start := func(ctx context.Context, who string) {
		wg.Go(func() {
			r, err := e.Begin(ctx, []byte("{}"), nil)
			if err != nil {
				got <- who + " refused"
				return
			}
			got <- who
			time.Sleep(20 * time.Millisecond)
			r.Close()
		})
	}
	for range 10 { // a queues ten more first...
		start(a, "a")
	}
	time.Sleep(20 * time.Millisecond)
	start(b, "b") // ...then b comes
	time.Sleep(20 * time.Millisecond)
	held[0].Close() // the first slot to come free is b's
	if who := <-got; who != "b" {
		t.Fatalf("the freed slot went to %s, not to the sender holding none", who)
	}
	for _, r := range held[1:] {
		r.Close()
	}
	wg.Wait()
	close(got)
	for who := range got {
		if who != "a" {
			t.Errorf("then: %s", who)
		}
	}
}

// Senders are compared by their group first: one person's many tokens, or
// many addresses sending without a token, cannot keep another person
// waiting by being many senders.
func TestSlotsShareByGroupFirst(t *testing.T) {
	for _, flood := range []struct {
		name   string
		sender func(i int) Sender
	}{
		{"one person's tokens", func(i int) Sender { return Sender{Group: "user:1", Name: "token:" + string(rune('a'+i))} }},
		{"many addresses", func(i int) Sender { return Sender{Group: "anonymous", Name: "addr:" + string(rune('a'+i))} }},
	} {
		e := New(testFuncs())
		var held []*Render
		for i := range MaxRenders {
			r, err := e.Begin(WithSender(context.Background(), flood.sender(i)), []byte("{}"), nil)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, r)
		}
		got := make(chan string, 32)
		var wg sync.WaitGroup
		start := func(s Sender, who string) {
			wg.Go(func() {
				r, err := e.Begin(WithSender(context.Background(), s), []byte("{}"), nil)
				if err != nil {
					got <- who + " refused"
					return
				}
				got <- who
				r.Close()
			})
		}
		for i := range 10 { // ten more senders of the group, each holding none...
			start(flood.sender(MaxRenders+i), "flood")
		}
		time.Sleep(20 * time.Millisecond)
		start(Sender{Group: "user:2", Name: "user:2"}, "other") // ...then another person
		time.Sleep(20 * time.Millisecond)
		held[0].Close()
		if who := <-got; who != "other" {
			t.Errorf("%s: the freed slot went to %s, not to the other person", flood.name, who)
		}
		for _, r := range held[1:] {
			r.Close()
		}
		wg.Wait()
	}
}

// A sender's publishes all get a slot when nobody else waits, and one who
// waits too long is refused with 429 (CodeBusy), not queued for ever.
func TestSlotsWaitThenRefuse(t *testing.T) {
	e := New(testFuncs())
	ctx := WithSender(context.Background(), Sender{Group: "user:1", Name: "user:1"})
	var held []*Render
	for range MaxRenders {
		r, err := e.Begin(ctx, []byte("{}"), nil)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, r)
	}
	start := time.Now()
	if _, err := e.Begin(WithSender(context.Background(), Sender{Group: "user:2", Name: "user:2"}), []byte("{}"), nil); code(err) != CodeBusy || time.Since(start) < QueueWait-100*time.Millisecond {
		t.Fatalf("waited %v: %v", time.Since(start), err)
	}
	// A publish whose request ends stops waiting at once.
	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	start = time.Now()
	if _, err := e.Begin(cctx, []byte("{}"), nil); err == nil || time.Since(start) > time.Second {
		t.Fatalf("cancelled: %v after %v", err, time.Since(start))
	}
	for _, r := range held {
		r.Close()
	}
	// All free again.
	for range MaxRenders {
		r, err := e.Begin(ctx, []byte("{}"), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
	}
}
