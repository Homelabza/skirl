// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// goneAnswers are the push services' answers that change a device's state:
// its registration is gone, or was made with another push key (SEC3 E3).
var goneAnswers = []struct {
	name   string
	status int
	body   string
	reason string
}{
	{"registration gone", http.StatusGone, "", ReasonGone},
	{"registration expired", http.StatusNotFound, "", ReasonGone},
	{"made with another key (FCM)", http.StatusForbidden, fcmKeyMismatch, ReasonOldKey},
	{"made with another key (Apple)", http.StatusForbidden, `{"reason":"VapidPkHashMismatch"}`, ReasonOldKey},
	{"made with another key (Mozilla)", http.StatusUnauthorized, `{"code": 401, "errno": 109, "error": "Unauthorized"}`, ReasonOldKey},
}

// TestAStateChangeIsNeverLost: what a push service's refusal says of a
// device is not undone by what arrives after it about an earlier push of
// the same subscription. Each is what a loaded server sees: the push
// service took the earlier push first, and Skirl writes its answer, or the
// device's receipt for it, after the refusal of the later one. And the same
// subscription sent again by its browser (opening Skirl) is the one the
// push service refused. Only a new subscription starts the device again.
//
// Until the RC1 round's last review the first two each turned a failing
// device back to receiving, so it was offered pushes it could not get; the
// answers' table (TestSEC3_E3_WhatEachAnswerDoes) failed that way under load.
func TestAStateChangeIsNeverLost(t *testing.T) {
	for _, a := range goneAnswers {
		for _, late := range []string{"the push service's acceptance", "the device's receipt", "the same subscription again"} {
			t.Run(a.name+", then "+late, func(t *testing.T) {
				e := newEnv(t)
				e.start()
				ctx := context.Background()
				d, sub := e.device(e.user)
				release := make(chan struct{})
				seen := make(chan received, 4)
				e.fake.mu.Lock()
				e.fake.answerWith = func(r received) (int, string) {
					seen <- r
					if r.payload.Notification.Title == "now" {
						return a.status, a.body
					}
					if late == "the push service's acceptance" {
						<-release // taken first, its answer late
					}
					return http.StatusCreated, ""
				}
				e.fake.mu.Unlock()

				before := e.publish("before", "x", 3)
				r := <-seen
				if late == "the push service's acceptance" {
					// The receipt beats the answer back: the device is receiving.
					if err := e.svc.Receipt(ctx, r.payload.Notification.Data.Skirl.Receipt, ""); err != nil {
						t.Fatal(err)
					}
				} else {
					if row := e.line(before); row.Status != store.DeliverySent {
						t.Fatalf("the earlier push: %+v", row)
					}
				}
				now := e.publish("now", "x", 3)
				<-seen
				if row := e.line(now); row.Status != store.DeliveryFailed {
					t.Fatalf("the refused push: %+v", row)
				}
				// The device's state is written before the line's: no wait.
				if dv := e.deviceState(d.ID); dv.State != store.DeviceFailing || dv.StateReason != a.reason {
					t.Fatalf("once the line says failed, the device is %s %q", dv.State, dv.StateReason)
				}

				switch late {
				case "the push service's acceptance":
					close(release)
					e.waitFor("the late answer written", func() bool { return e.deviceState(d.ID).LastSentAt != 0 })
				case "the device's receipt":
					if err := e.svc.Receipt(ctx, r.payload.Notification.Data.Skirl.Receipt, ""); err != nil {
						t.Fatal(err)
					}
					if row := e.line(before); row.Status != store.DeliveryReceived {
						t.Fatalf("the receipt was not kept: %+v", row)
					}
				case "the same subscription again":
					again := &store.Device{WorkspaceID: e.ws, UserID: e.user.ID, Label: "Test", Origin: d.Origin,
						Endpoint: sub.endpoint, P256dh: sub.p256dh(), Auth: sub.authKey(), CreatedAt: 2, LastSeenAt: 2}
					if _, err := e.st.RegisterDevice(ctx, again, MaxDevices); err != nil {
						t.Fatal(err)
					}
				}
				if dv := e.deviceState(d.ID); dv.State != store.DeviceFailing || dv.StateReason != a.reason {
					t.Fatalf("after %s, the device is %s %q: the refusal was lost", late, dv.State, dv.StateReason)
				}
				// Nothing more is offered to it.
				next := e.publish("next", "x", 3)
				if row := e.line(next); row.Status != store.DeliverySkipped || row.Reason != ReasonDeviceFailing {
					t.Fatalf("a later message: %+v", row)
				}

				// A new subscription (the browser turned notifications on
				// again) starts it again.
				moved := newSubscription(t, e.fake.URL+"/push/moved")
				e.fake.mu.Lock()
				e.fake.subs["/push/moved"] = moved
				e.fake.mu.Unlock()
				fresh := &store.Device{WorkspaceID: e.ws, UserID: e.user.ID, Label: "Test", Origin: d.Origin,
					Endpoint: moved.endpoint, P256dh: moved.p256dh(), Auth: moved.authKey(), PreviousEndpoint: sub.endpoint, CreatedAt: 3, LastSeenAt: 3}
				if _, err := e.st.RegisterDevice(ctx, fresh, MaxDevices); err != nil {
					t.Fatal(err)
				}
				if dv := e.deviceState(d.ID); dv.State == store.DeviceFailing || dv.Endpoint != moved.endpoint {
					t.Fatalf("a new subscription: %s %q at %s", dv.State, dv.StateReason, dv.Endpoint)
				}
			})
		}
	}
}

// TestARefusalOfTheOldSubscriptionLeavesTheNewOne: a refusal that comes
// back after the browser moved to a new subscription is about the old one,
// and does not mark the device.
func TestARefusalOfTheOldSubscriptionLeavesTheNewOne(t *testing.T) {
	for _, a := range goneAnswers {
		t.Run(a.name, func(t *testing.T) {
			e := newEnv(t)
			e.start()
			ctx := context.Background()
			d, sub := e.device(e.user)
			release := make(chan struct{})
			seen := make(chan struct{}, 1)
			e.fake.mu.Lock()
			e.fake.answerWith = func(received) (int, string) {
				seen <- struct{}{}
				<-release
				return a.status, a.body
			}
			e.fake.mu.Unlock()
			m := e.publish("now", "x", 3)
			<-seen
			moved := newSubscription(t, e.fake.URL+"/push/moved")
			fresh := &store.Device{WorkspaceID: e.ws, UserID: e.user.ID, Label: "Test", Origin: d.Origin,
				Endpoint: moved.endpoint, P256dh: moved.p256dh(), Auth: moved.authKey(), PreviousEndpoint: sub.endpoint, CreatedAt: 2, LastSeenAt: 2}
			if _, err := e.st.RegisterDevice(ctx, fresh, MaxDevices); err != nil {
				t.Fatal(err)
			}
			close(release)
			if row := e.line(m); row.Status != store.DeliveryFailed {
				t.Fatalf("the refused push: %+v", row)
			}
			if dv := e.deviceState(d.ID); dv.State == store.DeviceFailing {
				t.Fatalf("the new subscription was marked by the old one's refusal: %+v", dv)
			}
		})
	}
}

// TestOneDeviceUnderEverythingAtOnce hammers one device with what can be
// written to it at the same moment: the push service's answers to a burst
// of pushes, taken and refused in any order and each held back a random
// while; the device's receipts, some before their push's answer and some
// after; a refusal that asks for a test (a wrong clock), which writes the
// device's history; the browser sending its subscription again and being
// renamed. Then the browser moves to a new subscription while a refusal of
// the old one is still on its way. Every round must end in the one state
// the facts give: failing for the refused subscription, and not failing
// for the new one.
func TestOneDeviceUnderEverythingAtOnce(t *testing.T) {
	const burst = 16
	for _, a := range goneAnswers {
		t.Run(a.name, func(t *testing.T) {
			e := newEnv(t)
			go func() { // gone() tells the pages; nobody reads them here
				for range e.devCh {
				}
			}()
			e.start()
			ctx := context.Background()
			d, sub := e.device(e.user)
			path := strings.TrimPrefix(sub.endpoint, e.fake.URL)
			refused := rand.IntN(burst) // which push the push service refuses
			var receipts sync.WaitGroup
			receipt := func(token string) {
				receipts.Add(1)
				go func() {
					defer receipts.Done()
					time.Sleep(time.Duration(rand.IntN(4000)) * time.Microsecond)
					if err := e.svc.Receipt(ctx, token, ""); err != nil {
						t.Error(err)
					}
				}()
			}
			e.fake.mu.Lock()
			e.fake.answerWith = func(r received) (int, string) {
				if r.path != path {
					return http.StatusCreated, "" // the new subscription's
				}
				time.Sleep(time.Duration(rand.IntN(3000)) * time.Microsecond)
				switch title := r.payload.Notification.Title; {
				case title == fmt.Sprint(refused):
					return a.status, a.body
				case title == "clock":
					return http.StatusForbidden, "invalid JWT provided"
				}
				receipt(r.payload.Notification.Data.Skirl.Receipt)
				time.Sleep(time.Duration(rand.IntN(3000)) * time.Microsecond)
				return http.StatusCreated, ""
			}
			e.fake.mu.Unlock()

			var others sync.WaitGroup
			stop := make(chan struct{})
			others.Go(func() { // the browser sends its subscription again
				for i := 0; ; i++ {
					select {
					case <-stop:
						return
					default:
					}
					again := &store.Device{WorkspaceID: e.ws, UserID: e.user.ID, Label: "Test", Origin: d.Origin,
						Endpoint: sub.endpoint, P256dh: sub.p256dh(), Auth: sub.authKey(), CreatedAt: 1, LastSeenAt: int64(10 + i)}
					if _, err := e.st.RegisterDevice(ctx, again, MaxDevices); err != nil {
						t.Error(err)
						return
					}
					time.Sleep(time.Duration(rand.IntN(2000)) * time.Microsecond)
				}
			})
			others.Go(func() { // and is renamed
				for i := 0; ; i++ {
					select {
					case <-stop:
						return
					default:
					}
					if _, err := e.st.RenameDevice(ctx, e.ws, e.user.ID, d.ID, fmt.Sprint("Phone ", i)); err != nil {
						t.Error(err)
						return
					}
					time.Sleep(time.Duration(rand.IntN(2000)) * time.Microsecond)
				}
			})

			var sent []*store.Message
			for i := range burst {
				sent = append(sent, e.publish(fmt.Sprint(i), "x", 3))
				if i == burst/2 {
					sent = append(sent, e.publish("clock", "x", 3))
				}
			}
			for _, m := range sent {
				e.line(m)
			}
			e.drain() // every answer written, the late ones too
			receipts.Wait()
			close(stop)
			others.Wait()
			if dv := e.deviceState(d.ID); dv.State != store.DeviceFailing || dv.StateReason != a.reason {
				t.Fatalf("after the burst the device is %s %q; push %d was refused (%s)", dv.State, dv.StateReason, refused, a.name)
			}

			// The browser moves while a refusal of the old subscription is
			// still on its way. (A failing device is offered nothing, so the
			// device is started again first, as a browser sending new keys
			// for the same endpoint does.)
			rekey := newSubscription(t, sub.endpoint)
			rekeyed := &store.Device{WorkspaceID: e.ws, UserID: e.user.ID, Label: "Test", Origin: d.Origin,
				Endpoint: sub.endpoint, P256dh: rekey.p256dh(), Auth: rekey.authKey(), CreatedAt: 1, LastSeenAt: 100}
			if _, err := e.st.RegisterDevice(ctx, rekeyed, MaxDevices); err != nil {
				t.Fatal(err)
			}
			e.fake.mu.Lock()
			e.fake.subs[path] = rekey
			e.fake.mu.Unlock()
			release := make(chan struct{})
			onItsWay := make(chan struct{})
			e.fake.mu.Lock()
			e.fake.answerWith = func(r received) (int, string) {
				if r.path != path {
					return http.StatusCreated, ""
				}
				close(onItsWay)
				<-release
				return a.status, a.body
			}
			e.fake.mu.Unlock()
			last := e.publish("last", "x", 3)
			<-onItsWay
			moved := newSubscription(t, e.fake.URL+"/push/moved")
			fresh := &store.Device{WorkspaceID: e.ws, UserID: e.user.ID, Label: "Test", Origin: d.Origin,
				Endpoint: moved.endpoint, P256dh: moved.p256dh(), Auth: moved.authKey(), PreviousEndpoint: sub.endpoint, CreatedAt: 1, LastSeenAt: 101}
			go func() {
				time.Sleep(time.Duration(rand.IntN(2000)) * time.Microsecond)
				close(release)
			}()
			if _, err := e.st.RegisterDevice(ctx, fresh, MaxDevices); err != nil {
				t.Fatal(err)
			}
			if row := e.line(last); row.Status != store.DeliveryFailed {
				t.Fatalf("the old subscription's push: %+v", row)
			}
			e.drain()
			if dv := e.deviceState(d.ID); dv.State == store.DeviceFailing || dv.Endpoint != moved.endpoint {
				t.Fatalf("the new subscription: %s %q at %s", dv.State, dv.StateReason, dv.Endpoint)
			}
		})
	}
}

// drain waits until no push is on its way, its answer written.
func (e *env) drain() {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.svc.Drain(ctx); err != nil {
		e.t.Fatalf("pushes still on their way: %v", err)
	}
}

// line waits until m has its one line, with a status other than queued,
// and returns it.
func (e *env) line(m *store.Message) store.DeliveryView {
	e.t.Helper()
	var row store.DeliveryView
	e.waitFor("the line of "+m.Title, func() bool {
		rs := e.rows(m, e.user)
		if len(rs) == 1 && rs[0].Status != store.DeliveryQueued {
			row = rs[0]
			return true
		}
		return false
	})
	return row
}

// TestRepeatedTestsExist: every name in testdata/repeat_tests.txt, which
// CI's race job runs 50 times, is a test of this package, so the list
// cannot quietly run nothing.
func TestRepeatedTestsExist(t *testing.T) {
	b, err := os.ReadFile("testdata/repeat_tests.txt")
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]bool{}
	files, _ := filepath.Glob("*_test.go")
	for _, f := range files {
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
				tests[fn.Name.Name] = true
			}
		}
	}
	n := 0
	for line := range strings.Lines(string(b)) {
		name := strings.TrimSpace(line)
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		n++
		if !tests[name] {
			t.Errorf("testdata/repeat_tests.txt lists %s, which is not a test here", name)
		}
	}
	if n == 0 {
		t.Error("testdata/repeat_tests.txt lists no test")
	}
}
