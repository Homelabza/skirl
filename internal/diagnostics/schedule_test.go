// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// reachLog records the hosts a runner tried.
type reachLog struct {
	mu    sync.Mutex
	hosts []string
}

func (l *reachLog) tried() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := slices.Clone(l.hosts)
	slices.Sort(out)
	l.hosts = nil
	return out
}

func (f *fixture) recordingRunner(l *reachLog, mutate func(*Config)) *Runner {
	r := f.runner()
	cfg := r.cfg
	cfg.Reach = func(_ context.Context, host string) error {
		l.mu.Lock()
		l.hosts = append(l.hosts, host)
		l.mu.Unlock()
		return nil
	}
	if mutate != nil {
		mutate(&cfg)
	}
	return New(cfg)
}

// A run nobody asked for contacts only the push services the devices use;
// one an admin asked for tries all three (README.md, Privacy).
func TestUnattendedRunsTryOnlyThePushServicesInUse(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var l reachLog
	r := f.recordingRunner(&l, nil)

	c := byID(must(r.Run(ctx, Unattended)))["push-reach"]
	if got := l.tried(); len(got) != 0 || c.Status != Skipped {
		t.Fatalf("no devices: tried %v, status %s", got, c.Status)
	}
	for _, s := range c.Services {
		if !s.NotChecked {
			t.Errorf("no devices, %s checked", s.Host)
		}
	}

	ann := f.user(t, "ann")
	d := &store.Device{WorkspaceID: f.ws, UserID: ann.ID, Label: "Chrome", Origin: "https://x", Endpoint: "https://fcm.googleapis.com/fcm/send/abc",
		P256dh: "p", Auth: "a", CreatedAt: 1, LastSeenAt: 1}
	if _, err := f.st.RegisterDevice(ctx, d, 20); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute) // past the six-a-minute limit's burst, to be safe
	c = byID(must(r.Run(ctx, Unattended)))["push-reach"]
	if got := l.tried(); !slices.Equal(got, []string{"fcm.googleapis.com"}) || c.Status != Pass {
		t.Fatalf("a Chrome device: tried %v, status %s %q", got, c.Status, c.Found)
	}
	for _, s := range c.Services {
		if s.NotChecked != (s.Host != "fcm.googleapis.com") {
			t.Errorf("%s: not checked %v", s.Host, s.NotChecked)
		}
	}

	c = byID(must(r.Run(ctx, Asked)))["push-reach"]
	if got := l.tried(); len(got) != 3 || c.Status != Pass {
		t.Fatalf("asked: tried %v, status %s", got, c.Status)
	}
}

// The schedule runs first after its delay, then on every Kick, and every
// interval; Done hears each run.
func TestScheduleRunsAtStartOnKickAndEveryInterval(t *testing.T) {
	f := newFixture(t)
	var runs atomic.Int32
	r := f.recordingRunner(&reachLog{}, func(c *Config) {
		c.Done = func(Run) { runs.Add(1) }
		// Time moves on with each run, so the limit never bites here.
		var n atomic.Int64
		c.Now = func() time.Time { return f.now.Add(time.Duration(n.Add(1)) * time.Minute) }
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		r.Schedule(ctx, 20*time.Millisecond, time.Hour)
		close(done)
	}()
	waitFor(t, func() bool { return runs.Load() == 1 }, "the first run")
	r.Kick()
	waitFor(t, func() bool { return runs.Load() == 2 }, "the run after a kick")
	cancel()
	<-done

	// Every interval.
	runs.Store(0)
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	go r.Schedule(ctx, time.Millisecond, 30*time.Millisecond)
	waitFor(t, func() bool { return runs.Load() >= 3 }, "runs every interval")
}

// A scheduled run that cannot start is logged, not fatal, and tried again.
func TestAScheduledRunThatCannotStartIsLogged(t *testing.T) {
	f := newFixture(t)
	warned := make(chan string, 4)
	r := f.recordingRunner(&reachLog{}, func(c *Config) { c.Log = warnings(warned) })
	for range 6 {
		must(r.Run(context.Background(), Asked)) // the limit's whole burst
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Schedule(ctx, time.Millisecond, time.Hour)
	select {
	case msg := <-warned:
		if msg == "" {
			t.Fatal("empty warning")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no warning")
	}
}

type warnings chan string

func (w warnings) Warn(msg string, args ...any) { w <- fmt.Sprint(msg, args) }

func waitFor(t *testing.T, ok func() bool, what string) {
	t.Helper()
	for range 300 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
