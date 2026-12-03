// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// RC1, the owner's review of PR #31: the stored run is the wizard's, made
// before the first device and the first message. Current says how Skirl's
// own data is now, from the device list the admin's pages show; the
// database check and push-reach stay the run's, and Current opens no
// connection to anyone.
func TestCurrentSaysHowSkirlsOwnDataIsNow(t *testing.T) {
	f := newDeliveryFixture(t)
	ctx := context.Background()
	var reached atomic.Int32
	f.down["web.push.apple.com"] = errors.New("no answer")
	r := f.runnerWith(func(c *Config) {
		reach := c.Reach
		c.Reach = func(ctx context.Context, host string) error { reached.Add(1); return reach(ctx, host) }
	})
	if _, err := r.Run(ctx, Asked); err != nil {
		t.Fatal(err)
	}
	if reached.Load() != 3 {
		t.Fatalf("the wizard's run tried %d push services, want 3", reached.Load())
	}
	stored := byID(*value(r.Last(ctx)))

	// After the run: a device, its test, a message received.
	ann := f.user(t, "ann")
	phone := f.device(t, ann, "Pixel 8")
	f.deliver(t, nil, phone, store.DeliverySent, 120)
	if _, err := f.st.ReceiveDelivery(ctx, "r1", f.now.Unix()-100, ""); err != nil {
		t.Fatal(err)
	}
	f.deliver(t, f.message(t, 60), phone, store.DeliveryReceived, 60)
	f.keys = errors.New("no push key pair is stored")
	f.down["web.push.apple.com"] = nil

	reached.Store(0)
	cur := value(r.Current(ctx))
	if reached.Load() != 0 {
		t.Fatalf("Current tried %d push services", reached.Load())
	}
	now := byID(*cur)
	sum := value(r.Devices(ctx))
	if d := now["devices"]; d.Counts["receiving"] != sum.ByState[store.DeviceReceiving] || d.Counts["receiving"] != 1 ||
		d.Counts["not_receiving"] != sum.NotReceiving || d.Counts["people"] != sum.People || d.Status != Pass {
		t.Errorf("devices %+v, the list %+v", d, sum)
	}
	if d := now["deliveries"]; d.Counts["received"] != 2 || d.Counts["tests"] != 1 || d.Counts["messages"] != 1 {
		t.Errorf("deliveries %+v", d)
	}
	if now["push-keys"].Status != Fail {
		t.Errorf("push-keys %+v", now["push-keys"])
	}
	// The run's own: as they were, at the run's time.
	if now["push-reach"].Status != Warn || now["push-reach"].Found != stored["push-reach"].Found || now["database"].Found != stored["database"].Found ||
		cur.At != f.now.Unix() {
		t.Errorf("push-reach %+v, database %+v, at %d", now["push-reach"], now["database"], cur.At)
	}
	ids := make([]string, len(cur.Checks))
	for i, c := range cur.Checks {
		ids[i] = c.ID
	}
	if got := len(ids); got != 9 || ids[0] != "database" || ids[3] != "push-reach" || ids[7] != "admin-sends" || ids[8] != "requests" {
		t.Errorf("checks in the order %v", ids)
	}
	// Nothing stored yet: nothing to show.
	empty := newDeliveryFixture(t)
	if run, err := empty.runner().Current(ctx); err != nil || run != nil {
		t.Fatalf("no run stored: %v %v", run, err)
	}
	// A run an older Skirl stored, before admin-sends and device-sign-ins
	// existed: those are worked out like the others; the run's own stay.
	old := `{"at":1795599000,"checks":[{"id":"database","status":"pass","found":"Old."},{"id":"push-reach","status":"pass","found":"Old."},{"id":"devices","status":"warn","found":"Old."}]}`
	if err := empty.st.SetSetting(ctx, empty.ws, KeyLast, old); err != nil {
		t.Fatal(err)
	}
	run := value(empty.runner().Current(ctx))
	got := byID(*run)
	if len(run.Checks) != 9 || got["database"].Found != "Old." || got["push-reach"].Found != "Old." || got["devices"].Found == "Old." ||
		got["admin-sends"].ID == "" || got["device-sign-ins"].ID == "" || got["requests"].ID == "" || run.At != 1795599000 {
		t.Fatalf("an older Skirl's run: %+v", run)
	}
}

// A run nobody asked for tries only the push services the devices use, and
// push-reach is the one check Current cannot work out again. The first
// iPhone after it would show "not tried, as no device uses it" beside the
// iPhone in the device list: a page that reads that run starts one at once,
// which tries Apple's too, and then none.
func TestARunThatDidNotTryAServiceADeviceUsesIsCheckedAgain(t *testing.T) {
	f := newDeliveryFixture(t)
	ctx := context.Background()
	var tried []string
	var mu sync.Mutex
	r := f.runnerWith(func(c *Config) {
		reach := c.Reach
		c.Reach = func(ctx context.Context, host string) error {
			mu.Lock()
			tried = append(tried, host)
			mu.Unlock()
			return reach(ctx, host)
		}
	})
	ann := f.user(t, "ann")
	f.device(t, ann, "Pixel 8") // Google's
	if _, err := r.Run(ctx, Unattended); err != nil {
		t.Fatal(err)
	}
	last := value(r.Last(ctx))
	if r.Refresh(ctx, last) {
		t.Fatal("a fresh run that tried every service in use was run again")
	}
	iphone := &store.Device{WorkspaceID: f.ws, UserID: ann.ID, Label: "iPhone", Origin: "https://x", Endpoint: "https://web.push.apple.com/abc",
		P256dh: "p", Auth: "a", CreatedAt: 1, LastSeenAt: 1}
	if _, err := f.st.RegisterDevice(ctx, iphone, 20); err != nil {
		t.Fatal(err)
	}
	tried = nil
	if !r.Refresh(ctx, last) {
		t.Fatal("a run that did not try Apple's, which a device uses now, was not run again")
	}
	deadline := time.Now().Add(10 * time.Second)
	for r.Running() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	last = value(r.Last(ctx))
	mu.Lock()
	n := len(tried)
	mu.Unlock()
	if n != 2 || r.Refresh(ctx, last) {
		t.Fatalf("the new run tried %d services (Google's and Apple's, want 2), or it is run again", n)
	}
	for _, s := range byID(*last)["push-reach"].Services {
		if (s.Host == "updates.push.services.mozilla.com") != s.NotChecked {
			t.Errorf("%+v", s)
		}
	}
}

// value is v, when err is nil.
func value[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// runnerWith is the fixture's runner with its configuration changed.
func (f *fixture) runnerWith(change func(*Config)) *Runner {
	r := f.runner()
	change(&r.cfg)
	return r
}
