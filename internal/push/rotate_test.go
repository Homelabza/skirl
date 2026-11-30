// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	webpush "github.com/ergochat/webpush-go/v2"

	"github.com/homelabza/skirl/internal/store"
)

// strictDevice is a device whose push service, as the real ones do, takes
// a push only when it is signed with the key its subscription was made
// with.
func (e *env) strictDevice(madeWith string) (store.Device, *subscription) {
	e.t.Helper()
	d, sub := e.device(e.user)
	old := strings.TrimPrefix(sub.endpoint, e.fake.URL)
	e.fake.mu.Lock()
	e.fake.keyOf[old] = madeWith
	e.fake.mu.Unlock()
	return d, sub
}

// moveTo is what the device's service worker does when a push says move:
// a new subscription made with key, at path.
func (e *env) moveTo(path, key string) *subscription {
	e.t.Helper()
	sub := newSubscription(e.t, e.fake.URL+path)
	e.fake.mu.Lock()
	e.fake.subs[path] = sub
	e.fake.keyOf[path] = key
	e.fake.mu.Unlock()
	return sub
}

// TestSEC1_DEV3_KeyCanBeReplaced
//
// Finding DEV3. Attacker 8: whoever has a copy of the database or of a
// backup, which holds the VAPID private key in clear. With it and a
// device's subscription (also in the database) they can push to that
// device as Skirl, from anywhere, for as long as the subscription lives,
// and the service worker shows what they send. Nothing could replace the
// pair: push.LoadKeys was its only writer.
//
// Passing means: an operator replaces the pair; every device moves to the
// new key with its next push, keeping its row, its session and its
// history; once all have moved, the old private key is no longer in the
// database; a push signed with the leaked key is not taken for the new
// subscription; and a push forged with the leaked key cannot hand a
// device's worker a key: the worker gets it from Skirl, only for a receipt
// token Skirl sent.
func TestSEC1_DEV3_KeyCanBeReplaced(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()
	leaked := e.keys
	d, _ := e.strictDevice(leaked.PublicKeyString())

	e.publish("before", "x", 3)
	r := e.fake.next(t)
	vapidClaims(t, r.header.Get("Authorization"), leaked, e.clock.Now)
	if err := e.svc.Receipt(ctx, r.payload.Notification.Data.Skirl.Receipt, ""); err != nil {
		t.Fatal(err)
	}

	rot, err := e.svc.RotateKeys(ctx)
	if err != nil || rot.Moving != 1 || rot.Gone != 0 {
		t.Fatalf("rotate: %+v %v", rot, err)
	}
	current, err := LoadKeys(ctx, e.st, e.ws)
	if err != nil || current.PublicKeyString() == leaked.PublicKeyString() || e.svc.PublicKey() != current.PublicKeyString() {
		t.Fatalf("the current key after rotating: %v", err)
	}

	// The next push still reaches the device: signed with the key its
	// subscription was made with, and asking it to move.
	e.publish("after", "x", 3)
	r = e.fake.next(t)
	vapidClaims(t, r.header.Get("Authorization"), leaked, e.clock.Now)
	tok := r.payload.Notification.Data.Skirl.Receipt
	if !r.payload.Notification.Data.Skirl.Move {
		t.Fatalf("the push does not ask the device to move: %s", r.raw)
	}
	// A push the holder of the leaked key forges carries a token Skirl
	// never sent: its worker gets no key.
	if _, err := e.svc.MoveKey(ctx, newToken()); !errors.Is(err, ErrNoMove) {
		t.Fatalf("a forged token got a key: %v", err)
	}
	key, err := e.svc.MoveKey(ctx, tok)
	if err != nil || key != current.PublicKeyString() {
		t.Fatalf("move key: %q %v", key, err)
	}
	moved := e.moveTo("/push/moved", key)
	if _, err := e.svc.Move(ctx, tok, moved.endpoint, moved.p256dh(), moved.authKey()); err != nil {
		t.Fatal(err)
	}
	got, err := e.st.DeviceByID(ctx, e.ws, e.user.ID, d.ID)
	if err != nil || got.Endpoint != moved.endpoint || got.VAPIDKey != key || got.LastReceivedAt == 0 || got.State != store.DeviceReceiving {
		t.Fatalf("the device after moving: %+v %v", got, err)
	}
	// Once moved, the token moves nothing.
	if _, err := e.svc.MoveKey(ctx, tok); !errors.Is(err, ErrNoMove) {
		t.Fatalf("the token again: %v", err)
	}

	// Every device moved: the old private key is gone from the database.
	rows, _ := e.st.Settings(ctx, e.ws, "push.vapid_")
	for k, v := range rows {
		if strings.Contains(v, "PRIVATE KEY") && k != store.SettingPushPrivate {
			t.Errorf("%s still holds a private key", k)
		}
	}
	if prev, err := LoadPreviousKeys(ctx, e.st, e.ws); prev != nil || err != nil || e.svc.PreviousKey() != "" {
		t.Fatalf("the previous pair is still there: %v %v", prev != nil, err)
	}

	// The next push goes to the new subscription, signed with the new key.
	e.publish("moved", "x", 3)
	r = e.fake.next(t)
	if r.path != "/push/moved" || r.payload.Notification.Data.Skirl.Move {
		t.Fatalf("after moving: %s %s", r.path, r.raw)
	}
	vapidClaims(t, r.header.Get("Authorization"), current, e.clock.Now)

	// The leaked key no longer reaches the device.
	resp, err := webpush.SendNotification(ctx, []byte(`{"title":"forged"}`), &webpush.Subscription{Endpoint: moved.endpoint,
		Keys: mustKeys(t, moved)}, &webpush.Options{VAPIDKeys: leaked, Subscriber: "https://attacker.example", TTL: 60,
		VapidExpiration: e.clock.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a push signed with the leaked key: %d", resp.StatusCode)
	}
	e.fake.next(t)
}

// Getting round the move: an old push's token, and a move onto another
// device's subscription.
func TestMoveNeedsARecentPushAndAFreeEndpoint(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()
	_, _ = e.strictDevice(e.keys.PublicKeyString())
	other, _ := e.device(e.user)
	if _, err := e.svc.RotateKeys(ctx); err != nil {
		t.Fatal(err)
	}
	e.publish("after", "x", 3)
	var tok string
	for range 2 {
		r := e.fake.next(t)
		if r.payload.Notification.Data.Skirl.Move && r.path != strings.TrimPrefix(other.Endpoint, e.fake.URL) {
			tok = r.payload.Notification.Data.Skirl.Receipt
		}
	}
	if tok == "" {
		t.Fatal("no push asked to move")
	}
	// Onto the other device's subscription: refused, nothing changes.
	if _, err := e.svc.Move(ctx, tok, other.Endpoint, other.P256dh, other.Auth); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("moved onto another device's subscription: %v", err)
	}
	// Once the push could no longer be on its way (3 days), its token moves nothing.
	e.clock.advance(maxTTL + time.Minute)
	if _, err := e.svc.MoveKey(ctx, tok); !errors.Is(err, ErrNoMove) {
		t.Fatalf("an old token: %v", err)
	}
}

func mustKeys(t *testing.T, s *subscription) webpush.Keys {
	t.Helper()
	k, err := CheckKeys(s.p256dh(), s.authKey())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Replacing the pair twice before a device moved leaves it no key to be
// reached with: it is failing, and later pushes skip it instead of failing
// each time.
func TestSecondRotationLeavesTheUnmovedFailing(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()
	d, _ := e.strictDevice(e.keys.PublicKeyString())
	if _, err := e.svc.RotateKeys(ctx); err != nil {
		t.Fatal(err)
	}
	rot, err := e.svc.RotateKeys(ctx)
	if err != nil || rot.Gone != 1 {
		t.Fatalf("second rotation: %+v %v", rot, err)
	}
	if dv := e.deviceState(d.ID); dv.State != store.DeviceFailing || dv.StateReason != ReasonOldKey {
		t.Fatalf("the device: %+v", dv)
	}
	m := e.publish("x", "y", 3)
	e.waitFor("skipped", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliverySkipped })
	e.fake.none(t, 100*time.Millisecond)
}

// SEC3 E3: a push service that says the subscription was made with another
// key (FCM's 403) is answered once, with the device turned failing: no
// later message fails the same way.
func TestKeyMismatchStopsRepeatedFailures(t *testing.T) {
	e := newEnv(t)
	e.start()
	d, _ := e.strictDevice("BAnotherServersKey")
	m := e.publish("x", "y", 3)
	e.fake.next(t)
	e.waitFor("failed", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliveryFailed })
	if rs := e.rows(m, e.user); rs[0].Reason != ReasonOldKey {
		t.Fatalf("reason %q", rs[0].Reason)
	}
	if dv := e.deviceState(d.ID); dv.State != store.DeviceFailing || dv.StateReason != ReasonOldKey {
		t.Fatalf("the device: %+v", dv)
	}
	m2 := e.publish("x", "y", 3)
	e.waitFor("skipped", func() bool { rs := e.rows(m2, e.user); return len(rs) == 1 && rs[0].Status == store.DeliverySkipped })
	e.fake.none(t, 100*time.Millisecond)
}

func TestFailureKinds(t *testing.T) {
	for reason, want := range map[string]string{
		"push service refused: 410": FailRefused, "push service refused: 403": FailRefused, "push service refused: 413": FailRefused,
		"push service refused: 429": FailBusy, "push service refused: 503": FailBusy, "push service refused: 406": FailBusy, ReasonNetwork: FailNetwork,
		ReasonRestarted: FailRestarted, ReasonNoAccess: FailNoAccess, ReasonOldKey: FailRefused, ReasonTooLarge: FailRefused,
		ReasonEndpointNotAllowed: FailRefused, ReasonKeysInvalid: FailRefused,
	} {
		if got := FailureKind(reason); got != want {
			t.Errorf("%q: %s, want %s", reason, got, want)
		}
	}
	for _, r := range []string{ReasonNetwork, ReasonRestarted, ReasonNoAccess} {
		if CountsAgainstDevice(r) {
			t.Errorf("%q counts against the device", r)
		}
	}
}
