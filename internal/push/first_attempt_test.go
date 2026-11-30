// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// heldFailures holds back the write of a failed delivery until the test
// says so (or half a second has passed), so a reader that does not wait for
// the write always sees the row as it was before it.
type heldFailures struct {
	store.Store
	release <-chan struct{}
}

func (h *heldFailures) DeliveryFailed(ctx context.Context, id int64, attempts int, reason string) error {
	select {
	case <-h.release:
	case <-time.After(500 * time.Millisecond):
	}
	return h.Store.DeliveryFailed(ctx, id, attempts, reason)
}

// "Send a test" to a registration the push service says is gone answers
// "failed", never "queued": the failure is written before Test is told the
// first attempt is over. The write is held until Test has returned, so if
// Test could return first, it would read "queued" every time.
func TestTestNotificationToAGoneRegistrationSaysFailed(t *testing.T) {
	testReturned := make(chan struct{})
	e := newEnv(t, func(c *Config) { c.Store = &heldFailures{Store: c.Store, release: testReturned} })
	e.start()
	d, _ := e.device(e.user)
	e.fake.answer(strings.TrimPrefix(d.Endpoint, e.fake.URL), http.StatusGone)

	row, err := e.svc.Test(context.Background(), e.user, d)
	close(testReturned)
	if err != nil || row.Status != store.DeliveryFailed || row.Reason != "push service refused: 410" || row.Attempts != 1 {
		t.Fatalf("test to a gone registration: %+v %v", row, err)
	}
	if got := e.deviceState(d.ID); got.State != store.DeviceFailing || got.StateReason != ReasonGone {
		t.Fatalf("device after 410: %+v", got)
	}
}
