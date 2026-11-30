// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
)

// SEC1 review, area DEV (the device side): which pushes still go to a
// browser after the person's sessions, grants or account are gone, and
// what the public receipt and failure routes accept.

// pushedWithin reports whether the fake push service got another request
// within d.
func pushedWithin(fake *fakePush, before int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if fake.count() > before {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return fake.count() > before
}

// annWithDevice makes ann, a member who may read "ops", with one device
// registered from a session; it returns her user and that session.
func annWithDevice(t *testing.T, hs *harness, fake *fakePush) (store.User, map[string]string) {
	t.Helper()
	ann, _ := hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	hs.publish("ops", "first", nil)
	if err := hs.store.SetGrant(t.Context(), mustTopic(t, hs, "ops").ID, ann.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	if _, code := hs.register(annS, fake.URL+"/push/ann-laptop"); code != 201 {
		t.Fatalf("register: %d", code)
	}
	// The device works: a message is pushed to it.
	before := fake.count()
	hs.publish("ops", "before", map[string]string{"Priority": "5"})
	if !pushedWithin(fake, before, 3*time.Second) {
		t.Fatal("no push to the device while signed in")
	}
	return ann, annS
}

// TestSEC1_DEV1_SignOutEverywhereKeepsPushing
//
// Finding DEV1. Attacker 5/8: whoever holds a browser the person signed in
// on and turned notifications on in (a lost or stolen laptop or phone, a
// shared computer, a kiosk). The person, or an admin for them, uses "Sign
// out everywhere" (or the session expires, or the password is changed
// elsewhere): every session ends, but the device row is the user's, not
// the session's, so the browser keeps getting every new message's title,
// body, topic, priority and buttons as notifications, with no session
// left. An admin has no way to remove another person's device; only the
// person can, from a session of their own.
//
// Passing means: once none of the person's sessions that could have
// registered the device is left, no push carrying message content goes to
// it.
func TestSEC1_DEV1_SignOutEverywhereKeepsPushing(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	ann, annS := annWithDevice(t, hs, fake)

	rec := hs.api(http.MethodPost, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10)+"/sessions/revoke", "", hs.adminSession())
	if rec.Code != http.StatusNoContent {
		t.Fatalf("sign out everywhere: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", annS); rec.Code != http.StatusUnauthorized {
		t.Fatalf("ann's session still works: %d", rec.Code)
	}
	before := fake.count()
	m := hs.publish("ops", "db-01 root password reset to hunter2", map[string]string{"Priority": "5", "Title": "Incident"})
	if pushedWithin(fake, before, 2*time.Second) {
		fake.mu.Lock()
		paths := fake.paths[before:]
		fake.mu.Unlock()
		t.Errorf("message %s was pushed to %v after every session of ann's was ended (Sign out everywhere)", m["id"], paths)
	}
}

// TestSEC1_DEV0_RemovedOrRevokedGetsNoPush is coverage, not a finding: a
// deleted person, a disabled person and a revoked grant get no push (it
// passes today).
func TestSEC1_DEV0_RemovedOrRevokedGetsNoPush(t *testing.T) {
	for _, c := range []struct {
		name string
		cut  func(t *testing.T, hs *harness, ann store.User)
	}{
		{"deleted", func(t *testing.T, hs *harness, ann store.User) {
			if rec := hs.api(http.MethodDelete, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10), "", hs.adminSession()); rec.Code != 204 {
				t.Fatalf("delete: %d %s", rec.Code, rec.Body)
			}
		}},
		{"disabled", func(t *testing.T, hs *harness, ann store.User) {
			if rec := hs.api(http.MethodPatch, "/api/v1/users/"+strconv.FormatInt(ann.ID, 10), `{"disabled":true}`, hs.adminSession()); rec.Code != 200 {
				t.Fatalf("disable: %d %s", rec.Code, rec.Body)
			}
		}},
		{"grant revoked", func(t *testing.T, hs *harness, ann store.User) {
			if rec := hs.api(http.MethodDelete, "/api/v1/topics/ops/access/ann", "", hs.adminSession()); rec.Code != 204 {
				t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fake := newFakePush(t)
			hs := newHarness(t, withPush(fake))
			ann, _ := annWithDevice(t, hs, fake)
			c.cut(t, hs, ann)
			before := fake.count()
			hs.publish("ops", "after", map[string]string{"Priority": "5"})
			if pushedWithin(fake, before, time.Second) {
				t.Errorf("pushed after ann was %s", c.name)
			}
		})
	}

	// An admin subscribed to a private topic without a grant, then made a
	// member: no more pushes from it.
	t.Run("demoted", func(t *testing.T) {
		fake := newFakePush(t)
		hs := newHarness(t, withPush(fake))
		boss, _ := hs.member("boss", auth.NewUser{Role: store.RoleAdmin})
		bossS := hs.session("boss")
		hs.publish("ops", "first", nil)
		if rec := hs.api(http.MethodPut, "/api/v1/topics/ops/subscription", "", bossS); rec.Code/100 != 2 {
			t.Fatalf("subscribe: %d %s", rec.Code, rec.Body)
		}
		if _, code := hs.register(bossS, fake.URL+"/push/boss"); code != 201 {
			t.Fatalf("register: %d", code)
		}
		before := fake.count()
		hs.publish("ops", "as admin", map[string]string{"Priority": "5"})
		if !pushedWithin(fake, before, 3*time.Second) {
			t.Fatal("no push while admin")
		}
		if rec := hs.api(http.MethodPatch, "/api/v1/users/"+strconv.FormatInt(boss.ID, 10), `{"role":"member"}`, hs.adminSession()); rec.Code != 200 {
			t.Fatalf("demote: %d %s", rec.Code, rec.Body)
		}
		before = fake.count()
		hs.publish("ops", "after", map[string]string{"Priority": "5"})
		if pushedWithin(fake, before, time.Second) {
			t.Error("pushed to a demoted admin's device from a topic they may no longer read")
		}
	})
}

// TestSEC1_DEV0_ReceiptRoutes is coverage, not a finding: what a stranger
// and a token holder can do with POST /api/v1/receipts/{token}[/failure].
// It passes today, and logs what a token holder can store.
func TestSEC1_DEV0_ReceiptRoutes(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	_, annS := annWithDevice(t, hs, fake)
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/devices", "", annS).Body.String())
	devID := int64(list[0]["id"].(float64))

	// A delivery with a token this test knows (in real use it is only
	// inside the encrypted push, so only the device and its owner have it).
	tok := "AAAAAAAAAAAAAAAAAAAAAQ" // 22 base64url characters, 16 bytes
	row := &store.Delivery{DeviceID: devID, Status: store.DeliverySent, ReceiptHash: push.HashToken(tok), CreatedAt: testNow.Unix()}
	if err := hs.store.CreateDeliveries(t.Context(), []*store.Delivery{row}); err != nil {
		t.Fatal(err)
	}

	// A stranger's guesses: same 204, nothing changes.
	for _, guess := range []string{"AAAAAAAAAAAAAAAAAAAAAA", "AAAAAAAAAAAAAAAAAAAAAg", strings.Repeat("A", 21), strings.Repeat("A", 300)} {
		if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+guess, "", nil); rec.Code != 204 {
			t.Errorf("guess %q: %d", guess, rec.Code)
		}
	}
	if d, _ := hs.store.DeliveryByID(t.Context(), row.ID); d.Status != store.DeliverySent {
		t.Fatalf("a guess changed the delivery: %s", d.Status)
	}

	// The holder of the token: the failure report is stored, bounded.
	long := strings.Repeat("<img src=x onerror=alert(1)>\u202e𝕏", 40) // markup, a direction override, 4-byte runes
	body := fmt.Sprintf(`{"build":"x","step":"show","error":"TypeError","message":%q}`, long)
	if len(body) > maxFailureBody {
		body = fmt.Sprintf(`{"build":"x","step":"show","error":"TypeError","message":%q}`, long[:1900])
	}
	for i := 0; i < 3; i++ { // one token, reused: each report replaces the last
		if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+tok+"/failure", body, nil); rec.Code != 204 {
			t.Fatalf("failure: %d", rec.Code)
		}
	}
	d, err := hs.store.DeliveryByID(t.Context(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	msg := d.Handler.Message
	t.Logf("stored handler message: %d runes, %d bytes: %q", utf8.RuneCountInString(msg), len(msg), msg)
	if utf8.RuneCountInString(msg) > push.MaxErrorMessage || strings.ContainsRune(msg, '\u202e') || d.Handler.Error != "TypeError" {
		t.Errorf("stored %q / %q", d.Handler.Error, msg)
	}
	// A body over 2 KiB is dropped; an unknown step is dropped.
	big := `{"step":"show","error":"X","message":"` + strings.Repeat("a", 3000) + `"}`
	if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+tok+"/failure", big, nil); rec.Code != 204 {
		t.Fatalf("big: %d", rec.Code)
	}
	if d2, _ := hs.store.DeliveryByID(t.Context(), row.ID); d2.Handler.Error != "TypeError" {
		t.Errorf("a 3 KB report was stored: %q", d2.Handler.Error)
	}
	// The receipt, twice: received once, the second changes nothing.
	for i := 0; i < 2; i++ {
		if rec := hs.api(http.MethodPost, "/api/v1/receipts/"+tok, `{"build":"`+strings.Repeat("b", 2000)+`"}`, nil); rec.Code != 204 {
			t.Fatalf("receipt: %d", rec.Code)
		}
	}
	if d3, _ := hs.store.DeliveryByID(t.Context(), row.ID); d3.Status != store.DeliveryReceived {
		t.Errorf("receipt not recorded: %s", d3.Status)
	}
}
