// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// RC1 review, item 11: Microsoft's push service (WNS, Edge on a computer)
// answers 406 Not Acceptable, with Retry-After, to a sender over its
// throttle limit. Skirl waits as asked, up to maxRetryAfter, and tries
// again, as after a 429; it took it for a final refusal before ("push
// service refused: 406" at once).
func TestRC1_11_MicrosoftsThrottleIsWaitedOut(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.PerHost = 1 }) // one at a time: the third push is the one over the limit
	e.fake.service, e.fake.wnsLimit = "wns", 2
	e.start()
	d, _ := e.device(e.user)
	var ms []*store.Message
	for i := range 3 {
		ms = append(ms, e.publish("burst", itoa(i), 3))
	}
	for range 3 {
		e.fake.next(t)
	}
	// The third waits out the minute the service named, not the
	// schedule's 5 seconds, and is taken at its second try.
	if w := e.clock.fire(t); w != wnsWindow {
		t.Fatalf("after 406 with Retry-After: waited %s, want %s", w, wnsWindow)
	}
	e.fake.next(t)
	var attempts []int
	for _, m := range ms {
		e.waitFor("sent", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliverySent })
		attempts = append(attempts, e.rows(m, e.user)[0].Attempts)
	}
	slices.Sort(attempts)
	if !slices.Equal(attempts, []int{1, 1, 2}) {
		t.Fatalf("attempts %v, want two at the first try and one at the second", attempts)
	}
	if dv := e.deviceState(d.ID); dv.State == store.DeviceFailing || dv.FailedReason != "" {
		t.Fatalf("the throttle counted against the device: %+v", dv)
	}
}

// A 406 to every try fails as busy, as a 429 does: the delivery log and
// Diagnostics say the push service was busy, not that it refused this
// device, and the device asks for a test (CountsAgainstDevice) without
// turning failing.
func TestRC1_11_MicrosoftsThrottleAtEveryTry(t *testing.T) {
	e := newEnv(t)
	e.fake.service = "wns"
	e.start()
	d, sub := e.device(e.user)
	path := strings.TrimPrefix(sub.endpoint, e.fake.URL)
	codes := make([]int, len(retryDelays)+1)
	for i := range codes {
		codes[i] = 406
	}
	e.fake.answer(path, codes...)
	e.fake.mu.Lock()
	e.fake.headers[path] = map[string][]string{"Retry-After": {"3600"}}
	e.fake.mu.Unlock()
	m := e.publish("t", "x", 3)
	var waits []time.Duration
	for range retryDelays {
		e.fake.next(t)
		waits = append(waits, e.clock.fire(t))
	}
	e.fake.next(t)
	e.waitFor("failed", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliveryFailed })
	row := e.rows(m, e.user)[0]
	if row.Attempts != len(retryDelays)+1 || row.Reason != "push service refused: 406" {
		t.Fatalf("row %+v", row)
	}
	for _, w := range waits {
		if w != maxRetryAfter {
			t.Fatalf("waits %v: Retry-After 3600 is capped at %s", waits, maxRetryAfter)
		}
	}
	if k := FailureKind(row.Reason); k != FailBusy || !CountsAgainstDevice(row.Reason) {
		t.Fatalf("406 is %q", k)
	}
	// The device's record is written before the line's: read it at once.
	if dv := e.deviceState(d.ID); dv.State == store.DeviceFailing || dv.FailedReason != row.Reason {
		t.Fatalf("the device: %+v", dv)
	}
}
