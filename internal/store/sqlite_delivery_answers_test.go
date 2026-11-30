// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"testing"
)

const upgradeAnswer = "invalid urgency header defined. Valid options are: high, normal and low."

// Migration 0035 (T6): a refused delivery keeps what the push service said.
func fillDeliveryAnswers(t *testing.T, db *sql.DB, _ *upgradeData) {
	execAll(t, db, `INSERT OR IGNORE INTO delivery_answers (delivery_id, answer)
		SELECT id, '`+upgradeAnswer+`' FROM deliveries ORDER BY id LIMIT 1`)
}

func checkDeliveryAnswers(t *testing.T, s *SQLite, _ *upgradeData) {
	var id int64
	if err := s.reader.QueryRow(`SELECT delivery_id FROM delivery_answers ORDER BY delivery_id LIMIT 1`).Scan(&id); err != nil {
		t.Fatalf("no answer kept: %v", err)
	}
	d, err := s.DeliveryByID(context.Background(), id)
	if err != nil || d.Answer != upgradeAnswer {
		t.Errorf("delivery %d: answer %q, %v", id, d.Answer, err)
	}
}

// An answer is kept for a delivery that exists, replaced by a newer one,
// shown with its delivery, gone with it, and nothing for a gone delivery.
func TestDeliveryAnswer(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	d := f.device(t, f.u, "https://fcm.googleapis.com/fcm/send/answer")
	m := f.add(t, f.t1, "m1", "", "x", 0)
	del := &Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "h-answer", CreatedAt: 30}
	if err := f.s.CreateDeliveries(ctx, []*Delivery{del}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"first", upgradeAnswer} {
		if err := f.s.DeliveryAnswer(ctx, del.ID, a); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := f.s.DeliveryByID(ctx, del.ID); err != nil || got.Answer != upgradeAnswer {
		t.Fatalf("%q %v", got.Answer, err)
	}
	if vs, err := f.s.DeliveriesForMessage(ctx, f.u.ID, m.Seq); err != nil || len(vs) != 1 || vs[0].Answer != upgradeAnswer {
		t.Fatalf("the message's deliveries: %+v %v", vs, err)
	}
	if err := f.s.DeliveryAnswer(ctx, del.ID+1000, "x"); err != nil {
		t.Errorf("a gone delivery: %v", err)
	}
	if err := f.s.DeleteDevice(ctx, f.ws, f.u.ID, d.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = f.s.reader.QueryRow(`SELECT count(*) FROM delivery_answers`).Scan(&n)
	if n != 0 {
		t.Errorf("%d answers left with their delivery gone", n)
	}
}
