// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// The scenes of TestDiagnosticsSaysWhatTheListsSay (diagnostics_agree_test.go):
// a server put through its store in each state the Diagnostics page shows.

// serverBuild is the scenes' build of the web app: a device whose worker
// names another needs to open Skirl once to update.
const serverBuild = "b2"

type scene struct {
	t        *testing.T
	hs       *harness
	ctx      context.Context
	topic    store.Topic
	n        int
	refusals []diagnostics.Refusal
	// requests: what the request limit refused (nil: the server's own count).
	requests *diagnostics.RequestRefusals
	keys     error
	// down: the push services that do not answer, and how.
	down    map[string]error
	private string
}

func newScene(t *testing.T) *scene {
	t.Helper()
	sc := &scene{t: t, ctx: context.Background(), down: map[string]error{}}
	sc.hs = newHarness(t, withDiagnostics(func(c *diagnostics.Config) {
		// Reach answers without a connection: no test reaches a push service.
		c.Reach = func(_ context.Context, host string) error { return sc.down[host] }
		c.ReachError = func(err error) string { return err.Error() }
		c.Hosts, c.WorkerBuild = push.ReachHosts, serverBuild
		c.Private = func() string { return sc.private }
		c.CheckKeys = func(context.Context) error { return sc.keys }
		c.Refusals = func() []diagnostics.Refusal { return sc.refusals }
		c.Requests = func() diagnostics.RequestRefusals {
			if sc.requests != nil {
				return *sc.requests
			}
			return sc.hs.h.RequestRefusals()
		}
		c.Proxy = func() diagnostics.ProxyTrust { // as internal/server wires it
			v := sc.hs.h.settings.Get()
			return diagnostics.ProxyTrust{Enabled: v.ProxyEnabled, Trusted: v.ProxyTrusted}
		}
	}))
	topic, _, err := sc.hs.store.CreateTopic(sc.ctx, store.Topic{WorkspaceID: sc.hs.ws, Name: "alerts", CreatedAt: testNow.Unix() - 30*86400}, 0)
	if err != nil {
		t.Fatal(err)
	}
	sc.topic = topic
	return sc
}

// run stores a run, as the wizard (Asked) or the schedule (Unattended)
// leaves one; what each scene does after it is what the page must show.
func (sc *scene) run(scope diagnostics.Scope) {
	sc.t.Helper()
	if _, err := sc.hs.h.diagnostics.Run(sc.ctx, scope); err != nil {
		sc.t.Fatal(err)
	}
}

func (sc *scene) must(err error) {
	sc.t.Helper()
	if err != nil {
		sc.t.Fatal(err)
	}
}

// person is a member, signed in once unless never.
func (sc *scene) person(name string, signedIn bool) store.User {
	sc.t.Helper()
	u, _ := sc.hs.member(name, auth.NewUser{})
	if signedIn {
		sc.hs.session(name)
	}
	return u
}

// device registers one for u, made a week ago; tied to a sign-in unless
// it was set up before 1.0.0-test.12 (untied).
func (sc *scene) device(u store.User, label, platform string, untied bool) *store.Device {
	sc.t.Helper()
	sc.n++
	// Its maker's push service: Apple's on an iPhone, Mozilla's for Firefox.
	endpoint := fmt.Sprintf("https://fcm.googleapis.com/fcm/send/%d", sc.n)
	switch {
	case platform == "iOS":
		endpoint = fmt.Sprintf("https://web.push.apple.com/%d", sc.n)
	case strings.HasPrefix(label, "Firefox"):
		endpoint = fmt.Sprintf("https://updates.push.services.mozilla.com/wpush/v2/%d", sc.n)
	}
	d := &store.Device{WorkspaceID: sc.hs.ws, UserID: u.ID, Label: label, Platform: platform, Origin: local,
		Endpoint: endpoint, P256dh: "p", Auth: "a",
		CreatedAt: testNow.Unix() - 7*86400, LastSeenAt: testNow.Unix() - 7*86400}
	if !untied {
		d.SessionHash = fmt.Sprintf("session-%d", sc.n)
		sc.must(sc.hs.store.CreateSession(sc.ctx, store.Session{IDHash: d.SessionHash, UserID: u.ID, CreatedAt: d.CreatedAt,
			ExpiresAt: testNow.Unix() + 30*86400, Kind: store.SessionBrowser}))
	}
	_, err := sc.hs.store.RegisterDevice(sc.ctx, d, 20)
	sc.must(err)
	return d
}

// message is published ago seconds before now.
func (sc *scene) message(ago int64) *store.Message {
	sc.t.Helper()
	sc.n++
	m := &store.Message{ID: fmt.Sprintf("msg%09d", sc.n), WorkspaceID: sc.hs.ws, TopicID: sc.topic.ID, Time: testNow.Unix() - ago,
		Expires: testNow.Unix() + 86400, Title: "Backup", Body: "Nightly backup finished"}
	sc.must(sc.hs.store.InsertMessage(sc.ctx, m))
	return m
}

// deliver sends m (nil: a test notification) to d ago seconds before now,
// as the push service would end it: queued, sent, received (its worker
// naming build), failed or skipped with reason. It returns the receipt.
func (sc *scene) deliver(m *store.Message, d *store.Device, status, reason, build string, ago int64) string {
	sc.t.Helper()
	sc.n++
	at := testNow.Unix() - ago
	hash := fmt.Sprintf("receipt-%d", sc.n)
	row := &store.Delivery{DeviceID: d.ID, Status: store.DeliveryQueued, ReceiptHash: hash, CreatedAt: at}
	if status == store.DeliverySkipped {
		row.Status, row.Reason = status, reason
	}
	if m != nil {
		row.MessageSeq = m.Seq
	}
	sc.must(sc.hs.store.CreateDeliveries(sc.ctx, []*store.Delivery{row}))
	if status == store.DeliveryQueued || status == store.DeliverySkipped {
		return hash
	}
	sc.must(sc.hs.store.DeliverySent(sc.ctx, row, at))
	switch status {
	case store.DeliveryReceived:
		_, err := sc.hs.store.ReceiveDelivery(sc.ctx, hash, at, build)
		sc.must(err)
	case store.DeliveryFailed:
		sc.must(sc.hs.store.DeliveryFailed(sc.ctx, row.ID, 5, reason))
		if push.CountsAgainstDevice(reason) {
			sc.must(sc.hs.store.DeviceFailed(sc.ctx, d.ID, at, reason))
		}
	}
	return hash
}

// seen is what a browser of u reported, an hour ago.
func (sc *scene) seen(u store.User, platform, state string) {
	sc.t.Helper()
	_, err := sc.hs.store.SeeClient(sc.ctx, store.ClientSeen{WorkspaceID: sc.hs.ws, UserID: u.ID, Platform: platform, Push: state,
		SeenAt: testNow.Unix() - 3600}, 0)
	sc.must(err)
}

func (sc *scene) admin() store.User { return sc.hs.admin }

// The scenes: each card's every state the lists below it can show. Each
// stores a run first (the wizard's, Check again or the schedule's),
// then changes what Skirl holds, as people use it until the next run.
var scenes = []struct {
	name  string
	build func(sc *scene)
}{
	{"a fresh server, its first scheduled run", func(sc *scene) { sc.run(diagnostics.Unattended) }},
	{"the owner's walk-through: the wizard's run, then a device, its tests and five messages", func(sc *scene) {
		sc.run(diagnostics.Asked)
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		sc.deliver(nil, mac, store.DeliveryReceived, "", serverBuild, 600) // turning notifications on
		sc.deliver(nil, mac, store.DeliveryReceived, "", serverBuild, 540) // Send a test
		for i := range 5 {
			sc.deliver(sc.message(int64(300-i*60)), mac, store.DeliveryReceived, "", serverBuild, int64(300-i*60))
		}
	}},
	{"a burst of alerts: Skirl's own pages were refused (RC6)", func(sc *scene) {
		sc.run(diagnostics.Asked)
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		for i := range 9 {
			sc.deliver(sc.message(int64(600-i*60)), mac, store.DeliveryReceived, "", serverBuild, int64(600-i*60))
		}
		sc.requests = &diagnostics.RequestRefusals{Kinds: map[string]int{diagnostics.RefusedReads: 118, diagnostics.RefusedAddress: 2},
			Sources: []diagnostics.RefusedSource{{Kind: diagnostics.RefusedReads, Person: "admin", Count: 118},
				{Kind: diagnostics.RefusedAddress, Addr: "203.0.113.9", Count: 2}}}
	}},
	{"people with no device receiving", func(sc *scene) {
		sc.run(diagnostics.Asked)
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		sc.seen(sc.person("sam", true), "Safari on iOS", store.PushNotInstalled)
		sc.person("lee", false)
		sc.person("bob", true)
		sc.seen(sc.person("kim", true), "Chrome on Windows", store.PushOn)
		// RC1, item 7: what their browsers reported, in every other state;
		// max's is the walk-through's sam, off in Chrome on macOS.
		sc.seen(sc.person("max", true), "Chrome on macOS", store.PushOff)
		sc.seen(sc.person("noor", true), "Firefox on Windows", store.PushBlocked)
		sc.seen(sc.person("eli", true), "Browser on Linux", store.PushUnsupported)
		sc.seen(sc.person("joy", true), "Chrome on Android", store.PushInsecure)
		priya := sc.device(sc.person("priya", true), "Firefox on Linux", "Linux", false)
		ann := sc.device(sc.person("ann", true), "Pixel 8", "Android", false)
		sc.must(sc.hs.store.SetDeviceState(sc.ctx, ann.ID, store.DeviceFailing, push.ReasonGone))
		m := sc.message(900)
		sc.deliver(m, mac, store.DeliverySkipped, push.ReasonMuted, "", 900)
		sc.deliver(m, priya, store.DeliverySkipped, push.ReasonMuted, "", 900)
		sc.deliver(m, ann, store.DeliverySkipped, push.ReasonDeviceFailing, "", 900)
		sc.deliver(nil, mac, store.DeliveryReceived, "", serverBuild, 86400*3) // older than the day
	}},
	{"a device not receiving beside one that is", func(sc *scene) {
		sc.run(diagnostics.Asked)
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		phone := sc.device(sc.admin(), "Pixel 8", "Android", false)
		m := sc.message(1200)
		sc.deliver(m, mac, store.DeliveryReceived, "", serverBuild, 1200)
		sc.deliver(m, phone, store.DeliveryFailed, push.ReasonRefused+": 410", "", 1200)
		sc.must(sc.hs.store.SetDeviceState(sc.ctx, phone.ID, store.DeviceFailing, push.ReasonGone))
	}},
	{"Skirl's code failed on a device, and the server could not reach the push service", func(sc *scene) {
		sc.run(diagnostics.Asked)
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		ann := sc.device(sc.person("ann", true), "Safari on iPhone", "iOS", false)
		sc.deliver(sc.message(7200), ann, store.DeliveryReceived, "", "b1", 7200)
		receipt := sc.deliver(sc.message(3600), ann, store.DeliverySent, "", "", 3600)
		_, err := sc.hs.store.HandlerFailed(sc.ctx, receipt, store.WorkerError{Step: "badge", Error: "TypeError",
			Message: "setAppBadge is not a function", At: testNow.Unix() - 3500}, serverBuild)
		sc.must(err)
		m := sc.message(600)
		sc.deliver(m, mac, store.DeliveryReceived, "", serverBuild, 600)
		sc.deliver(m, ann, store.DeliveryFailed, push.ReasonNetwork, "", 600)
	}},
	{"devices that need a test, and one given up at a restart", func(sc *scene) {
		sc.run(diagnostics.Asked)
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		laptop := sc.device(sc.person("ann", true), "Firefox on Windows", "Windows", false)
		tablet := sc.device(sc.person("bob", true), "Chrome on Android", "Android", false)
		sc.deliver(sc.message(31*86400), laptop, store.DeliveryReceived, "", serverBuild, 31*86400) // nothing confirmed for 30 days
		sc.deliver(sc.message(3*86400), tablet, store.DeliveryReceived, "", serverBuild, 3*86400)
		sc.deliver(sc.message(2*86400), tablet, store.DeliveryFailed, push.ReasonRefused+": 403", "", 2*86400) // failed since
		m := sc.message(1800)
		sc.deliver(m, mac, store.DeliveryReceived, "", serverBuild, 1800)
		sc.deliver(m, laptop, store.DeliverySent, "", "", 1800)
		sc.deliver(m, tablet, store.DeliveryFailed, push.ReasonRestarted, "", 1800)
	}},
	{"devices that need Skirl opened once, and messages nobody was sent", func(sc *scene) {
		sc.run(diagnostics.Asked)
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		old := sc.device(sc.person("lee", true), "Old laptop", "Linux", true)
		behind := sc.device(sc.person("ann", true), "Edge on Windows", "Windows", false)
		m := sc.message(2 * 86400)
		sc.deliver(m, mac, store.DeliveryReceived, "", serverBuild, 2*86400)
		sc.deliver(m, old, store.DeliveryReceived, "", serverBuild, 2*86400)
		sc.deliver(m, behind, store.DeliveryReceived, "", "b1", 2*86400)
		sc.message(600) // to a topic with no subscriber's device
		sc.message(300)
	}},
	{"every server check that can warn does: data folder, proxies, push keys, Apple, an admin's tool", func(sc *scene) {
		sc.private = "In /data, readable by other users: . is drwxr-xr-x, owned by uid 0 (Skirl runs as uid 65532)."
		sc.down["web.push.apple.com"] = errors.New("no answer within 5 seconds")
		sc.run(diagnostics.Asked)
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		sc.hs.setProxyTrust(true, "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")
		sc.keys = errors.New("the stored public key does not match the private key")
		sc.refusals = []diagnostics.Refusal{{Topic: "docker", Admin: "admin", Count: 12, Last: testNow.Unix() - 120}}
		sc.requests = &diagnostics.RequestRefusals{Kinds: map[string]int{diagnostics.RefusedToken: 40},
			Sources: []diagnostics.RefusedSource{{Kind: diagnostics.RefusedToken, Person: "ann", Token: "backup", Count: 40}}}
		ann := sc.device(sc.person("ann", true), "Pixel 8", "Android", false)
		m := sc.message(900)
		sc.deliver(m, mac, store.DeliveryReceived, "", serverBuild, 900)
		sc.deliver(m, ann, store.DeliveryReceived, "", serverBuild, 900)
		sc.deliver(sc.message(800), ann, store.DeliveryFailed, push.ReasonNoAccess, "", 800)
	}},
	{"a laptop asleep: sent, not all confirmed, after a scheduled run", func(sc *scene) {
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		laptop := sc.device(sc.admin(), "Firefox on Linux", "Linux", false)
		sc.deliver(sc.message(86400*2), laptop, store.DeliveryReceived, "", serverBuild, 86400*2)
		sc.run(diagnostics.Unattended) // the devices' push services only
		for i := range 3 {
			m := sc.message(int64(1800 - i*600))
			sc.deliver(m, mac, store.DeliveryReceived, "", serverBuild, int64(1800-i*600))
			sc.deliver(m, laptop, store.DeliverySent, "", "", int64(1800-i*600))
		}
		sc.deliver(sc.message(30), mac, store.DeliveryQueued, "", "", 30)
	}},
	{"no push service the devices use answers", func(sc *scene) {
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		sc.deliver(sc.message(86400*2), mac, store.DeliveryReceived, "", serverBuild, 86400*2)
		sc.down["fcm.googleapis.com"] = errors.New("the connection was refused or dropped")
		sc.run(diagnostics.Unattended)
		sc.deliver(sc.message(600), mac, store.DeliveryFailed, push.ReasonNetwork, "", 600)
	}},
	{"no push service answers", func(sc *scene) {
		for _, h := range push.ReachHosts {
			sc.down[h] = errors.New("the name does not resolve")
		}
		sc.run(diagnostics.Asked)
		mac := sc.device(sc.admin(), "Chrome on macOS", "macOS", false)
		sc.deliver(sc.message(86400*2), mac, store.DeliveryReceived, "", serverBuild, 86400*2)
	}},
}

// setProxyTrust sets the proxy settings as an admin would.
func (hs *harness) setProxyTrust(enabled bool, cidrs ...string) {
	hs.t.Helper()
	var prefixes []netip.Prefix
	for _, c := range cidrs {
		prefixes = append(prefixes, netip.MustParsePrefix(c))
	}
	hs.setProxy(ratelimit.Proxy{Enabled: enabled, Trusted: prefixes})
}
