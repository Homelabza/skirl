// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
)

// docs/specs/T5.md, sections 2 and 3: what a device's service worker
// reports of itself (its build with the receipt, and a step of its push
// handler that failed, beside it), and one delivery for whoever may follow
// it.

// receiptToken is a token as the push carries one: 16 random bytes.
func receiptToken(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// testDelivery sends a test notification to the device and gives its
// delivery a receipt token the test knows (the real one travels only
// inside the encrypted push).
func testDelivery(t *testing.T, hs *harness, sess map[string]string, deviceID string) (int64, string) {
	t.Helper()
	rec := hs.api(http.MethodPost, "/api/v1/devices/"+deviceID+"/test", "", sess)
	if rec.Code != 200 {
		t.Fatalf("test: %d %s", rec.Code, rec.Body)
	}
	id := int64(decode(t, rec.Body.Bytes())["id"].(float64))
	tok := receiptToken(t)
	if err := hs.store.SetReceiptHash(t.Context(), id, push.HashToken(tok)); err != nil {
		t.Fatal(err)
	}
	return id, tok
}

// sentDelivery stores a test notification the push service took, with a
// receipt token the test knows, without sending it (Send a test is 6 a
// minute): the delivery sent, the device sent to.
func sentDelivery(t *testing.T, hs *harness, deviceID string) (int64, string) {
	t.Helper()
	dev, err := strconv.ParseInt(deviceID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	tok := receiptToken(t)
	row := &store.Delivery{DeviceID: dev, Status: store.DeliveryQueued, ReceiptHash: push.HashToken(tok), CreatedAt: testNow.Unix()}
	if err := hs.store.CreateDeliveries(t.Context(), []*store.Delivery{row}); err != nil {
		t.Fatal(err)
	}
	row.Attempts = 1
	if err := hs.store.DeliverySent(t.Context(), row, testNow.Unix()); err != nil {
		t.Fatal(err)
	}
	return row.ID, tok
}

// logRow is the delivery log's line for a delivery.
func logRow(t *testing.T, hs *harness, admin map[string]string, id int64) map[string]any {
	t.Helper()
	for _, r := range decode(t, hs.api(http.MethodGet, "/api/v1/admin/deliveries", "", admin).Body.Bytes())["rows"].([]any) {
		if row := r.(map[string]any); row["id"] == float64(id) {
			return row
		}
	}
	t.Fatalf("delivery %d is not in the log", id)
	return nil
}

// ownDevice is the caller's device as GET /api/v1/devices lists it.
func ownDevice(t *testing.T, hs *harness, sess map[string]string, id string) map[string]any {
	t.Helper()
	for _, d := range decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", sess).Body.String()) {
		if fmt.Sprint(int64(d["id"].(float64))) == id {
			return d
		}
	}
	t.Fatalf("device %s is not listed", id)
	return nil
}

func post204(t *testing.T, hs *harness, path, body string) {
	t.Helper()
	if rec := hs.api(http.MethodPost, path, body, nil); rec.Code != 204 || rec.Body.Len() != 0 {
		t.Fatalf("POST %.40s %.60s: %d %s, want 204 and nothing", path, body, rec.Code, rec.Body)
	}
}

// The receipt may say which build of the worker sent it; whatever its body,
// it counts.
func TestReceiptRecordsTheWorkerBuild(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	hs.member("ann", auth.NewUser{})
	ann, admin := hs.session("ann"), hs.adminSession()
	d, _ := hs.register(ann, fake.URL+"/push/ann")
	dev := fmt.Sprint(int64(d["id"].(float64)))
	if got := ownDevice(t, hs, ann, dev); got["worker_build"] != "" || got["needs_update"] != false || got["last_error"] != nil {
		t.Fatalf("a device no worker has reported for: %v", got)
	}

	id, tok := sentDelivery(t, hs, dev)
	post204(t, hs, "/api/v1/receipts/"+tok, `{"build":"mabc123"}`)
	if row := logRow(t, hs, admin, id); row["status"] != "received" {
		t.Fatalf("after a receipt with a build: %v", row)
	}
	if got := ownDevice(t, hs, ann, dev); got["worker_build"] != "mabc123" || got["state"] != "receiving" {
		t.Fatalf("the build was not recorded: %v", got)
	}

	// No body, an empty one, one that is not JSON, a build of the wrong
	// kind or with characters a build never has, a body over 1 KiB: each
	// still counts as the receipt, and the build stays what it was.
	for _, body := range []string{"", "{}", "not json", `{"build":5}`, `{"build":"<b>x</b>"}`, `{"build":""}`,
		`{"build":"` + strings.Repeat("a", 65) + `"}`, `{"build":"mnew999","pad":"` + strings.Repeat("x", 1100) + `"}`} {
		id, tok := sentDelivery(t, hs, dev)
		post204(t, hs, "/api/v1/receipts/"+tok, body)
		if row := logRow(t, hs, admin, id); row["status"] != "received" {
			t.Errorf("body %.30q: the receipt did not count: %v", body, row)
		}
		if got := ownDevice(t, hs, ann, dev); got["worker_build"] != "mabc123" {
			t.Errorf("body %.30q changed the build: %v", body, got["worker_build"])
		}
	}

	// An unknown token: the same 204, and nothing is stored.
	post204(t, hs, "/api/v1/receipts/"+receiptToken(t), `{"build":"mother1"}`)
	post204(t, hs, "/api/v1/receipts/short", `{"build":"mother1"}`)
	if got := ownDevice(t, hs, ann, dev); got["worker_build"] != "mabc123" {
		t.Fatalf("an unknown token changed the build: %v", got)
	}
}

// A step of the worker's push handler that failed is kept on the delivery
// and on the device, in plain parts, cut to size.
func TestHandlerFailureIsKept(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	annU, _ := hs.member("ann", auth.NewUser{})
	ann, admin := hs.session("ann"), hs.adminSession()
	d, _ := hs.register(ann, fake.URL+"/push/ann")
	dev := fmt.Sprint(int64(d["id"].(float64)))
	at := float64(testNow.Unix())

	id, tok := sentDelivery(t, hs, dev)
	post204(t, hs, "/api/v1/receipts/"+tok+"/failure", `{"build":"mabc123","step":"badge","error":"TypeError","message":"setAppBadge is not a function"}`)
	want := map[string]any{"step": "badge", "error": "TypeError", "message": "setAppBadge is not a function", "at": at}
	if row := logRow(t, hs, admin, id); fmt.Sprint(row["handler"]) != fmt.Sprint(want) || row["status"] != "sent" {
		t.Fatalf("the delivery log's line: %v", row)
	}
	got := ownDevice(t, hs, ann, dev)
	if fmt.Sprint(got["last_error"]) != fmt.Sprint(want) || got["worker_build"] != "mabc123" {
		t.Fatalf("the device: %v", got)
	}
	if one := decode(t, hs.api(http.MethodGet, "/api/v1/deliveries/"+strconv.FormatInt(id, 10), "", ann).Body.Bytes()); fmt.Sprint(one["handler"]) != fmt.Sprint(want) {
		t.Fatalf("GET /deliveries/%d: %v", id, one)
	}

	// A message's deliveries show it too; the newest report is kept.
	hs.publish("ops", "first", nil)
	topic := mustTopic(t, hs, "ops")
	if err := hs.store.SetGrant(t.Context(), topic.ID, annU.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	m := hs.publish("ops", "pushed", nil)
	ds := waitDeliveries(t, hs, ann, m["id"].(string), func(ds []map[string]any) bool { return len(ds) == 1 && ds[0]["status"] == "sent" })
	if ds[0]["handler"] != nil {
		t.Fatalf("a delivery nothing was reported for: %v", ds[0])
	}
	mid := int64(ds[0]["id"].(float64))
	mtok := receiptToken(t)
	if err := hs.store.SetReceiptHash(t.Context(), mid, push.HashToken(mtok)); err != nil {
		t.Fatal(err)
	}
	post204(t, hs, "/api/v1/receipts/"+mtok+"/failure", `{"step":"actions","error":"ReferenceError","message":"Notification is not defined"}`)
	post204(t, hs, "/api/v1/receipts/"+mtok+"/failure", `{"step":"show","error":"TypeError","message":"second"}`)
	ds = deliveries(t, hs, ann, m["id"].(string))
	if h, _ := ds[0]["handler"].(map[string]any); h["step"] != "show" || h["message"] != "second" {
		t.Fatalf("the message's delivery: %v", ds[0])
	}
	if got := ownDevice(t, hs, ann, dev); got["last_error"].(map[string]any)["step"] != "show" || got["worker_build"] != "mabc123" {
		t.Fatalf("the device after a report without a build: %v", got)
	}

	// The message: one line of at most 200 characters. The error's name:
	// letters only, at most 40, else Error.
	long := "line one\nline\ttwo\r\n" + strings.Repeat("é", 300)
	for _, c := range []struct{ name, message, wantName, wantMessage string }{
		{"Type Error!", long, "Error", "line one line two " + strings.Repeat("é", 182)},
		{strings.Repeat("E", 41), "x", "Error", "x"},
		{strings.Repeat("E", 40), "  spaced  ", strings.Repeat("E", 40), "spaced"},
		{"", "", "Error", ""},
	} {
		body := fmt.Sprintf(`{"step":"show","error":%q,"message":%q}`, c.name, c.message)
		post204(t, hs, "/api/v1/receipts/"+tok+"/failure", body)
		h := logRow(t, hs, admin, id)["handler"].(map[string]any)
		if h["error"] != c.wantName || h["message"] != c.wantMessage {
			t.Errorf("%q, %.20q: kept %q, %q", c.name, c.message, h["error"], h["message"])
		}
	}

	// Refused without a word: a step that is not one, a body that is not
	// JSON or is over 2 KiB, an unknown or malformed token.
	before := fmt.Sprint(logRow(t, hs, admin, id)["handler"], ownDevice(t, hs, ann, dev)["last_error"])
	exact := `{"step":"click","error":"Error","message":"` + strings.Repeat("m", 2048-len(`{"step":"click","error":"Error","message":""}`)) + `"}`
	for _, c := range []struct{ token, body string }{
		{tok, `{"step":"explode","error":"TypeError","message":"x"}`},
		{tok, `{"step":"","error":"TypeError"}`},
		{tok, `not json`},
		{tok, ""},
		{tok, exact[:len(exact)-2] + `m"}`}, // 2 KiB and one byte
		{receiptToken(t), `{"step":"show","error":"TypeError","message":"unknown"}`},
		{"short", `{"step":"show","error":"TypeError","message":"malformed"}`},
	} {
		post204(t, hs, "/api/v1/receipts/"+c.token+"/failure", c.body)
	}
	if after := fmt.Sprint(logRow(t, hs, admin, id)["handler"], ownDevice(t, hs, ann, dev)["last_error"]); after != before {
		t.Fatalf("a refused report was kept:\nbefore %s\nafter  %s", before, after)
	}
	// Exactly 2 KiB is taken.
	if len(exact) != 2048 {
		t.Fatalf("the 2 KiB body is %d bytes", len(exact))
	}
	post204(t, hs, "/api/v1/receipts/"+tok+"/failure", exact)
	if h := logRow(t, hs, admin, id)["handler"].(map[string]any); h["step"] != "click" || len([]rune(h["message"].(string))) != 200 {
		t.Fatalf("the 2 KiB report: %v", h)
	}
	// A report is not a receipt; the receipt may come after it (the worker
	// sends both at once), and twice: the report stays.
	if row := logRow(t, hs, admin, id); row["status"] != "sent" {
		t.Fatalf("a report changed the status: %v", row)
	}
	post204(t, hs, "/api/v1/receipts/"+tok, `{"build":"mabc123"}`)
	post204(t, hs, "/api/v1/receipts/"+tok, `{"build":"mabc123"}`)
	if row := logRow(t, hs, admin, id); row["status"] != "received" || row["handler"].(map[string]any)["step"] != "click" {
		t.Fatalf("the receipt after the report: %v", row)
	}
	// As the receipt, a cross-site browser POST is refused.
	assertError(t, hs.api(http.MethodPost, "/api/v1/receipts/"+tok+"/failure", `{"step":"show"}`, map[string]string{"Sec-Fetch-Site": "cross-site"}), 403, 40390)
}

// The report has the receipt's request limit: they count together.
func TestHandlerFailureIsRateLimited(t *testing.T) {
	cfg := noLimits()
	cfg.Disabled = false
	cfg.Anonymous.RequestBurst, cfg.Anonymous.RequestEvery = 3, time.Hour
	hs := newHarness(t, withPush(newFakePush(t)), withLimits(cfg))
	tok := receiptToken(t)
	post204(t, hs, "/api/v1/receipts/"+tok+"/failure", `{"step":"show","error":"TypeError"}`)
	post204(t, hs, "/api/v1/receipts/"+tok, `{"build":"mabc123"}`)
	post204(t, hs, "/api/v1/receipts/"+tok+"/failure", `{"step":"show","error":"TypeError"}`)
	assertError(t, hs.api(http.MethodPost, "/api/v1/receipts/"+tok+"/failure", `{"step":"show","error":"TypeError"}`, nil), 429, 42901)
	assertError(t, hs.api(http.MethodPost, "/api/v1/receipts/"+tok, "", nil), 429, 42901)
}

// GET /api/v1/deliveries/{id}: for the device's owner and admins; anyone
// else gets the same 404 as an id that does not exist.
func TestGetOneDelivery(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	hs.member("ann", auth.NewUser{})
	_, bobTok := hs.member("bob", auth.NewUser{})
	ann, bob, admin := hs.session("ann"), hs.session("bob"), hs.adminSession()
	d, _ := hs.register(ann, fake.URL+"/push/ann")
	dev := fmt.Sprint(int64(d["id"].(float64)))
	id, tok := testDelivery(t, hs, ann, dev)
	path := "/api/v1/deliveries/" + strconv.FormatInt(id, 10)

	for name, sess := range map[string]map[string]string{"owner": ann, "admin": admin} {
		rec := hs.api(http.MethodGet, path, "", sess)
		got := decode(t, rec.Body.Bytes())
		if rec.Code != 200 || got["id"] != float64(id) || got["status"] != "sent" || got["device_id"] != d["id"] ||
			got["device_label"] != "Chrome on Mac" || got["handler"] != nil || strings.Contains(rec.Body.String(), "receipt") {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	post204(t, hs, "/api/v1/receipts/"+tok, "")
	if got := decode(t, hs.api(http.MethodGet, path, "", ann).Body.Bytes()); got["status"] != "received" || got["received_at"] != float64(testNow.Unix()) {
		t.Fatalf("after the receipt: %v", got)
	}

	assertError(t, hs.api(http.MethodGet, path, "", bob), 404, 40490)
	assertError(t, hs.api(http.MethodGet, "/api/v1/deliveries/"+strconv.FormatInt(id+1000, 10), "", ann), 404, 40490)
	assertError(t, hs.api(http.MethodGet, "/api/v1/deliveries/x", "", ann), 404, 40490)
	assertError(t, hs.api(http.MethodGet, "/api/v1/deliveries/0", "", admin), 404, 40490)
	assertError(t, hs.api(http.MethodGet, path, "", bearer(bobTok)), 403, 40301)
	assertError(t, hs.api(http.MethodGet, path, "", nil), 401, 40101)
}
