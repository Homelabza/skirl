// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
)

// workerRows counts the rows of migration 0017's tables.
func workerRows(t *testing.T, s *SQLite) (devices, deliveries int) {
	t.Helper()
	if err := s.reader.QueryRow(`SELECT (SELECT count(*) FROM device_workers), (SELECT count(*) FROM delivery_handlers)`).
		Scan(&devices, &deliveries); err != nil {
		t.Fatal(err)
	}
	return devices, deliveries
}

// docs/specs/T5.md, section 2: what a worker reports reaches the delivery
// its receipt token was made for and that delivery's device, and every
// list that shows them.
func TestWorkerReports(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	d := f.device(t, f.u, "e1")
	m := f.add(t, f.t1, "m1", "", "x", 5)
	q := &Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: DeliverySent, ReceiptHash: "r1", CreatedAt: 100}
	test := &Delivery{DeviceID: d.ID, Status: DeliverySent, ReceiptHash: "r2", CreatedAt: 100}
	if err := f.s.CreateDeliveries(ctx, []*Delivery{q, test}); err != nil {
		t.Fatal(err)
	}
	if dev, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); dev.WorkerBuild != "" || dev.WorkerSeenAt != 0 || dev.LastError != (WorkerError{}) {
		t.Fatalf("a device nothing was reported for: %+v", dev)
	}

	// An unknown hash: nothing is stored.
	if uid, err := f.s.ReceiveDelivery(ctx, "nope", 110, "b1"); uid != 0 || err != nil {
		t.Fatalf("unknown receipt: %d %v", uid, err)
	}
	if uid, err := f.s.HandlerFailed(ctx, "nope", WorkerError{Step: "show", Error: "TypeError", At: 110}, "b1"); uid != 0 || err != nil {
		t.Fatalf("unknown report: %d %v", uid, err)
	}
	if dw, dh := workerRows(t, f.s); dw != 0 || dh != 0 {
		t.Fatalf("an unknown hash stored %d device and %d delivery rows", dw, dh)
	}

	// A receipt with a build, then one without: the build stays.
	if uid, err := f.s.ReceiveDelivery(ctx, "r1", 120, "b1"); uid != f.u.ID || err != nil {
		t.Fatalf("receipt: %d %v", uid, err)
	}
	if uid, err := f.s.ReceiveDelivery(ctx, "r2", 130, ""); uid != f.u.ID || err != nil {
		t.Fatalf("receipt without a build: %d %v", uid, err)
	}
	if dev, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); dev.WorkerBuild != "b1" || dev.WorkerSeenAt != 120 || dev.State != DeviceReceiving {
		t.Fatalf("after the receipts: %+v", dev)
	}
	// The same receipt again (the worker tries once more) changes nothing:
	// not the time, not the build, not a device's state since. (Since SEC3
	// A2 a later push leaves a device that confirmed one receiving, so the
	// state set here is one the push service gave it: failing.)
	_ = f.s.SetDeviceState(ctx, d.ID, DeviceFailing, "gone")
	if uid, err := f.s.ReceiveDelivery(ctx, "r1", 135, "b9"); uid != 0 || err != nil {
		t.Fatalf("the receipt again: %d %v", uid, err)
	}
	if got, _ := f.s.DeliveryByID(ctx, q.ID); got.ReceivedAt != 120 {
		t.Fatalf("the receipt again moved its time: %+v", got)
	}
	if dev, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID); dev.WorkerBuild != "b1" || dev.State != DeviceFailing || dev.LastReceivedAt != 130 {
		t.Fatalf("the receipt again changed the device: %+v", dev)
	}

	// A failed step: on the delivery and on the device, the newest there,
	// whatever the delivery's status; the status stays.
	e1 := WorkerError{Step: "badge", Error: "TypeError", Message: "no badge here", At: 140}
	e2 := WorkerError{Step: "show", Error: "InvalidStateError", Message: "second", At: 150}
	if uid, err := f.s.HandlerFailed(ctx, "r1", e1, ""); uid != f.u.ID || err != nil {
		t.Fatalf("report: %d %v", uid, err)
	}
	if uid, err := f.s.HandlerFailed(ctx, "r2", e2, "b2"); uid != f.u.ID || err != nil {
		t.Fatalf("report: %d %v", uid, err)
	}
	if got, _ := f.s.DeliveryByID(ctx, q.ID); got.Handler != e1 || got.Status != DeliveryReceived {
		t.Fatalf("the message's delivery: %+v", got)
	}
	if got, _ := f.s.DeliveryByID(ctx, test.ID); got.Handler != e2 {
		t.Fatalf("the test's delivery: %+v", got)
	}
	want := func(where string, dev Device) {
		t.Helper()
		if dev.WorkerBuild != "b2" || dev.WorkerSeenAt != 150 || dev.LastError != e2 {
			t.Errorf("%s: %+v", where, dev)
		}
	}
	dev, _ := f.s.DeviceByID(ctx, f.ws, f.u.ID, d.ID)
	want("DeviceByID", dev)
	list, _ := f.s.ListDevices(ctx, f.ws, f.u.ID)
	want("ListDevices", list[0])
	all, _ := f.s.AllDevices(ctx, f.ws)
	want("AllDevices", all[0].Device)
	inWS, _ := f.s.DeviceInWorkspace(ctx, f.ws, d.ID)
	want("DeviceInWorkspace", inWS)

	if vs, err := f.s.DeliveriesForMessage(ctx, f.u.ID, m.Seq); err != nil || len(vs) != 1 || vs[0].Handler != e1 || vs[0].UserID != f.u.ID {
		t.Fatalf("DeliveriesForMessage: %+v %v", vs, err)
	}
	if rows, err := f.s.DeliveryLog(ctx, f.ws, DeliveryFilter{}); err != nil || len(rows) != 2 || rows[0].Handler != e2 || rows[1].Handler != e1 {
		t.Fatalf("DeliveryLog: %+v %v", rows, err)
	}
	v, err := f.s.DeliveryInWorkspace(ctx, f.ws, test.ID)
	if err != nil || v.Handler != e2 || v.UserID != f.u.ID || v.DeviceLabel != "Chrome on Mac" || v.DevicePlatform != "macOS" || v.Status != DeliveryReceived {
		t.Fatalf("DeliveryInWorkspace: %+v %v", v, err)
	}
	for _, c := range []struct{ ws, id int64 }{{f.ws + 1, test.ID}, {f.ws, test.ID + 100}} {
		if _, err := f.s.DeliveryInWorkspace(ctx, c.ws, c.id); !errors.Is(err, ErrNotFound) {
			t.Errorf("workspace %d, delivery %d: %v", c.ws, c.id, err)
		}
	}

	// The same browser registering again keeps what its worker reported.
	again := &Device{WorkspaceID: f.ws, UserID: f.u.ID, Label: "Again", Origin: d.Origin, Endpoint: d.Endpoint, P256dh: "p2", Auth: "a2", CreatedAt: 160, LastSeenAt: 160}
	if _, err := f.s.RegisterDevice(ctx, again, 20); err != nil {
		t.Fatal(err)
	}
	want("RegisterDevice again", *again)

	// The rows go with the delivery and with the device.
	if _, err := f.s.DeleteTestDeliveries(ctx, 200); err != nil {
		t.Fatal(err)
	}
	if dw, dh := workerRows(t, f.s); dw != 1 || dh != 1 {
		t.Fatalf("after the test's delivery went: %d device and %d delivery rows", dw, dh)
	}
	if err := f.s.DeleteDevice(ctx, f.ws, f.u.ID, d.ID); err != nil {
		t.Fatal(err)
	}
	if dw, dh := workerRows(t, f.s); dw != 0 || dh != 0 {
		t.Fatalf("after the device went: %d device and %d delivery rows", dw, dh)
	}
}

func TestNeedsUpdate(t *testing.T) {
	for _, c := range []struct {
		worker, server string
		sent           int64
		want           bool
	}{
		{"", "", 10, false},           // the server's build unknown (dev mode, a test)
		{"mabc1", "", 10, false},      // the same
		{"", "mabc1", 0, false},       // never sent anything: nothing to go by
		{"mabc2", "mabc1", 0, false},  // the same (a device moved to another sign-in starts again)
		{"mabc1", "mabc1", 10, false}, // the server's build
		{"mabc2", "mabc1", 10, true},  // another build
		{"", "mabc1", 10, true},       // sent something and never named a build: older, or no receipt comes back
	} {
		if got := (Device{WorkerBuild: c.worker, LastSentAt: c.sent}).NeedsUpdate(c.server); got != c.want {
			t.Errorf("worker %q, server %q, last sent %d: %v", c.worker, c.server, c.sent, got)
		}
	}
}

// Fill and check 17 (sqlite_upgrade_test.go): fill 4's device reported its
// worker's build and a failed step, of fill 4's delivery.
func fillWorkerReports(t *testing.T, db *sql.DB, d *upgradeData) {
	var delivery int64
	if err := db.QueryRow(`SELECT id FROM deliveries WHERE device_id = $1 AND message_seq = $2`, d.device, d.seq["upgrademsg01"]).Scan(&delivery); err != nil {
		t.Fatal(err)
	}
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO device_workers (device_id, worker_build, worker_seen_at, last_error_step, last_error, last_error_message, last_error_at)
			VALUES (%d, 'mfill17', %d, 'badge', 'TypeError', 'setAppBadge is not a function', %d)`, d.device, d.now, d.now),
		fmt.Sprintf(`INSERT INTO delivery_handlers (delivery_id, handler_step, handler_error, handler_message, handler_at)
			VALUES (%d, 'badge', 'TypeError', 'setAppBadge is not a function', %d)`, delivery, d.now))
}

func checkWorkerReports(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	e := WorkerError{Step: "badge", Error: "TypeError", Message: "setAppBadge is not a function", At: d.now}
	if dev, err := s.DeviceByID(ctx, d.ws, d.ann, d.device); err != nil || dev.WorkerBuild != "mfill17" || dev.WorkerSeenAt != d.now || dev.LastError != e {
		t.Errorf("the device's worker: %+v %v", dev, err)
	}
	if vs, err := s.DeliveriesForMessage(ctx, d.ann, d.seq["upgrademsg01"]); err != nil || len(vs) != 1 || vs[0].Handler != e {
		t.Errorf("the delivery's report: %+v %v", vs, err)
	}
}

// RC6: what Skirl still waits to hear on a delivery, by its receipt hash:
// its receipt until it is received, a first report until one is kept.
func TestAwaitedReceipt(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	d := f.device(t, f.u, "e1")
	rows := []*Delivery{
		{DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "queued", CreatedAt: 100},
		{DeviceID: d.ID, Status: DeliverySent, ReceiptHash: "sent", CreatedAt: 100},
		{DeviceID: d.ID, Status: DeliveryFailed, ReceiptHash: "failed", CreatedAt: 100},
	}
	if err := f.s.CreateDeliveries(ctx, rows); err != nil {
		t.Fatal(err)
	}
	awaited := func(hash string) [2]bool {
		t.Helper()
		receipt, report, err := f.s.AwaitedReceipt(ctx, hash)
		if err != nil {
			t.Fatal(err)
		}
		return [2]bool{receipt, report}
	}
	for _, h := range []string{"queued", "sent", "failed"} {
		if got := awaited(h); got != [2]bool{true, true} {
			t.Fatalf("%s: receipt and report awaited %v, want both", h, got)
		}
	}
	if got := awaited("nobody's"); got != [2]bool{false, false} {
		t.Fatalf("an unknown hash: %v", got)
	}
	if _, err := f.s.ReceiveDelivery(ctx, "sent", 110, ""); err != nil {
		t.Fatal(err)
	}
	if got := awaited("sent"); got != [2]bool{false, true} {
		t.Fatalf("received: %v, want only a report awaited", got)
	}
	if _, err := f.s.HandlerFailed(ctx, "queued", WorkerError{Step: "show", Error: "TypeError", At: 120}, ""); err != nil {
		t.Fatal(err)
	}
	if got := awaited("queued"); got != [2]bool{true, false} {
		t.Fatalf("reported: %v, want only the receipt awaited", got)
	}
}
