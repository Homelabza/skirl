// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"testing"

	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// RC7: the worker reports that the person closed a repeats group's
// notification (POST /api/v1/receipts/{token}/closed, native_receipts.go).
// As RC6 treats receipts: the first report on a delivery of a group's
// message is not counted against the request limit; a report sent again,
// one for a message in no group and a made-up or malformed token are,
// and every token gets the same answer.

// groupDelivery stores a message of the topic, and a sent delivery of it
// to the device with a receipt token the test knows. The store puts it in
// a group when the topic groups repeats, and in none when it does not.
func groupDelivery(t *testing.T, hs *harness, topic store.Topic, deviceID int64) (int64, string) {
	t.Helper()
	ctx := t.Context()
	m := &store.Message{ID: receiptToken(t)[:12], WorkspaceID: hs.ws, TopicID: topic.ID, Topic: topic.Name, Time: testNow.Unix(),
		Expires: testNow.Unix() + 86400, Title: "Disk full", Body: "x"}
	if err := hs.store.InsertMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	if (m.Group != nil) != topic.Grouping.Repeats {
		t.Fatalf("topic %s (grouping %+v): the store grouped the message as %+v", topic.Name, topic.Grouping, m.Group)
	}
	tok := receiptToken(t)
	row := &store.Delivery{MessageSeq: m.Seq, DeviceID: deviceID, Status: store.DeliveryQueued, ReceiptHash: push.HashToken(tok), CreatedAt: testNow.Unix()}
	if err := hs.store.CreateDeliveries(ctx, []*store.Delivery{row}); err != nil {
		t.Fatal(err)
	}
	row.Attempts = 1
	if err := hs.store.DeliverySent(ctx, row, testNow.Unix()); err != nil {
		t.Fatal(err)
	}
	return row.ID, tok
}

func TestClosedReports(t *testing.T) {
	cfg := ratelimit.DefaultConfig()
	hs := newHarness(t, withPush(newFakePush(t)), withLimits(cfg))
	admin := hs.adminSession() // the address's first request
	d, code := hs.register(admin, "https://fcm.googleapis.com/fcm/send/rc7-closed")
	if code != 201 {
		t.Fatalf("device: %d", code)
	}
	device := int64(d["id"].(float64))
	topic, _, err := hs.store.CreateTopic(t.Context(), store.Topic{WorkspaceID: hs.ws, Name: "closedreports", CreatedAt: 1,
		Grouping: store.Grouping{Repeats: true, QuietMinutes: store.DefaultGroupQuiet}}, hs.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	// A topic that does not group: its messages are in no group.
	plainTopic, _, err := hs.store.CreateTopic(t.Context(), store.Topic{WorkspaceID: hs.ws, Name: "closedplain", CreatedAt: 1,
		Grouping: store.Grouping{Repeats: false, QuietMinutes: store.DefaultGroupQuiet}}, hs.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	var owed []string
	var ids []int64
	for range 64 {
		id, tok := groupDelivery(t, hs, topic, device)
		owed, ids = append(owed, tok), append(ids, id)
	}
	_, plain := groupDelivery(t, hs, plainTopic, device) // a message in no group

	// Every report on a group's delivery is kept, and none is counted.
	for i, tok := range owed[:62] {
		if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+tok+"/closed", "", nil); rec.Code != 204 {
			t.Fatalf("report %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	for _, id := range ids[:62] {
		if l, err := hs.store.DeliveryByID(t.Context(), id); err != nil || l.ClosedAt == 0 || l.Status != store.DeliverySent {
			t.Fatalf("delivery %d: %+v, %v", id, l, err)
		}
	}
	// Made-up, malformed, repeated tokens and a message in no group: the
	// same answer, from the address's 59 left.
	for i := range 59 {
		path := "/api/v1/receipts/" + receiptToken(t) + "/closed"
		switch i % 4 {
		case 1:
			path = "/api/v1/receipts/not-a-token/closed"
		case 2:
			path = "/api/v1/receipts/" + owed[0] + "/closed" // sent again
		case 3:
			path = "/api/v1/receipts/" + plain + "/closed"
		}
		if rec := hs.api(http.MethodPost, path, `{"build":"x"}`, nil); rec.Code != 204 {
			t.Fatalf("request %d (%s): %d, want 204 within the address's 60", i+1, path, rec.Code)
		}
	}
	for _, path := range []string{
		"/api/v1/receipts/" + receiptToken(t) + "/closed",
		"/api/v1/receipts/" + owed[1] + "/closed",
		"/api/v1/receipts/" + plain + "/closed",
	} {
		assertError(t, hs.api(http.MethodPost, path, "", nil), 429, 42901)
	}
	// One Skirl waits for is kept even now.
	if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+owed[62]+"/closed", "", nil); rec.Code != 204 {
		t.Fatalf("an owed report past the limit: %d", rec.Code)
	}
	if l, _ := hs.store.DeliveryByID(t.Context(), ids[62]); l.ClosedAt == 0 {
		t.Fatal("not kept")
	}
	// A report is not a receipt: the delivery stays sent.
	if l, _ := hs.store.DeliveryByID(t.Context(), ids[63]); l.Status != store.DeliverySent || l.ClosedAt != 0 {
		t.Fatalf("an untouched delivery: %+v", l)
	}
}
