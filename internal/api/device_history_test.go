// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
)

// SEC3 A2: signing out and in again keeps a device's history, and DEV1
// still holds in between; SEC3 DEV3: the routes that move a device to a
// replaced push key's successor.

// confirmDelivery stores a sent delivery to the device with a token this
// test knows (in real use it is only inside the encrypted push) and posts
// its receipt naming build.
func confirmDelivery(t *testing.T, hs *harness, deviceID int64, tok, build string) {
	t.Helper()
	row := &store.Delivery{DeviceID: deviceID, Status: store.DeliverySent, ReceiptHash: push.HashToken(tok), CreatedAt: testNow.Unix()}
	if err := hs.store.CreateDeliveries(t.Context(), []*store.Delivery{row}); err != nil {
		t.Fatal(err)
	}
	if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+tok, `{"build":"`+build+`"}`, nil); rec.Code != 204 {
		t.Fatalf("receipt: %d", rec.Code)
	}
}

func signOut(t *testing.T, hs *harness, sess map[string]string) {
	t.Helper()
	h := map[string]string{"Sec-Fetch-Site": "same-origin"}
	for k, v := range sess {
		h[k] = v
	}
	if rec := hs.api(http.MethodPost, "/api/v1/auth/logout", "", h); rec.Code != 204 {
		t.Fatalf("sign out: %d %s", rec.Code, rec.Body)
	}
}

func TestDeviceKeepsItsHistoryWhenSignedInAgain(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	ann, _ := hs.member("ann", auth.NewUser{})
	hs.publish("ops", "first", nil)
	if err := hs.store.SetGrant(t.Context(), mustTopic(t, hs, "ops").ID, ann.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	ep := fake.URL + "/push/ann-mac"
	p, a := subKeys(t)
	annS := hs.session("ann")
	d, code := hs.registerSub(annS, ep, p, a, `"build":"build-12"`)
	if code != 201 {
		t.Fatalf("register: %d %v", code, d)
	}
	id := int64(d["id"].(float64))
	confirmDelivery(t, hs, id, "AAAAAAAAAAAAAAAAAAAAAQ", "build-12")

	// Signed out: the device is gone, and gets nothing (DEV1).
	signOut(t, hs, annS)
	before := fake.count()
	hs.publish("ops", "while signed out", map[string]string{"Priority": "5"})
	if pushedWithin(fake, before, time.Second) {
		t.Fatal("pushed to a signed-out browser")
	}

	// Signed in again, the same browser registers again: the same device.
	annS = hs.session("ann")
	back, code := hs.registerSub(annS, ep, p, a, `"build":"build-12"`)
	if code != 201 {
		t.Fatalf("again: %d %v", code, back)
	}
	if back["state"] != "receiving" || back["last_received_at"] == nil || back["worker_build"] != "build-12" || back["attention"] != nil ||
		back["label"] != "Chrome on Mac" || back["session"] != "this" {
		t.Fatalf("back after signing in again: %v", back)
	}
	if fmt.Sprint(back["history"]) == "[]" || fmt.Sprint(back["history"]) == "<nil>" {
		t.Fatalf("no history: %v", back)
	}
	before = fake.count()
	hs.publish("ops", "signed in again", map[string]string{"Priority": "5"})
	if !pushedWithin(fake, before, 3*time.Second) {
		t.Fatal("no push after signing in again")
	}

	// The admin's list says the same.
	sum := decode(t, hs.api(http.MethodGet, "/api/v1/admin/devices", "", hs.adminSession()).Body.Bytes())
	for _, r := range sum["rows"].([]any) {
		row := r.(map[string]any)
		if row["user"] == "ann" && row["state"] != "receiving" {
			t.Fatalf("admin's row: %v", row)
		}
	}

	// Another person on the same browser: a device of their own, with
	// nothing of ann's.
	signOut(t, hs, annS)
	hs.member("bob", auth.NewUser{})
	theirs, code := hs.registerSub(hs.session("bob"), ep, p, a, "")
	if code != 201 || theirs["state"] != "waiting" || theirs["last_received_at"] != nil || theirs["worker_build"] != "" || theirs["history"] != nil {
		t.Fatalf("bob's device: %d %v", code, theirs)
	}
}

// A build the page reports that is not the one that confirmed last asks
// for a test; a registration says nothing else of the sort.
func TestDeviceAsksForATestWhenItsBuildChanged(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	ep := fake.URL + "/push/ann"
	p, a := subKeys(t)
	d, _ := hs.registerSub(annS, ep, p, a, `"build":"build-12"`)
	confirmDelivery(t, hs, int64(d["id"].(float64)), "AAAAAAAAAAAAAAAAAAAAAQ", "build-12")
	again, _ := hs.registerSub(annS, ep, p, a, `"build":"build-12"`)
	if again["attention"] != nil {
		t.Fatalf("the same build: %v", again)
	}
	again, _ = hs.registerSub(annS, ep, p, a, `"build":"build-13"`)
	if again["attention"] != store.AttentionBuild {
		t.Fatalf("a new build: %v", again)
	}
}

func TestRotatePushKeyRoutes(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	key := decode(t, hs.api(http.MethodGet, "/api/v1/push/key", "", annS).Body.Bytes())["public_key"].(string)
	p, a := subKeys(t)
	d, _ := hs.registerSub(annS, fake.URL+"/push/ann", p, a, `"server_key":"`+key+`"`)
	id := int64(d["id"].(float64))
	tok := "AAAAAAAAAAAAAAAAAAAAAQ"
	confirmDelivery(t, hs, id, tok, "b1")

	// Only an admin replaces the pair.
	assertError(t, hs.api(http.MethodPost, "/api/v1/admin/push/rotate-key", "", annS), 403, 40301)
	rec := hs.api(http.MethodPost, "/api/v1/admin/push/rotate-key", "", hs.adminSession())
	if rec.Code != 200 {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body)
	}
	rot := decode(t, rec.Body.Bytes())
	if rot["moving"] != float64(1) || rot["public_key"] == key {
		t.Fatalf("rotate: %v", rot)
	}
	newKey := rot["public_key"].(string)
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", annS).Body.String())
	if list[0]["moving"] != true {
		t.Fatalf("the device does not say it moves: %v", list[0])
	}

	// A page still holding a subscription made with a key the server does
	// not know is told to subscribe again.
	assertError(t, hs.api(http.MethodPost, local+"/api/v1/devices",
		fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q},"server_key":"BNotAKeyOfThisServer"}`, fake.URL+"/push/other", p, a),
		map[string]string{"Origin": local, "Cookie": annS["Cookie"]}), 409, 40985)

	// The worker, with the token of a push sent to it: the key, then the move.
	assertError(t, hs.api(http.MethodPost, "/api/v1/receipts/AAAAAAAAAAAAAAAAAAAAAg/key", "", nil), 404, 40475)
	got := decode(t, hs.api(http.MethodPost, "/api/v1/receipts/"+tok+"/key", "", nil).Body.Bytes())
	if got["public_key"] != newKey {
		t.Fatalf("key for the worker: %v", got)
	}
	p2, a2 := subKeys(t)
	assertError(t, hs.api(http.MethodPost, "/api/v1/receipts/"+tok+"/move",
		fmt.Sprintf(`{"endpoint":"https://127.0.0.1/x","keys":{"p256dh":%q,"auth":%q}}`, p2, a2), nil), 400, 40080)
	if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+tok+"/move",
		fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q}}`, fake.URL+"/push/ann-new", p2, a2), nil); rec.Code != 204 {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	list = decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", annS).Body.String())
	if len(list) != 1 || int64(list[0]["id"].(float64)) != id || list[0]["moving"] != nil || list[0]["state"] != "receiving" ||
		list[0]["endpoint_hash"] != endpointHash(fake.URL+"/push/ann-new") {
		t.Fatalf("after moving: %v", list)
	}
	// Moved: the token moves nothing more.
	assertError(t, hs.api(http.MethodPost, "/api/v1/receipts/"+tok+"/key", "", nil), 404, 40475)
}
