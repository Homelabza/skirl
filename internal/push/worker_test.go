// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// docs/specs/T5.md, section 2: with the token from inside the push, the
// worker's build and a failed step reach the delivery and its device, the
// owner's pages are told, and the log has the step and the error's name,
// nothing more.
func TestWorkerReports(t *testing.T) {
	changed := make(chan int64, 16)
	e := newEnv(t, func(c *Config) { c.DeliveriesChanged = func(id int64) { changed <- id } })
	e.start()
	d, _ := e.device(e.user)
	m := e.publish("Disk full", "nas01 at 91%", 3)
	token := e.fake.next(t).payload.Notification.Data.Skirl.Receipt
	e.waitFor("sent", func() bool { rs := e.rows(m, e.user); return len(rs) == 1 && rs[0].Status == store.DeliverySent })
	drain := func() {
		for {
			select {
			case <-changed:
			case <-time.After(50 * time.Millisecond):
				return
			}
		}
	}
	drain()
	told := func(what string) {
		t.Helper()
		select {
		case id := <-changed:
			if id != e.user.ID {
				t.Fatalf("%s: told user %d", what, id)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: the pages were not told", what)
		}
	}

	ctx := context.Background()
	if err := e.svc.HandlerFailed(ctx, token, Failure{Build: "mabc123", Step: "badge", Error: "TypeError", Message: "badge-message-not-for-the-log"}); err != nil {
		t.Fatal(err)
	}
	told("the report")
	at := e.clock.Now().Unix()
	want := store.WorkerError{Step: "badge", Error: "TypeError", Message: "badge-message-not-for-the-log", At: at}
	if rs := e.rows(m, e.user); rs[0].Handler != want || rs[0].Status != store.DeliverySent {
		t.Fatalf("the delivery: %+v", rs[0])
	}
	if dv := e.deviceState(d.ID); dv.LastError != want || dv.WorkerBuild != "mabc123" {
		t.Fatalf("the device: %+v", dv)
	}
	logs := e.logs()
	if !strings.Contains(logs, `level=DEBUG msg="a device's push handler failed" step=badge error=TypeError`) {
		t.Errorf("the log lacks the step and the error:\n%s", logs)
	}
	for _, secret := range []string{token, token[:6], "badge-message-not-for-the-log", "mabc123"} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log holds %q:\n%s", secret, logs)
		}
	}

	// Refused without a word, and nobody told: no step of the handler, an
	// unknown token, a malformed one.
	for _, c := range []struct {
		token string
		f     Failure
	}{
		{token, Failure{Step: "explode", Error: "TypeError"}},
		{token, Failure{Error: "TypeError"}},
		{strings.Repeat("A", 22), Failure{Step: "show", Error: "TypeError"}},
		{"short", Failure{Step: "show", Error: "TypeError"}},
	} {
		if err := e.svc.HandlerFailed(ctx, c.token, c.f); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case id := <-changed:
		t.Fatalf("a refused report told user %d", id)
	case <-time.After(100 * time.Millisecond):
	}
	if rs := e.rows(m, e.user); rs[0].Handler != want {
		t.Fatalf("a refused report was kept: %+v", rs[0])
	}

	// The receipt names the build; one that is not a build changes nothing.
	if err := e.svc.Receipt(ctx, token, "not a build!"); err != nil {
		t.Fatal(err)
	}
	told("the receipt")
	if dv := e.deviceState(d.ID); dv.WorkerBuild != "mabc123" || dv.State != store.DeviceReceiving {
		t.Fatalf("after a receipt with no build: %+v", dv)
	}
	// The same receipt again (the worker tries once more) changes nothing,
	// and nobody is told.
	if err := e.svc.Receipt(ctx, token, "mnew456"); err != nil {
		t.Fatal(err)
	}
	if dv := e.deviceState(d.ID); dv.WorkerBuild != "mabc123" || dv.WorkerSeenAt != at {
		t.Fatalf("after the receipt again: %+v", dv)
	}
	select {
	case id := <-changed:
		t.Fatalf("the receipt again told user %d", id)
	case <-time.After(100 * time.Millisecond):
	}
	// A report after the receipt is kept as before it.
	if err := e.svc.HandlerFailed(ctx, token, Failure{Build: "mnew456", Step: "withdrawn", Error: "TypeError"}); err != nil {
		t.Fatal(err)
	}
	told("a report after the receipt")
	if rs := e.rows(m, e.user); rs[0].Handler.Step != "withdrawn" || rs[0].Status != store.DeliveryReceived {
		t.Fatalf("a report after the receipt: %+v", rs[0])
	}
	if dv := e.deviceState(d.ID); dv.WorkerBuild != "mnew456" {
		t.Fatalf("the report's build: %+v", dv)
	}

	var off *Service // push off: nothing, no error
	if err := off.HandlerFailed(ctx, token, Failure{Step: "show"}); err != nil {
		t.Fatal(err)
	}
}

func TestReportCleaning(t *testing.T) {
	for in, want := range map[string]string{
		"TypeError": "TypeError", "NotAllowedError": "NotAllowedError", strings.Repeat("E", 40): strings.Repeat("E", 40),
		"": "Error", strings.Repeat("E", 41): "Error", "Type Error": "Error", "Error1": "Error", "Erreur\u00e9": "Error", "<b>": "Error",
	} {
		if got := errorName(in); got != want {
			t.Errorf("errorName(%q) = %q, want %q", in, got, want)
		}
	}
	for _, c := range []struct {
		in   string
		max  int
		want string
	}{
		{"x is not a function", 200, "x is not a function"},
		{"  line one\n\tline two\r\n", 200, "line one line two"},
		{"a\u2028b\u0000c", 200, "a b c"},
		{"right\u202eto left", 200, "rightto left"},
		{strings.Repeat("é", 300), 200, strings.Repeat("é", 200)},
		{"abc def", 4, "abc"}, // no room for " d": no trailing space
		{"abc def", 5, "abc d"},
		{"bad \xff byte", 200, "bad \ufffd byte"},
		{"", 200, ""},
	} {
		if got := oneLine(c.in, c.max); got != c.want {
			t.Errorf("oneLine(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
		}
	}
	for _, step := range []string{"receipt", "parse", "show", "actions", "image", "badge", "withdrawn", "click"} {
		if !handlerSteps[step] {
			t.Errorf("%s is a step", step)
		}
	}
	if len(handlerSteps) != 8 {
		t.Errorf("%d steps", len(handlerSteps))
	}
}
