// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// docs/specs/T5.md, section 2: the devices check and the device list say
// what each device's service worker reported. A failed step in the last 24
// hours warns; a worker of an older build is said, and does not.
func TestDevicesCheckSaysWhatWorkersReported(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ann := f.user(t, "ann")
	d := &store.Device{WorkspaceID: f.ws, UserID: ann.ID, Label: "iPhone, Home Screen app", Origin: "https://x", Endpoint: "https://web.push.apple.com/a",
		P256dh: "p", Auth: "a", CreatedAt: 1, LastSeenAt: 1}
	if _, err := f.st.RegisterDevice(ctx, d, 20); err != nil {
		t.Fatal(err)
	}
	del := &store.Delivery{DeviceID: d.ID, Status: store.DeliveryQueued, ReceiptHash: "r1", CreatedAt: f.now.Unix() - 60}
	if err := f.st.CreateDeliveries(ctx, []*store.Delivery{del}); err != nil {
		t.Fatal(err)
	}
	del.Attempts = 1
	if err := f.st.DeliverySent(ctx, del, f.now.Unix()-55); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.ReceiveDelivery(ctx, "r1", f.now.Unix()-50, "mold111"); err != nil {
		t.Fatal(err)
	}
	run := func(build string) Check {
		t.Helper()
		cfg := f.runner().cfg
		cfg.WorkerBuild = build
		return byID(must(New(cfg).Run(ctx, Asked)))["devices"]
	}

	// The server's build unknown (dev mode): nothing needs an update.
	if c := run(""); c.Status != Pass || c.Counts["needs_update"] != 0 || c.Found != "1 device receiving, 0 waiting, 0 failing." {
		t.Errorf("no server build: %+v", c)
	}
	// Another build: said and counted, and still a pass.
	c := run("mnew222")
	if c.Status != Pass || c.Counts["needs_update"] != 1 || c.Counts["handler_errors"] != 0 ||
		c.Found != "1 device receiving, 0 waiting, 0 failing. 1 device needs to open Skirl once to update." {
		t.Errorf("an older worker: %+v", c)
	}
	if c := run("mold111"); c.Counts["needs_update"] != 0 || strings.Contains(c.Found, "update") {
		t.Errorf("the same build: %+v", c)
	}

	// A failed step more than 24 hours ago: shown on the row, no warning.
	old := store.WorkerError{Step: "badge", Error: "TypeError", Message: "setAppBadge is not a function", At: f.now.Add(-25 * time.Hour).Unix()}
	if _, err := f.st.HandlerFailed(ctx, "r1", old, ""); err != nil {
		t.Fatal(err)
	}
	if c := run("mold111"); c.Status != Pass || c.Counts["handler_errors"] != 0 {
		t.Errorf("an old failure: %+v", c)
	}
	// Within the 24 hours: a warning that says where to look.
	recent := store.WorkerError{Step: "show", Error: "TypeError", Message: "x is not a function", At: f.now.Add(-time.Hour).Unix()}
	if _, err := f.st.HandlerFailed(ctx, "r1", recent, ""); err != nil {
		t.Fatal(err)
	}
	c = run("mnew222")
	if c.Status != Warn || c.Counts["handler_errors"] != 1 || c.Counts["not_receiving"] != 0 ||
		c.Found != "1 device receiving, 0 waiting, 0 failing. 1 device needs to open Skirl once to update. On 1 device, Skirl's code failed in the last 24 hours." ||
		!strings.HasPrefix(c.Means, "Skirl's code on that device failed at a step") || !strings.Contains(c.Fix, "the step and the error") {
		t.Errorf("a recent failure: %+v", c)
	}

	// The device list's row carries the build, whether it is behind, and
	// the last failure, as the API sends it.
	sum, err := Summarise(ctx, f.st, f.ws, "mnew222")
	if err != nil || len(sum.Rows) != 1 {
		t.Fatalf("summary %+v %v", sum, err)
	}
	b, _ := json.Marshal(sum.Rows[0])
	for _, want := range []string{`"worker_build":"mold111"`, `"needs_update":true`,
		`"last_error":{"step":"show","error":"TypeError","message":"x is not a function","at":` + jsonInt(recent.At) + `}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the row lacks %s: %s", want, b)
		}
	}

	// With someone not receiving as well, the words cover both.
	bob := f.user(t, "bob")
	_ = bob
	if c := run("mnew222"); c.Status != Warn || c.Counts["not_receiving"] != 1 ||
		!strings.HasSuffix(c.Found, "1 person has no device receiving. On 1 device, Skirl's code failed in the last 24 hours.") ||
		!strings.Contains(c.Means, "or get them without all Skirl does there") {
		t.Errorf("both: %+v", c)
	}
	// A browser report's row (bob's) has no worker: "" and false.
	sum, _ = Summarise(ctx, f.st, f.ws, "mnew222")
	for _, r := range sum.Rows {
		if r.User == "bob" {
			if b, _ := json.Marshal(r); !strings.Contains(string(b), `"worker_build":"","needs_update":false`) || strings.Contains(string(b), "last_error") {
				t.Errorf("bob's row: %s", b)
			}
		}
	}
}

func jsonInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
