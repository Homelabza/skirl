// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

type fixture struct {
	st   *store.SQLite
	ws   int64
	now  time.Time
	keys error
	down map[string]error
	// proxy is the proxy setting the trusted-proxies check reads.
	proxy ProxyTrust
	// refusals is what admin-sends reads (feeds_test.go).
	refusals []Refusal
	// requests is what the requests check reads (requests_test.go).
	requests RequestRefusals
	// path is the database's file, for what no store method writes
	// (deliveries_groups_test.go).
	path string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "skirl.db")
	st, err := store.OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, _ := st.DefaultWorkspace(context.Background())
	return &fixture{st: st, ws: ws.ID, now: time.Unix(1_795_600_000, 0), down: map[string]error{}, path: path}
}

func (f *fixture) runner() *Runner {
	return New(Config{
		Store: f.st, WorkspaceID: f.ws, Engine: "SQLite", Location: "/data/skirl.db",
		Reach: func(ctx context.Context, host string) error {
			if err, ok := f.down[host]; ok {
				if errors.Is(err, context.DeadlineExceeded) {
					<-ctx.Done() // a hang: the 5 s limit must end it
					return ctx.Err()
				}
				return err
			}
			return nil
		},
		ReachError: func(err error) string { return "unreachable: " + err.Error() },
		Hosts:      []string{"fcm.googleapis.com", "updates.push.services.mozilla.com", "web.push.apple.com"},
		CheckKeys:  func(context.Context) error { return f.keys },
		Proxy:      func() ProxyTrust { return f.proxy },
		Refusals:   func() []Refusal { return f.refusals },
		Requests:   func() RequestRefusals { return f.requests },
		Now:        func() time.Time { return f.now },
	})
}

func byID(run Run) map[string]Check {
	out := map[string]Check{}
	for _, c := range run.Checks {
		out[c.ID] = c
	}
	return out
}

func (f *fixture) user(t *testing.T, name string) store.User {
	t.Helper()
	u := store.User{WorkspaceID: f.ws, Username: name, PasswordHash: "x", Role: store.RoleMember, CreatedAt: 1}
	if err := f.st.CreateUser(context.Background(), &u); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestHealthyRun(t *testing.T) {
	f := newFixture(t)
	r := f.runner()
	run, err := r.Run(context.Background(), Asked)
	if err != nil {
		t.Fatal(err)
	}
	got := byID(run)
	if len(run.Checks) != 9 || run.At != f.now.Unix() {
		t.Fatalf("run %+v", run)
	}
	for _, id := range []string{"database", "trusted-proxies", "push-keys", "push-reach", "devices", "device-sign-ins", "deliveries", "admin-sends", "requests"} {
		if got[id].Status != Pass {
			t.Errorf("%s: %+v", id, got[id])
		}
	}
	if d := got["database"]; d.Detail["engine"] != "SQLite" || !strings.Contains(d.Found, "/data/skirl.db") {
		t.Errorf("database %+v", d)
	}
	if len(got["push-reach"].Services) != 3 || !got["push-reach"].Services[2].OK || got["push-reach"].Services[2].Name != "Apple (Safari, iPhone, iPad)" {
		t.Errorf("push-reach %+v", got["push-reach"])
	}
	last, err := r.Last(context.Background())
	if err != nil || last == nil || len(last.Checks) != 9 || last.At != run.At {
		t.Fatalf("last %+v %v", last, err)
	}
}

func TestFailures(t *testing.T) {
	f := newFixture(t)
	f.keys = errors.New("the stored public key does not match the private key")
	f.down["web.push.apple.com"] = errors.New("refused")
	got := byID(must(f.runner().Run(context.Background(), Asked)))
	if c := got["push-keys"]; c.Status != Fail || c.Found != "The stored public key does not match the private key." || c.Fix == "" || c.Means == "" {
		t.Errorf("push-keys %+v", c)
	}
	if c := got["push-reach"]; c.Status != Warn || !strings.Contains(c.Found, "Apple") || !strings.Contains(c.Fix, "web.push.apple.com") ||
		strings.Contains(c.Fix, "fcm") {
		t.Errorf("one service down %+v", c)
	}

	// All down, one of them hanging: fail, and within the limit.
	f.keys = nil
	f.down["fcm.googleapis.com"] = errors.New("refused")
	f.down["updates.push.services.mozilla.com"] = context.DeadlineExceeded
	start := time.Now()
	r := New(f.runner().cfg)
	got = byID(must(r.Run(context.Background(), Asked)))
	if c := got["push-reach"]; c.Status != Fail || c.Means == "" {
		t.Errorf("all down %+v", c)
	}
	if time.Since(start) > CheckTimeout+2*time.Second {
		t.Errorf("a hanging service held the run for %s", time.Since(start))
	}

	// Push off: skipped.
	cfg := f.runner().cfg
	cfg.Reach = nil
	if c := byID(must(New(cfg).Run(context.Background(), Asked)))["push-reach"]; c.Status != Skipped {
		t.Errorf("push off %+v", c)
	}
}

func must(run Run, err error) Run {
	if err != nil {
		panic(err)
	}
	return run
}

func TestOneRunAtATimeAndSixAMinute(t *testing.T) {
	f := newFixture(t)
	r := f.runner()
	r.busy.Lock()
	if _, err := r.Run(context.Background(), Asked); !errors.Is(err, ErrRunning) {
		t.Fatalf("second run at once: %v", err)
	}
	r.busy.Unlock()
	for i := range 6 {
		if _, err := r.Run(context.Background(), Asked); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	if _, err := r.Run(context.Background(), Asked); !errors.Is(err, ErrTooMany) {
		t.Fatalf("seventh run in a minute: %v", err)
	}
	f.now = f.now.Add(10 * time.Second)
	if _, err := r.Run(context.Background(), Asked); err != nil {
		t.Fatalf("after 10 s: %v", err)
	}
}

func TestDevicesAndDeliveriesChecks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ann, bob := f.user(t, "ann"), f.user(t, "bob")
	topic, _, _ := f.st.CreateTopic(ctx, store.Topic{WorkspaceID: f.ws, Name: "alerts", CreatedAt: 1}, 0)
	dev := func(u store.User, ep string) *store.Device {
		d := &store.Device{WorkspaceID: f.ws, UserID: u.ID, Label: "Chrome on macOS", Origin: "https://x", Endpoint: ep, P256dh: "p", Auth: "a", CreatedAt: 1, LastSeenAt: 1}
		if _, err := f.st.RegisterDevice(ctx, d, 20); err != nil {
			t.Fatal(err)
		}
		return d
	}
	annDev, bobDev := dev(ann, "https://fcm.googleapis.com/a"), dev(bob, "https://fcm.googleapis.com/b")
	_ = f.st.SetDeviceState(ctx, bobDev.ID, store.DeviceFailing, "the browser's push registration is gone")
	var ds []*store.Delivery
	for i := range 21 {
		m := &store.Message{ID: "m" + string(rune('a'+i)), WorkspaceID: f.ws, TopicID: topic.ID, Time: f.now.Unix(), Expires: f.now.Unix() + 100, Body: "x"}
		if err := f.st.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, &store.Delivery{MessageSeq: m.Seq, DeviceID: annDev.ID, Status: store.DeliveryQueued, ReceiptHash: m.ID, CreatedAt: f.now.Unix() - 60})
	}
	if err := f.st.CreateDeliveries(ctx, ds); err != nil {
		t.Fatal(err)
	}
	for i, d := range ds {
		if i < 2 {
			_ = f.st.DeliveryFailed(ctx, d.ID, 4, "push service refused: 400")
		} else {
			_ = f.st.DeliverySent(ctx, d, f.now.Unix())
		}
	}
	_, _ = f.st.ReceiveDelivery(ctx, ds[5].ReceiptHash, f.now.Unix(), "")

	got := byID(must(f.runner().Run(ctx, Asked)))
	if c := got["devices"]; c.Status != Warn || c.Counts["failing"] != 1 || c.Counts["receiving"] != 1 || c.Counts["not_receiving"] != 1 ||
		!strings.Contains(c.Found, "1 person has no device receiving") {
		t.Errorf("devices %+v", c)
	}
	if c := got["deliveries"]; c.Status != Warn || c.Found != "In the last 24 hours 2 of 21 notifications failed: 2 to Chrome on macOS (ann). The push service refused them." {
		t.Errorf("deliveries %+v", c)
	}
	b, _ := json.Marshal(got["deliveries"])
	if strings.Contains(string(b), "400") {
		t.Errorf("a push service answer leaked into the summary: %s", b)
	}
}

func TestClientState(t *testing.T) {
	for _, c := range []struct {
		platform        string
		installed       bool
		push            string
		label, state, r string
	}{
		{"Safari on iOS", false, store.PushNotInstalled, "iPhone, Safari tab", StateNotInstalled, "iPhones only get notifications from the Home Screen app, not from a Safari tab."},
		{"Safari on iPadOS", false, store.PushNotInstalled, "iPad, Safari tab", StateNotInstalled, "iPads only get notifications from the Home Screen app, not from a Safari tab."},
		{"Safari on iOS", true, store.PushOff, "iPhone, Home Screen app", StateOff, "Notifications are not turned on in that browser."},
		{"Chrome on Windows", false, store.PushBlocked, "Chrome on Windows", StateBlocked, "Notifications are blocked in that browser."},
		{"Firefox on Linux", false, store.PushUnsupported, "Firefox on Linux", StateUnsupported, "That browser cannot receive notifications."},
		{"Chrome on Android", true, store.PushInsecure, "Chrome on Android, installed", StateInsecure, "Skirl was opened in that browser over plain HTTP; notifications need HTTPS."},
		{"Edge on Windows", false, store.PushOn, "Edge on Windows", store.DeviceWaiting, "Notifications are on, but none has arrived yet."},
	} {
		label, state, reason := ClientState(store.ClientSeen{Platform: c.platform, Installed: c.installed, Push: c.push})
		if label != c.label || state != c.state || reason != c.r {
			t.Errorf("%s/%v/%s: %q %q %q", c.platform, c.installed, c.push, label, state, reason)
		}
	}
	// RC1, item 7: the admin's list showed sam's Chrome as "Notifications are
	// not turned on in this browser", which reads as the admin's own. A
	// reason is about the browser its row names, for whoever reads it.
	ownBrowser := regexp.MustCompile(`(?i)\bthis (browser|device)\b|\bhere\b`)
	for _, platform := range []string{"Chrome on macOS", "Safari on iOS", "Safari on iPadOS", "Firefox on Linux", "not a platform"} {
		for _, push := range []string{store.PushOn, store.PushOff, store.PushBlocked, store.PushUnsupported, store.PushNotInstalled, store.PushInsecure, "unknown"} {
			for _, installed := range []bool{false, true} {
				if _, _, reason := ClientState(store.ClientSeen{Platform: platform, Installed: installed, Push: push}); ownBrowser.MatchString(reason) {
					t.Errorf("%s/%s/%v: %q speaks of the reader's own browser", platform, push, installed, reason)
				}
			}
		}
	}
	for _, p := range []string{"Safari on iOS", "Samsung Internet on Android", "Browser on Unknown"} {
		if !ValidPlatform(p) {
			t.Errorf("%q refused", p)
		}
	}
	for _, p := range []string{"", "Safari", "<script> on iOS", "Safari on iOS ", "Chrome on Windows\n"} {
		if ValidPlatform(p) {
			t.Errorf("%q accepted", p)
		}
	}
}

func TestSummaryRows(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sam, priya, lee := f.user(t, "sam"), f.user(t, "priya"), f.user(t, "lee")
	_ = lee
	// sam only opened Skirl in Safari on an iPhone.
	_, _ = f.st.SeeClient(ctx, store.ClientSeen{WorkspaceID: f.ws, UserID: sam.ID, Platform: "Safari on iOS", Push: store.PushNotInstalled, SeenAt: 10}, 0)
	// priya has a waiting Firefox, and her browser said "on".
	d := &store.Device{WorkspaceID: f.ws, UserID: priya.ID, Label: "Firefox on Windows", Origin: "https://x", Endpoint: "https://updates.push.services.mozilla.com/p", P256dh: "p", Auth: "a", CreatedAt: 1, LastSeenAt: 1}
	_, _ = f.st.RegisterDevice(ctx, d, 20)
	_, _ = f.st.SeeClient(ctx, store.ClientSeen{WorkspaceID: f.ws, UserID: priya.ID, Platform: "Firefox on Windows", Push: store.PushOn, SeenAt: 10}, 0)

	sum, err := Summarise(ctx, f.st, f.ws, "")
	if err != nil {
		t.Fatal(err)
	}
	if sum.People != 3 || sum.Devices != 1 || sum.NotReceiving != 3 || len(sum.Rows) != 3 {
		t.Fatalf("summary %+v", sum)
	}
	rows := map[string]Row{}
	for _, r := range sum.Rows {
		rows[r.User] = r
	}
	if r := rows["sam"]; r.State != StateNotInstalled || r.Label != "iPhone, Safari tab" || r.DeviceID != 0 || !strings.HasPrefix(r.Reason, "iPhones only get notifications from the Home Screen app") {
		t.Errorf("sam %+v", r)
	}
	if r := rows["priya"]; r.DeviceID != d.ID || r.State != store.DeviceWaiting || r.Reason != "No notification has arrived yet." {
		t.Errorf("priya %+v", r)
	}
	if r := rows["lee"]; r.State != StateNever || r.Reason != "No sign-in yet." {
		t.Errorf("lee %+v", r)
	}
}
