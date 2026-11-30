// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// TestSEC3_E3_WhatEachAnswerDoes runs every answer a push service gives
// (RFC 8030; FCM, Mozilla's, Apple's and Microsoft's) through the sending code against
// the fake push service, and writes down what Skirl makes of it: the line's
// status and reason, the device's state, whether it asks for a test, and
// how many tries. It is the table docs/help/delivery.md explains.
//
// A device that is off, asleep, or whose browser is closed gets 201: the
// push service keeps the push, and drops it unsaid when its time to live
// runs out (RFC 8030, 5.2 and 7.2). That line stays "sent" for good and is
// never a failure; nothing else here is the device being away.
func TestSEC3_E3_WhatEachAnswerDoes(t *testing.T) {
	for _, c := range []struct {
		name      string
		status    int
		body      string
		tries     int // how many answers to queue (the retried ones answer every try)
		line      string
		reason    string
		device    string
		attention string
	}{
		{"accepted, the device asleep", 201, "", 1, store.DeliverySent, "", store.DeviceReceiving, ""},
		{"registration gone", 410, "", 1, store.DeliveryFailed, "push service refused: 410", store.DeviceFailing, ""},
		{"registration expired", 404, "", 1, store.DeliveryFailed, "push service refused: 404", store.DeviceFailing, ""},
		{"signature refused (a wrong clock)", 403, "invalid JWT provided", 1, store.DeliveryFailed, "push service refused: 403", store.DeviceReceiving, store.AttentionFailed},
		{"made with another key (FCM)", 403, fcmKeyMismatch, 1, store.DeliveryFailed, ReasonOldKey, store.DeviceFailing, ""},
		{"made with another key (Apple)", 403, `{"reason":"VapidPkHashMismatch"}`, 1, store.DeliveryFailed, ReasonOldKey, store.DeviceFailing, ""},
		{"made with another key (Mozilla)", 401, `{"code": 401, "errno": 109, "error": "Unauthorized"}`, 1, store.DeliveryFailed, ReasonOldKey, store.DeviceFailing, ""},
		{"bad request", 400, "", 1, store.DeliveryFailed, "push service refused: 400", store.DeviceReceiving, store.AttentionFailed},
		{"too large", 413, "", 1, store.DeliveryFailed, "push service refused: 413", store.DeviceReceiving, store.AttentionFailed},
		{"throttled at every try", 429, "", len(retryDelays) + 1, store.DeliveryFailed, "push service refused: 429", store.DeviceReceiving, store.AttentionFailed},
		{"down at every try", 503, "", len(retryDelays) + 1, store.DeliveryFailed, "push service refused: 503", store.DeviceReceiving, store.AttentionFailed},
		{"throttled by Microsoft's at every try", 406, "", len(retryDelays) + 1, store.DeliveryFailed, "push service refused: 406", store.DeviceReceiving, store.AttentionFailed},
		{"throttled by Microsoft's, then taken", 406, "", 1, store.DeliverySent, "", store.DeviceReceiving, ""},
		{"down, then back", 500, "", 1, store.DeliverySent, "", store.DeviceReceiving, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.start()
			ctx := context.Background()
			d, sub := e.device(e.user)
			path := strings.TrimPrefix(sub.endpoint, e.fake.URL)
			// It confirmed a notification before.
			e.publish("before", "x", 3)
			r := e.fake.next(t)
			if err := e.svc.Receipt(ctx, r.payload.Notification.Data.Skirl.Receipt, ""); err != nil {
				t.Fatal(err)
			}
			codes := make([]int, c.tries)
			for i := range codes {
				codes[i] = c.status
			}
			e.fake.answer(path, codes...)
			if c.body != "" {
				e.fake.mu.Lock()
				e.fake.bodies[path] = c.body
				e.fake.mu.Unlock()
			}
			m := e.publish("now", "x", 3)
			retried := c.status == http.StatusTooManyRequests || c.status == http.StatusNotAcceptable || c.status >= 500
			for i := range c.tries {
				e.fake.next(t)
				if retried && i < len(retryDelays) {
					e.clock.fire(t) // the wait before the next try
				}
			}
			if retried && c.tries <= len(retryDelays) {
				e.fake.next(t) // the next try, which the push service takes
			}
			e.waitFor(c.line, func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == c.line })
			// The device's record is written before the line's, and
			// nothing written after it undoes it (TestAStateChangeIsNeverLost):
			// read it at once.
			row := e.rows(m, e.user)[0]
			dv, _ := e.st.DeviceByID(ctx, e.ws, e.user.ID, d.ID)
			if row.Reason != c.reason || dv.State != c.device || dv.Attention(e.clock.Now().Unix()) != c.attention {
				t.Errorf("line %s %q (tries %d), device %s, attention %q", row.Status, row.Reason, row.Attempts, dv.State, dv.Attention(e.clock.Now().Unix()))
			}
			t.Logf("%d → %s %q after %d tries, kind %q; device %s, asks for a test: %v", c.status, row.Status, row.Reason, row.Attempts,
				map[bool]string{true: FailureKind(row.Reason), false: ""}[row.Status == store.DeliveryFailed], dv.State, dv.Attention(e.clock.Now().Unix()) != "")
		})
	}
}
