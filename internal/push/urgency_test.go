// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"net/http"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// T6, the owner's report on 1.0.0-test.13: every priority-1 message to
// Chrome failed with "push service refused: 400", because Skirl sent
// "Urgency: very-low", which FCM refuses ("invalid urgency header
// defined. Valid options are: high, normal and low."), though RFC 8030
// 5.3 and Apple allow it. Every priority must reach every push service,
// the fake standing for each refusing what it refuses (refusal).
func TestT6_EveryPriorityArrivesOnEveryPushService(t *testing.T) {
	for _, service := range []string{"fcm", "apple", "mozilla"} {
		t.Run(service, func(t *testing.T) {
			e := newEnv(t)
			e.fake.service = service
			e.start()
			e.device(e.user)
			for _, prio := range []int{1, 2, 3, 4, 5, 0} {
				m := e.publish("p", "x", prio)
				got := e.fake.next(t)
				e.waitFor("the push's outcome", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status != store.DeliveryQueued })
				if rs := e.rows(m, e.user); rs[0].Status != store.DeliverySent {
					t.Errorf("%s, priority %d (Urgency %q): %s %q", service, prio, got.header.Get("Urgency"), rs[0].Status, rs[0].Reason)
				}
			}
		})
	}
}

// Priority 1 asks for "low" everywhere: the one value below normal that
// every push service takes. The rest are as before.
func TestT6_UrgencyFollowsThePriority(t *testing.T) {
	e := newEnv(t)
	e.start()
	e.device(e.user)
	for prio, want := range map[int]string{5: "high", 4: "high", 3: "normal", 0: "normal", 2: "low", 1: "low"} {
		e.publish("p", "x", prio)
		if got := e.fake.next(t).header.Get("Urgency"); got != want {
			t.Errorf("priority %d: Urgency %q, want %q", prio, got, want)
		}
	}
}

// A push service that refuses the Urgency header (a 400 that names it) is
// sent the push again at once without one, which RFC 8030 reads as normal:
// the notification arrives instead of failing, in one try.
func TestT6_UrgencyRefusedIsSentAgainWithout(t *testing.T) {
	for _, c := range []struct{ name, body string }{
		{"FCM's words", fcmBadUrgency},
		{"Apple's reason", `{"reason":"BadUrgency"}`},
		{"in capitals", "Invalid URGENCY header"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.start()
			_, sub := e.device(e.user)
			path := strings.TrimPrefix(sub.endpoint, e.fake.URL)
			e.fake.answer(path, http.StatusBadRequest)
			e.fake.mu.Lock()
			e.fake.bodies[path] = c.body
			e.fake.mu.Unlock()
			m := e.publish("p", "x", 4)
			if first := e.fake.next(t); first.header.Get("Urgency") != "high" {
				t.Fatalf("first: Urgency %q", first.header.Get("Urgency"))
			}
			if again := e.fake.next(t); again.header.Get("Urgency") != "" || again.payload.Notification.Data.Skirl.ID != m.ID {
				t.Fatalf("again: Urgency %q, push %+v", again.header.Get("Urgency"), again.payload.Notification.Data.Skirl)
			}
			e.waitFor("sent", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliverySent })
			if rs := e.rows(m, e.user); rs[0].Attempts != 1 {
				t.Errorf("attempts %d, want 1 (the second request is the same try)", rs[0].Attempts)
			}
		})
	}
}

// Only once: a service that refuses the push without the header too fails
// it, with its words kept, and is not sent a third time.
func TestT6_UrgencyFallbackIsTriedOnce(t *testing.T) {
	e := newEnv(t)
	e.start()
	_, sub := e.device(e.user)
	path := strings.TrimPrefix(sub.endpoint, e.fake.URL)
	e.fake.answer(path, http.StatusBadRequest, http.StatusBadRequest)
	e.fake.mu.Lock()
	e.fake.bodies[path] = fcmBadUrgency
	e.fake.mu.Unlock()
	m := e.publish("p", "x", 4)
	e.fake.next(t)
	e.fake.next(t)
	e.waitFor("failed", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliveryFailed })
	e.fake.none(t, 100e6)
	if rs := e.rows(m, e.user); rs[0].Reason != ReasonRefused+": 400" || rs[0].Answer != fcmBadUrgency {
		t.Errorf("%q, answer %q", rs[0].Reason, rs[0].Answer)
	}
}

// T6, item 4: SEC3 took the owner's 400s for pushes signed with another
// key. A 400 that does not say so (the urgency one, or one with no words)
// never marks the device failing, never treats it as made with another
// key, and asks for no move or new registration: only the push fails.
func TestT6_A400IsNotAKeyMismatch(t *testing.T) {
	for _, body := range []string{fcmBadUrgency, "", "<html><title>Error 400 (Bad Request)!!1</title></html>", `{"reason":"BadTtl"}`} {
		e := newEnv(t)
		e.start()
		d, sub := e.device(e.user)
		path := strings.TrimPrefix(sub.endpoint, e.fake.URL)
		e.fake.answer(path, http.StatusBadRequest, http.StatusBadRequest)
		e.fake.mu.Lock()
		e.fake.bodies[path] = body
		e.fake.mu.Unlock()
		m := e.publish("p", "x", 3)
		e.waitFor("failed", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliveryFailed })
		rs := e.rows(m, e.user)
		dv := e.deviceState(d.ID)
		if rs[0].Reason == ReasonOldKey || dv.State == store.DeviceFailing || dv.FailedReason == ReasonOldKey {
			t.Errorf("%q: delivery %q, device %s %q", body, rs[0].Reason, dv.State, dv.FailedReason)
		}
		// The next message goes to the same subscription, signed as before.
		m2 := e.publish("again", "x", 3)
		for {
			r := e.fake.next(t)
			if r.payload.Notification.Data.Skirl.ID == m2.ID {
				if r.payload.Notification.Data.Skirl.Move {
					t.Errorf("%q: the next push asks the device to move", body)
				}
				break
			}
		}
	}
}
