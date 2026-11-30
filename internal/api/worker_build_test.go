// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
)

// adminRow is a device's line in GET /api/v1/admin/devices.
func adminRow(t *testing.T, hs *harness, admin map[string]string, id string) map[string]any {
	t.Helper()
	for _, r := range decode(t, hs.api(http.MethodGet, "/api/v1/admin/devices", "", admin).Body.Bytes())["rows"].([]any) {
		if row := r.(map[string]any); fmt.Sprint(row["device_id"]) == id {
			return row
		}
	}
	t.Fatalf("device %s is not in the admin's list", id)
	return nil
}

// docs/specs/T5.md, section 2: a device that was sent a push and whose
// worker has not named the server's build (another build, or none: an
// older worker, or receipts that never come back) needs to open Skirl once
// to update. The server's build is in GET /api/v1/push/key for any page,
// and every device answer says whether the device is behind.
func TestNeedsUpdate(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake), withWorkerBuild("mnew222"))
	hs.member("ann", auth.NewUser{})
	ann, admin := hs.session("ann"), hs.adminSession()
	if k := decode(t, hs.api(http.MethodGet, "/api/v1/push/key", "", ann).Body.Bytes()); k["worker_build"] != "mnew222" || len(k["public_key"].(string)) != 87 {
		t.Fatalf("push key: %v", k)
	}
	d, _ := hs.register(ann, fake.URL+"/push/ann")
	dev := fmt.Sprint(int64(d["id"].(float64)))
	if d["worker_build"] != "" || d["needs_update"] != false {
		t.Fatalf("a new device: %v", d)
	}
	check := func(what, build string, behind bool) {
		t.Helper()
		if got := ownDevice(t, hs, ann, dev); got["worker_build"] != build || got["needs_update"] != behind {
			t.Errorf("%s, Settings: %v", what, got)
		}
		if got := adminRow(t, hs, admin, dev); got["worker_build"] != build || got["needs_update"] != behind {
			t.Errorf("%s, Diagnostics: %v", what, got)
		}
	}
	check("never sent anything", "", false)
	_, tok := sentDelivery(t, hs, dev)
	check("sent, and no build named", "", true)
	post204(t, hs, "/api/v1/receipts/"+tok, "") // a worker from before 1.0.0-test.10
	check("a receipt without a build", "", true)
	_, tok = sentDelivery(t, hs, dev)
	post204(t, hs, "/api/v1/receipts/"+tok, `{"build":"mold111"}`)
	check("an older worker", "mold111", true)
	if again, _ := hs.register(ann, fake.URL+"/push/ann"); again["worker_build"] != "mold111" || again["needs_update"] != true {
		t.Errorf("registering again: %v", again)
	}
	if got := decode(t, hs.api(http.MethodPatch, "/api/v1/devices/"+dev, `{"label":"Phone"}`, ann).Body.Bytes()); got["needs_update"] != true {
		t.Errorf("renaming: %v", got)
	}
	_, tok = sentDelivery(t, hs, dev)
	post204(t, hs, "/api/v1/receipts/"+tok, `{"build":"mnew222"}`)
	check("updated", "mnew222", false)

	// A failed step: on the admin's row, and the devices check warns.
	post204(t, hs, "/api/v1/receipts/"+tok+"/failure", `{"step":"image","error":"TypeError","message":"Failed to fetch"}`)
	if e, _ := adminRow(t, hs, admin, dev)["last_error"].(map[string]any); e["step"] != "image" || e["error"] != "TypeError" || e["at"] != float64(testNow.Unix()) {
		t.Fatalf("the admin's row: %v", adminRow(t, hs, admin, dev))
	}
	run := decode(t, hs.api(http.MethodPost, "/api/v1/admin/diagnostics/run", "", admin).Body.Bytes())
	for _, c := range run["last"].(map[string]any)["checks"].([]any) {
		if c := c.(map[string]any); c["id"] == "devices" && (c["status"] != "warn" || c["counts"].(map[string]any)["handler_errors"] != float64(1)) {
			t.Errorf("the devices check: %v", c)
		}
	}

	// A server that does not know its build (the dev server): nobody is behind.
	dev2 := newHarness(t, withPush(fake))
	dev2.member("bob", auth.NewUser{})
	bob := dev2.session("bob")
	if k := decode(t, dev2.api(http.MethodGet, "/api/v1/push/key", "", bob).Body.Bytes()); k["worker_build"] != "" {
		t.Fatalf("push key without a build: %v", k)
	}
	bd, _ := dev2.register(bob, fake.URL+"/push/bob")
	bdev := fmt.Sprint(int64(bd["id"].(float64)))
	_, btok := sentDelivery(t, dev2, bdev)
	post204(t, dev2, "/api/v1/receipts/"+btok, `{"build":"mold111"}`)
	if got := ownDevice(t, dev2, bob, bdev); got["worker_build"] != "mold111" || got["needs_update"] != false {
		t.Errorf("no server build: %v", got)
	}
}

// A report tells the device's owner's pages and the admins' that its
// deliveries (and with them its device) changed, and logs only the step
// and the error's name, at debug.
func TestHandlerFailureIsAnnounced(t *testing.T) {
	logged := &syncBuffer{}
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake), withLog(slog.New(slog.NewTextHandler(logged, &slog.HandlerOptions{Level: slog.LevelDebug}))))
	hs.member("ann", auth.NewUser{})
	hs.member("bob", auth.NewUser{})
	ann, bob, admin := hs.session("ann"), hs.session("bob"), hs.adminSession()
	d, _ := hs.register(ann, fake.URL+"/push/ann")
	dev := fmt.Sprint(int64(d["id"].(float64)))
	_, tok := sentDelivery(t, hs, dev)
	srv := hs.serve()
	annEvents, bobEvents, adminEvents := hs.openEvents(srv, ann), hs.openEvents(srv, bob), hs.openEvents(srv, admin)
	for _, s := range []*sse{annEvents, bobEvents, adminEvents} {
		s.expect("hello", "{}")
	}

	post204(t, hs, "/api/v1/receipts/"+tok+"/failure", `{"step":"show","error":"TypeError","message":"report-text-not-for-the-log"}`)
	annEvents.expectChange("deliveries")
	adminEvents.expectChange("deliveries")
	bobEvents.noChange("deliveries", 300*time.Millisecond)

	log := logged.String()
	if !strings.Contains(log, `level=DEBUG msg="a device's push handler failed" step=show error=TypeError`) {
		t.Errorf("the log lacks the report:\n%s", log)
	}
	for _, secret := range []string{tok, tok[:6], "report-text-not-for-the-log"} {
		if strings.Contains(log, secret) {
			t.Errorf("the log holds %q:\n%s", secret, log)
		}
	}
}

// syncBuffer is a log destination handlers may write to at once.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The request log names a report's path without its token.
func TestLogPathOfAReport(t *testing.T) {
	for in, want := range map[string]string{
		"/api/v1/receipts/xwzKdrUS-nFx_n9bXpF6og/failure":  "/api/v1/receipts/…/failure",
		"/api/v1/receipts/xwzKdrUS-nFx_n9bXpF6og":          "/api/v1/receipts/…",
		"//api/v1/receipts/xwzKdrUS-nFx_n9bXpF6og/failure": "/api/v1/receipts/…/failure",
		"/api/v1/receipts/xwzKdrUS/nFx_n9bXpF6og/failure":  "/api/v1/receipts/…",
		"/api/v1/receipts/failure":                         "/api/v1/receipts/…",
	} {
		if got := LogPath(in); got != want {
			t.Errorf("LogPath(%q) = %q, want %q", in, got, want)
		}
	}
}
