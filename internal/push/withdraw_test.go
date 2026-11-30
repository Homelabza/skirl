// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Browsers as their devices register (the server stores the User-Agent
// and the web app's platform, which is the system).
var (
	uaChromeMac      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	uaEdgeWindows    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36 Edg/142.0.0.0"
	uaChromeAndroid  = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Mobile Safari/537.36"
	uaSamsung        = "Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/28.0 Chrome/130.0.0.0 Mobile Safari/537.36"
	uaHeadless       = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/142.0.0.0 Safari/537.36"
	uaFirefoxLinux   = "Mozilla/5.0 (X11; Linux x86_64; rv:145.0) Gecko/20100101 Firefox/145.0"
	uaFirefoxAndroid = "Mozilla/5.0 (Android 15; Mobile; rv:145.0) Gecko/145.0 Firefox/145.0"
	uaSafariMac      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"
	uaIPhoneApp      = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148"
	uaChromeIPhone   = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/142.0.0.0 Mobile/15E148 Safari/604.1"
)

func TestWithdrawable(t *testing.T) {
	for _, c := range []struct {
		name, platform, ua string
		want               bool
	}{
		{"Chrome on a Mac", "macOS", uaChromeMac, true},
		{"Edge on Windows", "Windows", uaEdgeWindows, true},
		{"Chrome on Android", "Android", uaChromeAndroid, true},
		{"Samsung Internet", "Android", uaSamsung, true},
		{"headless Chromium", "Linux", uaHeadless, true},
		{"Firefox on Linux", "Linux", uaFirefoxLinux, true},
		{"Firefox on Android", "Android", uaFirefoxAndroid, true},
		{"Safari on a Mac", "macOS", uaSafariMac, false},
		{"iPhone Home Screen app", "iOS", uaIPhoneApp, false},
		{"iPad, which says it is a Mac", "iPadOS", uaSafariMac, false},
		{"Chrome on an iPhone (Safari's engine)", "iOS", uaChromeIPhone, false},
		{"a Chrome name on iOS", "iOS", uaChromeMac, false},
		{"unknown", "Unknown", "curl/8.5.0", false},
		{"none", "", "", false},
	} {
		d := store.Device{Kind: store.DeviceWebPush, Platform: c.platform, UserAgent: c.ua, State: store.DeviceReceiving}
		if got := Withdrawable(d); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	failing := store.Device{Kind: store.DeviceWebPush, Platform: "macOS", UserAgent: uaChromeMac, State: store.DeviceFailing}
	if Withdrawable(failing) {
		t.Error("a failing device")
	}
}

// deviceAs registers a device of this browser and system.
func (e *env) deviceAs(platform, ua string) (store.Device, string) {
	e.t.Helper()
	d, sub := e.device(e.user)
	d.Platform, d.UserAgent = platform, ua
	if _, err := e.st.RegisterDevice(context.Background(), &d, MaxDevices); err != nil {
		e.t.Fatal(err)
	}
	return d, strings.TrimPrefix(sub.endpoint, e.fake.URL)
}

// A withdrawal is Skirl's own small JSON (no declarative notification
// for a browser to show), kept as long as a notification may still be on
// its way, with no delivery row and no change to the device but a gone
// push registration.
func TestWithdrawal(t *testing.T) {
	e := newEnv(t)
	e.start()
	ctx := context.Background()
	chrome, chromePath := e.deviceAs("macOS", uaChromeMac)
	safari, _ := e.deviceAs("macOS", uaSafariMac)
	firefox, firefoxPath := e.deviceAs("Android", uaFirefoxAndroid)
	before := e.deviceState(chrome.ID)
	at := e.clock.Now().Unix()
	e.svc.Withdraw(e.topic, "backup", store.EventClear, at, []store.Device{chrome, safari, firefox})
	got := map[string]received{}
	for range 2 {
		r := e.fake.next(t)
		got[r.path] = r
	}
	e.fake.none(t, 50*time.Millisecond)
	want := fmt.Sprintf(`{"skirl":{"v":1,"withdraw":[{"tag":"t%d:backup","time":%d,"why":"cleared"}]}}`, e.topic.ID, at)
	for _, path := range []string{chromePath, firefoxPath} {
		r, ok := got[path]
		if !ok || string(r.raw) != want {
			t.Fatalf("%s: %s, want %s", path, r.raw, want)
		}
		if r.header.Get("TTL") != "259200" || r.header.Get("Urgency") != "normal" {
			t.Fatalf("headers %v", r.header)
		}
	}
	if err := e.svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if row, err := e.st.DeliveryByID(ctx, 1); !errors.Is(err, store.ErrNotFound) { // the first row there would be
		t.Fatalf("a delivery row: %+v %v", row, err)
	}
	if after := e.deviceState(chrome.ID); after.State != before.State || after.LastSentAt != before.LastSentAt {
		t.Fatalf("device changed: %+v", after)
	}

	// 410: the device is failing, as after any push; 503: tried again.
	e.fake.answer(chromePath, 410)
	e.fake.answer(firefoxPath, 503)
	e.svc.Withdraw(e.topic, "backup", store.EventDelete, at, []store.Device{chrome, firefox})
	e.fake.next(t)
	e.fake.next(t)
	e.waitFor("failing", func() bool { return e.deviceState(chrome.ID).State == store.DeviceFailing })
	if w := e.clock.fire(t); w != retryDelays[0] {
		t.Fatalf("retried after %s", w)
	}
	if r := e.fake.next(t); r.path != firefoxPath || !strings.Contains(string(r.raw), `"why":"deleted"`) {
		t.Fatalf("retry %s %s", r.path, r.raw)
	}
	// A failing device gets none.
	e.svc.Withdraw(e.topic, "backup", store.EventDelete, at, []store.Device{e.deviceState(chrome.ID)})
	e.fake.none(t, 50*time.Millisecond)
}

// The withdrawn sequences go first when a push does not fit, the oldest
// first, before the body is cut.
func TestFitDropsWithdrawnFirst(t *testing.T) {
	var w []Withdrawn
	for i := range maxWithdrawn {
		w = append(w, Withdrawn{Tag: Tag(int64(i), strings.Repeat("s", 64)), Time: 1_795_600_000, Why: WhyDeleted})
	}
	m := msg("t", "", "")
	p := MessagePayload(m, "https://notify.example.com", strings.Repeat("r", 22), 3)
	p.Notification.Data.Skirl.Withdrawn = w
	room := MaxPlaintext - len(encode(&p))
	// A body that fits only without the two oldest.
	m.Body = strings.Repeat("b", room+2*len(`{"tag":"t0:`+strings.Repeat("s", 64)+`","time":1795600000,"why":"deleted"},`)-10)
	p = MessagePayload(m, "https://notify.example.com", strings.Repeat("r", 22), 3)
	p.Notification.Data.Skirl.Withdrawn = w
	if _, err := Fit(&p); err != nil {
		t.Fatal(err)
	}
	got := p.Notification.Data.Skirl.Withdrawn
	if p.Notification.Body != m.Body || len(got) != maxWithdrawn-2 || got[0].Tag != w[0].Tag {
		t.Fatalf("body cut %v, %d withdrawn kept", p.Notification.Body != m.Body, len(got))
	}
	// A body too long anyway: all go, then the body is cut.
	m.Body = strings.Repeat("b", 4096)
	p = MessagePayload(m, "https://notify.example.com", strings.Repeat("r", 22), 3)
	p.Notification.Data.Skirl.Withdrawn = w
	if _, err := Fit(&p); err != nil || len(p.Notification.Data.Skirl.Withdrawn) != 0 || !strings.HasSuffix(p.Notification.Body, "…") {
		t.Fatalf("%v, %d withdrawn kept", err, len(p.Notification.Data.Skirl.Withdrawn))
	}
}

// The tag names the topic by its id (never reused), so two topics with the
// same sequence id, or a topic made again under the same name, do not
// replace each other's notifications.
func TestTagIsTopicScoped(t *testing.T) {
	m := msg("t", "b", "")
	m.TopicID, m.SequenceID = 7, "backup"
	p, _ := fit(t, m)
	if p.Notification.Tag != "t7:backup" {
		t.Fatalf("tag %q", p.Notification.Tag)
	}
	m.SequenceID = "" // its own id
	if p, _ = fit(t, m); p.Notification.Tag != "t7:"+m.ID {
		t.Fatalf("tag %q", p.Notification.Tag)
	}
}

// A push after a delete or a clear carries what went, so the worker closes
// those notifications while it shows the new one: on Safari and an iPhone
// no withdrawal is sent, and this is how they hear of it.
func TestLaterPushCarriesWithdrawals(t *testing.T) {
	e := newEnv(t)
	e.start()
	e.device(e.user)
	gone := e.publish("Backup failed", "disk full", 3)
	e.fake.next(t)
	now := e.clock.Now().Unix()
	ctx := context.Background()
	for _, ev := range []string{store.EventClear, store.EventDelete} {
		if err := e.st.InsertMessage(ctx, &store.Message{ID: "ev" + ev[8:], WorkspaceID: e.ws, TopicID: e.topic.ID, Time: now,
			Expires: now + 86400, SequenceID: gone.ID, Event: ev}); err != nil {
			t.Fatal(err)
		}
	}
	e.publish("Backup ran", "ok", 3)
	var p struct {
		Notification struct {
			Data struct {
				Skirl struct {
					Withdrawn []map[string]any `json:"withdrawn"`
				} `json:"skirl"`
			} `json:"data"`
		} `json:"notification"`
	}
	r := e.fake.next(t)
	if err := json.Unmarshal(r.raw, &p); err != nil {
		t.Fatal(err)
	}
	w := p.Notification.Data.Skirl.Withdrawn
	if len(w) != 1 || w[0]["tag"] != Tag(e.topic.ID, gone.ID) || w[0]["why"] != "deleted" || w[0]["time"] != float64(now) {
		t.Fatalf("withdrawn %v in %s", w, r.raw)
	}
}
