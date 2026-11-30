// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Drain waits for a push still on its way, so a shutdown lets it go out
// (docs/specs/R1.md, section 3).
func TestDrainWaitsForQueuedPushes(t *testing.T) {
	e := newEnv(t)
	e.device(e.user)
	_ = e.st.SetSubscriptionPush(context.Background(), e.user.ID, e.topic.ID, 0, 1)
	_, _ = e.st.Subscribe(context.Background(), e.user.ID, e.topic.ID, false, 1)
	hold := make(chan struct{})
	e.fake.mu.Lock()
	e.fake.hold = hold
	e.fake.mu.Unlock()
	e.start()
	m := e.publish("Going out on shutdown", "x", 3)

	released := make(chan time.Time, 1)
	go func() {
		time.Sleep(300 * time.Millisecond)
		released <- time.Now()
		close(hold)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.svc.Drain(ctx); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if at := <-released; time.Now().Before(at) {
		t.Fatal("drain returned before the push service answered")
	}
	e.fake.next(t)
	if rows := e.rows(m, e.user); len(rows) != 1 || rows[0].Status != store.DeliverySent {
		t.Fatalf("rows after drain: %+v", rows)
	}
}

// Drain gives up when its time is over; Stop then leaves the delivery
// queued, to be resumed at the next start.
func TestDrainGivesUpAtItsDeadline(t *testing.T) {
	e := newEnv(t)
	e.device(e.user)
	_, _ = e.st.Subscribe(context.Background(), e.user.ID, e.topic.ID, false, 1)
	hold := make(chan struct{})
	defer close(hold)
	e.fake.mu.Lock()
	e.fake.hold = hold
	e.fake.mu.Unlock()
	e.start()
	m := e.publish("Stuck", "x", 3)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := e.svc.Drain(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain: %v", err)
	}
	e.svc.Stop()
	if rows := e.rows(m, e.user); len(rows) != 1 || rows[0].Status != store.DeliveryQueued {
		t.Fatalf("rows after stop: %+v", rows)
	}
}

// With nothing on its way, Drain returns at once.
func TestDrainIdle(t *testing.T) {
	e := newEnv(t)
	e.start()
	start := time.Now()
	if err := e.svc.Drain(context.Background()); err != nil || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("idle drain: %v after %v", err, time.Since(start))
	}
}
