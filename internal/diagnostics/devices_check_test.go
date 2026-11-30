// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// SEC3 A2: the devices check follows the device's status rule. A device
// that confirmed a notification recently never warns, whatever came after
// (a laptop asleep, a sign-out and sign-in); one asks for a test only for
// a failure since, a new build since, or 30 days without a confirmation.
func TestDevicesCheckFollowsTheStatusRule(t *testing.T) {
	f := newDeliveryFixture(t)
	ctx := context.Background()
	ann := f.user(t, "ann")
	if err := f.st.CreateSession(ctx, store.Session{IDHash: "s1", UserID: ann.ID, ExpiresAt: f.now.Unix() + 3600, Kind: store.SessionBrowser}); err != nil {
		t.Fatal(err)
	}
	mac := &store.Device{WorkspaceID: f.ws, UserID: ann.ID, Label: "Chrome on macOS", Origin: "https://x", Endpoint: "https://fcm.googleapis.com/mac",
		P256dh: "p", Auth: "a", CreatedAt: 1, LastSeenAt: 1, SessionHash: "s1"}
	if _, err := f.st.RegisterDevice(ctx, mac, 20); err != nil {
		t.Fatal(err)
	}
	f.deliver(t, f.message(t, 600), mac, store.DeliverySent, 600)
	if _, err := f.st.ReceiveDelivery(ctx, "r2", f.now.Unix()-500, "b1"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		f.deliver(t, f.message(t, 60), mac, store.DeliverySent, 60) // asleep since
	}
	c := byID(must(f.runner().Run(ctx, Asked)))
	if d := c["devices"]; d.Status != Pass || d.Counts["receiving"] != 1 || d.Counts["needs_test"] != 0 {
		t.Fatalf("a device confirmed 8 minutes ago, asleep since: %+v", d)
	}
	sum, _ := SummariseAt(ctx, f.st, f.ws, "", f.now.Unix(), "")
	if len(sum.Rows) != 1 || sum.Rows[0].State != store.DeviceReceiving || sum.Rows[0].Waiting != 5 || sum.Rows[0].Attention != "" ||
		sum.Rows[0].Untied || len(sum.Rows[0].History) == 0 {
		t.Fatalf("its row: %+v", sum.Rows)
	}

	// A failure since its confirmation: it asks for a test, and the check says why.
	if err := f.st.DeviceFailed(ctx, mac.ID, f.now.Unix()-30, "push service refused: 403"); err != nil {
		t.Fatal(err)
	}
	d := byID(must(f.runner().Run(ctx, Asked)))["devices"]
	if d.Status != Warn || d.Counts["test_failed"] != 1 ||
		!strings.Contains(d.Found, "1 device needs a test: a notification failed to reach it since it last confirmed one.") ||
		!strings.HasPrefix(d.Fix, "Send a test from the Devices list") {
		t.Fatalf("after a failure: %+v", d)
	}
	sum, _ = SummariseAt(ctx, f.st, f.ws, "", f.now.Unix(), "")
	if r := sum.Rows[0]; r.Attention != store.AttentionFailed || r.FailedReason != "push service refused: 403" {
		t.Fatalf("its row after a failure: %+v", r)
	}
}

// SEC3 B6: devices from before 1.0.0-test.12 are tied to no sign-in.
func TestDeviceSignInsCheck(t *testing.T) {
	f := newDeliveryFixture(t)
	ctx := context.Background()
	ann := f.user(t, "ann")
	f.device(t, ann, "Old laptop")
	f.device(t, ann, "Old phone")
	c := byID(must(f.runner().Run(ctx, Asked)))["device-sign-ins"]
	if c.Status != Warn || c.Counts["untied"] != 2 ||
		c.Found != "2 devices need Skirl opened once: they are not tied to a sign-in yet." ||
		!strings.HasPrefix(c.Means, "Signing out on them does not stop their notifications yet.") {
		t.Fatalf("two untied: %+v", c)
	}
	sum, _ := SummariseAt(ctx, f.st, f.ws, "", f.now.Unix(), "")
	if !sum.Rows[0].Untied || !sum.Rows[1].Untied {
		t.Fatalf("rows: %+v", sum.Rows)
	}
}

// A person who signed in, but only where no device is allowed (a shared
// computer) or reported nothing, is not "No sign-in yet".
func TestSignedInWithoutADevice(t *testing.T) {
	f := newDeliveryFixture(t)
	ctx := context.Background()
	bob := f.user(t, "bob")
	if err := f.st.CreateSession(ctx, store.Session{IDHash: "bob-shared", UserID: bob.ID, CreatedAt: 5, ExpiresAt: f.now.Unix() + 3600,
		Kind: store.SessionShared}); err != nil {
		t.Fatal(err)
	}
	f.user(t, "lee")
	sum, _ := SummariseAt(ctx, f.st, f.ws, "", f.now.Unix(), "")
	rows := map[string]Row{}
	for _, r := range sum.Rows {
		rows[r.User] = r
	}
	if r := rows["bob"]; r.State != StateOff || r.Label != "No device yet" || !strings.Contains(r.Reason, "shared computer") {
		t.Errorf("bob signed in on a shared computer: %+v", r)
	}
	if r := rows["lee"]; r.State != StateNever || r.Reason != "No sign-in yet." {
		t.Errorf("lee never signed in: %+v", r)
	}
}
