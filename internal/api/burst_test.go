// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/ratelimit"
)

// RC6: a burst of messages, as on 2026-12-03 (Wazuh, 9 a minute, one topic,
// four devices of one person who is an admin) and ten times faster than
// that for a minute (10 a second), through the real handler, the real push
// service and a push service that accepts every push and has its device
// confirm it. The clock of the change events' windows, of the rate limits
// and of the receipts is the test's (burst_helpers_test.go), so ten
// minutes take a few seconds.

// burstRun is one run's settings.
type burstRun struct {
	every    time.Duration // one message this often
	messages int
	// confirm is how long each device takes to confirm a push (0: at once);
	// one device per entry.
	confirm []time.Duration
	streams int // the admin's open tabs
	limits  ratelimit.Config
	// tick is the clock's step (burstTick if 0); a test that counts only
	// totals, with devices that confirm at once, may take r.every.
	tick time.Duration
}

type burstResult struct {
	hs      *harness
	streams []*tally
	push    *confirmingPush
	clock   *simClock
}

// burstTick is the test clock's step.
const burstTick = 100 * time.Millisecond

// runBurst publishes r.messages to one topic, one every r.every of the
// test's clock, with the person's own token, to the admin's devices, while
// r.streams of the admin's tabs hold their event streams open. After each
// step of the clock it waits until the pushes are sent, every receipt due
// is answered and the streams have heard all of it, then moves on.
func runBurst(t *testing.T, r burstRun, opts ...option) burstResult {
	t.Helper()
	clock := newSimClock(testNow)
	fake := newConfirmingPush(t, clock)
	opts = append([]option{withKeepalive(time.Hour), withPush(&fakePush{Server: fake.Server}),
		func(c *harnessConfig) { c.Limits = ratelimit.New(r.limits, clock.Now) }}, opts...)
	hs := newHarness(t, opts...)
	hs.h.live.after = clock.after
	srv := hs.serve()
	fake.target = srv.URL
	admin := hs.adminSession()
	hs.publish("alerts", "the topic", nil)
	if rec := hs.api(http.MethodPut, "/api/v1/topics/alerts/subscription", "", admin); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("subscribe: %d %s", rec.Code, rec.Body)
	}
	for i, after := range r.confirm {
		p := newPhone(t)
		path := fmt.Sprintf("/push/phone-%d", i)
		fake.add(path, p, after)
		pk, ak := p.keys()
		if _, code := hs.registerSub(admin, fake.URL+path, pk, ak, ""); code != 201 && code != 200 {
			t.Fatalf("device %d: %d", i, code)
		}
	}
	hs.drainPush()
	clock.advance(10 * time.Minute) // the set-up's windows are over and its requests back
	res := burstResult{hs: hs, push: fake, clock: clock}
	for range r.streams {
		res.streams = append(res.streams, listen(t, srv, admin, clock))
	}
	round := 0
	settle := func() {
		t.Helper()
		hs.drainPush()
		sent := fake.release()
		deadline := time.Now().Add(10 * time.Second)
		for fake.answered() < sent {
			if time.Now().After(deadline) {
				t.Fatalf("%d receipts answered, want %d", fake.answered(), sent)
			}
			time.Sleep(time.Millisecond)
		}
		hearAll(t, hs, &round, res.streams...)
	}
	settle()
	tick := r.tick
	if tick == 0 {
		tick = burstTick
	}
	start := clock.Now()
	end := start.Add(time.Duration(r.messages)*r.every + 10*time.Second) // the last receipts and windows
	sent := 0
	for now := start; now.Before(end); now = clock.Now() {
		if sent < r.messages && !now.Before(start.Add(time.Duration(sent)*r.every)) {
			hs.publish("alerts", fmt.Sprintf("alert %d", sent), nil)
			sent++
		}
		settle()
		clock.advance(tick)
	}
	settle()
	return res
}

// report logs what each stream heard per minute, for the notes.
func (b burstResult) report(t *testing.T) {
	t.Helper()
	for i, s := range b.streams {
		s.mu.Lock()
		for m, counts := range s.byMinute {
			keys := make([]string, 0, len(counts))
			for k := range counts {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				parts = append(parts, fmt.Sprintf("%s %d", k, counts[k]))
			}
			t.Logf("stream %d, minute %d: %s", i, m, strings.Join(parts, ", "))
		}
		s.mu.Unlock()
	}
	t.Logf("receipts: %d answered 204, %d refused 429", b.push.status(http.StatusNoContent), b.push.status(http.StatusTooManyRequests))
}

// phonesAtOnce and phonesOverSeconds: four devices that confirm every push
// at once, and four that take from a third of a second to five seconds, as
// phones waking for it do.
var (
	phonesAtOnce      = []time.Duration{0, 0, 0, 0}
	phonesOverSeconds = []time.Duration{300 * time.Millisecond, 1500 * time.Millisecond, 3 * time.Second, 5 * time.Second}
)

// TestBurstMeasure is the measurement behind RC6's decisions on the server's
// change events (docs: the RC6 notes): what each of the admin's streams
// hears per minute. It runs with SKIRL_MEASURE_BURST=1 and logs the counts.
func TestBurstMeasure(t *testing.T) {
	if os.Getenv("SKIRL_MEASURE_BURST") == "" {
		t.Skip("a measurement: SKIRL_MEASURE_BURST=1 runs it")
	}
	for _, r := range []struct {
		name string
		run  burstRun
	}{
		{"9 a minute for 10 minutes, confirmed at once", burstRun{every: time.Minute / 9, messages: 90, confirm: phonesAtOnce, streams: 1, limits: noLimits()}},
		{"9 a minute for 10 minutes, confirmed over 5 seconds", burstRun{every: time.Minute / 9, messages: 90, confirm: phonesOverSeconds, streams: 1, limits: noLimits()}},
		{"10 a second for 60 seconds, confirmed at once", burstRun{every: 100 * time.Millisecond, messages: 600, confirm: phonesAtOnce, streams: 1, limits: noLimits()}},
		{"10 a second for 60 seconds, confirmed over 5 seconds", burstRun{every: 100 * time.Millisecond, messages: 600, confirm: phonesOverSeconds, streams: 1, limits: noLimits()}},
		// The receipts under the default limits: four phones behind one address.
		{"limits on, 9 a minute for 10 minutes", burstRun{every: time.Minute / 9, messages: 90, confirm: phonesOverSeconds, streams: 1, limits: ratelimit.DefaultConfig()}},
		{"limits on, 10 a second for 60 seconds", burstRun{every: 100 * time.Millisecond, messages: 600, confirm: phonesOverSeconds, streams: 1, limits: ratelimit.DefaultConfig()}},
	} {
		t.Run(r.name, func(t *testing.T) {
			began := time.Now()
			res := runBurst(t, r.run)
			res.report(t)
			t.Logf("took %v", time.Since(began))
		})
	}
}
