// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Pushes on their way when access is taken away (SEC3, AUTHZ4).

// SEC1's Unproven list: "push.resume does not re-check read access". It
// does (resume sets recheck, and run checks before the first attempt);
// this proves it. Queued pushes a restart left behind go to nobody who
// lost the topic, or was disabled, while the server was down.
func TestResumedPushesCheckAccessAgain(t *testing.T) {
	for _, c := range []struct {
		name string
		take func(e *env) error
	}{
		{"grant removed", func(e *env) error { return e.st.DeleteGrant(context.Background(), e.topic.ID, e.user.ID) }},
		{"person disabled", func(e *env) error {
			now := int64(5)
			_, err := e.st.UpdateUser(context.Background(), e.ws, e.user.ID, store.UserChange{DisabledAt: &now})
			return err
		}},
		{"topic made private to them (a public topic without a grant)", func(e *env) error {
			ctx := context.Background()
			public := store.VisibilityPublicRead
			if _, err := e.st.UpdateTopic(ctx, e.ws, e.topic.ID, store.TopicChange{Visibility: &public}); err != nil {
				return err
			}
			if err := e.st.SetGrant(ctx, e.topic.ID, e.user.ID, store.Grant{CanPublish: true}); err != nil {
				return err
			}
			private := store.VisibilityPrivate
			_, err := e.st.UpdateTopic(ctx, e.ws, e.topic.ID, store.TopicChange{Visibility: &private})
			return err
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			d, _ := e.device(e.user)
			m := &store.Message{ID: "queuedbefore", WorkspaceID: e.ws, TopicID: e.topic.ID, Topic: "alerts", Time: e.clock.Now().Unix(),
				Expires: e.clock.Now().Unix() + 86400, Title: "From before", Body: "x"}
			if err := e.st.InsertMessage(ctx, m); err != nil {
				t.Fatal(err)
			}
			queued := &store.Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: store.DeliveryQueued, ReceiptHash: "h", CreatedAt: e.clock.Now().Unix() - 60, Attempts: 1}
			if err := e.st.CreateDeliveries(ctx, []*store.Delivery{queued}); err != nil {
				t.Fatal(err)
			}
			if err := c.take(e); err != nil { // while the server was down
				t.Fatal(err)
			}
			e.start()
			// Given up for want of access, or gone with its device (a
			// disabled person's devices go, SEC2 DEV1): never sent.
			e.waitFor("the queued push given up", func() bool {
				got, err := e.st.DeliveryByID(ctx, queued.ID)
				return errors.Is(err, store.ErrNotFound) || got.Status == store.DeliveryFailed
			})
			if got, err := e.st.DeliveryByID(ctx, queued.ID); err == nil && got.Reason != ReasonNoAccess {
				t.Errorf("reason %q, want %q", got.Reason, ReasonNoAccess)
			}
			e.fake.none(t, 200*time.Millisecond)
		})
	}
}

// A push that waits for a slot (the push service is slow, two at a time
// per host) checks again before it is sent when access changed meanwhile:
// removing a grant stops what is already on its way, not only retries.
func TestPushWaitingForASlotChecksAccessAgain(t *testing.T) {
	for _, moved := range []bool{true, false} {
		name := map[bool]string{true: "access changed", false: "nothing changed (control)"}[moved]
		t.Run(name, func(t *testing.T) {
			var gen atomic.Int64
			e := newEnv(t, func(c *Config) { c.PerHost = 1; c.AccessGeneration = gen.Load })
			e.start()
			ctx := context.Background()
			e.device(e.user)
			hold := make(chan struct{})
			e.fake.mu.Lock()
			e.fake.hold = hold
			e.fake.mu.Unlock()
			first := e.publish("first", "x", 3)
			e.waitFor("the first push at the push service", func() bool {
				e.fake.mu.Lock()
				defer e.fake.mu.Unlock()
				return e.fake.inflight == 1
			})
			second := e.publish("second", "y", 3)
			e.waitFor("the second push planned", func() bool { return len(e.rows(second, e.user)) == 1 })
			if moved {
				if err := e.st.DeleteGrant(ctx, e.topic.ID, e.user.ID); err != nil {
					t.Fatal(err)
				}
				gen.Add(1) // what the API's watch does when the epoch moves
			}
			e.fake.mu.Lock()
			e.fake.hold = nil
			e.fake.mu.Unlock()
			close(hold)
			if r := e.fake.next(t); r.payload.Notification.Title != "first" {
				t.Fatalf("first push: %q", r.payload.Notification.Title)
			}
			if !moved {
				if r := e.fake.next(t); r.payload.Notification.Title != "second" {
					t.Fatalf("second push: %q", r.payload.Notification.Title)
				}
				return
			}
			e.waitFor("the second push given up", func() bool {
				rs := e.rows(second, e.user)
				return len(rs) == 1 && rs[0].Status == store.DeliveryFailed
			})
			if rs := e.rows(second, e.user); rs[0].Reason != ReasonNoAccess || rs[0].Attempts != 0 {
				t.Errorf("second push: %+v, want failed %q with no attempt", rs[0], ReasonNoAccess)
			}
			e.fake.none(t, 200*time.Millisecond)
			_ = first
		})
	}
}
