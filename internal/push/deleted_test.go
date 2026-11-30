// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Nothing is pushed after a delete (docs/specs/T4.md, item 1): not the
// retry of a push the push service refused, whatever was created since
// (a person who may read everything, a topic of the same name).
func TestNothingIsPushedAfterADelete(t *testing.T) {
	cases := map[string]func(t *testing.T, e *env, m *store.Message){
		"the person deleted, someone added": func(t *testing.T, e *env, _ *store.Message) {
			ctx := context.Background()
			if err := e.st.DeleteUser(ctx, e.ws, e.user.ID); err != nil {
				t.Fatal(err)
			}
			// Before T4 the newcomer got the deleted person's id, and a
			// retry checked their access instead.
			cy := store.User{WorkspaceID: e.ws, Username: "cy", PasswordHash: "h", Role: store.RoleAdmin, CreatedAt: 1}
			if err := e.st.CreateUser(ctx, &cy); err != nil {
				t.Fatal(err)
			}
		},
		"the message deleted": func(t *testing.T, e *env, m *store.Message) {
			if _, err := e.st.DeleteSequence(context.Background(), e.topic.ID, m.ID, e.clock.Now().Unix()); err != nil {
				t.Fatal(err)
			}
		},
		"the topic deleted and made again": func(t *testing.T, e *env, _ *store.Message) {
			ctx := context.Background()
			if err := e.st.DeleteTopic(ctx, e.ws, e.topic.ID); err != nil {
				t.Fatal(err)
			}
			if _, _, err := e.st.CreateTopic(ctx, store.Topic{WorkspaceID: e.ws, Name: e.topic.Name, CreatedAt: 2}, e.user.ID); err != nil {
				t.Fatal(err)
			}
		},
		"the device removed": func(t *testing.T, e *env, _ *store.Message) {
			devs, _ := e.st.ListDevices(context.Background(), e.ws, e.user.ID)
			if err := e.st.DeleteDevice(context.Background(), e.ws, e.user.ID, devs[0].ID); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, remove := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.start()
			_, sub := e.device(e.user)
			e.fake.answer(strings.TrimPrefix(sub.endpoint, e.fake.URL), 503)
			m := e.publish("t", "deleted text", 3)
			e.fake.next(t) // refused; a retry waits
			remove(t, e, m)
			e.clock.fire(t)
			e.fake.none(t, 200*time.Millisecond)
		})
	}
}

// A first attempt waiting for a send slot is not sent once its person is
// deleted.
func TestAPushWaitingForASlotIsNotSentAfterTheDelete(t *testing.T) {
	e := newEnv(t)
	e.fake.hold = make(chan struct{})
	e.start()
	for range 3 {
		e.device(e.user)
	}
	e.publish("t", "x", 3)
	e.waitFor("two sends at the push service, the third waiting", func() bool {
		e.fake.mu.Lock()
		defer e.fake.mu.Unlock()
		return e.fake.inflight == 2
	})
	if err := e.st.DeleteUser(context.Background(), e.ws, e.user.ID); err != nil {
		t.Fatal(err)
	}
	close(e.fake.hold)
	e.fake.next(t)
	e.fake.next(t)
	e.fake.none(t, 300*time.Millisecond)
}
