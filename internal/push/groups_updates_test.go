// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Quiet updates (DESIGN 5): at most one per group per device every
// updatesEvery, always ending with the final count; none on WebKit; none
// after the device said the notification was closed. Each fails on
// 1.0.0-rc.6, which pushed all 375 as alerts.

// lastOf is the last push of a group to a device.
func lastOf(ps []Payload, groupSeq int64) Payload {
	var out Payload
	for _, p := range ps {
		if gd := p.Notification.Data.Skirl.Group; gd != nil && gd.Seq == groupSeq {
			out = p
		}
	}
	return out
}

// The incident's burst, compressed: 375 repeats with one title and 375
// texts in two minutes, to four devices. Each is alerted once; Chromium's
// get at most 9 quiet updates, Firefox at most 3 (one a minute), the
// iPhone none; the last push to each that may be updated carries 375 and
// the newest text.
func TestBurstOf375IsOneAlertAndAFewUpdates(t *testing.T) {
	g := newGroupEnv(t)
	g.start()
	bob := g.member("bob", true)
	android := g.deviceAs(g.user, uaChromeAndroid, "Android")
	mac := g.deviceAs(g.user, uaChromeMac, "macOS")
	firefox := g.deviceAs(bob, uaFirefoxLinux, "Linux")
	iphone := g.deviceAs(bob, uaIPhoneApp, "iOS")
	first := g.send("Integrity checksum changed.", "File /etc/file1", 3)
	var last *store.Message
	for i := 2; i <= 375; i++ {
		g.wait(320 * time.Millisecond)
		last = g.send("Integrity checksum changed.", "File /etc/file"+strconv.Itoa(i), 3)
	}
	g.wait(firefoxUpdateEvery) // the trailing updates, Firefox's the latest
	taken := g.taken()
	total := 0
	for _, c := range []struct {
		d          store.Device
		maxUpdates int
	}{{android, 9}, {mac, 9}, {firefox, 3}, {iphone, 0}} {
		ps := taken[c.d.ID]
		total += len(ps)
		alerts, updates := alertsAndUpdates(ps, first.Group.Seq)
		t.Logf("%s (%s): %d pushes for 375 messages: %d alert, %d updates", c.d.UserAgent[:24], engineOf(c.d), len(ps), alerts, updates)
		if alerts != 1 || updates > c.maxUpdates || len(ps) != alerts+updates {
			t.Errorf("%s: %d alerts and %d updates, want 1 and at most %d", engineOf(c.d), alerts, updates, c.maxUpdates)
		}
		if c.maxUpdates == 0 {
			if updates != 0 {
				t.Errorf("WebKit was sent updates")
			}
			if rows := g.groupRows(first.Group.Seq, c.d.ID); rows["skipped/grouped"] != 374 {
				t.Errorf("WebKit's repeats: %v, want 374 skipped as grouped", rows)
			}
			continue
		}
		if updates == 0 {
			continue
		}
		p := lastOf(ps, first.Group.Seq)
		n := p.Notification
		gd := n.Data.Skirl.Group
		if gd.Count != 375 || !gd.Update || n.Title != "×375 Integrity checksum changed." || n.Body != last.Body ||
			n.Tag != Tag(g.topic.ID, first.ID) || !n.Silent || n.Data.Skirl.ID != last.ID || n.Navigate != "https://notify.example.com/m/"+last.ID {
			t.Errorf("%s: the last update %+v", engineOf(c.d), n)
		}
		for _, h := range g.headersTo(c.d.ID)[1:] {
			if ttl, _ := strconv.Atoi(h["TTL"]); h["Urgency"] != "low" || ttl > int(updateTTL/time.Second) || h["Topic"] != "" {
				t.Errorf("%s: an update's headers %v", engineOf(c.d), h)
			}
		}
	}
	t.Logf("in all %d pushes for 375 messages to 4 devices (1.0.0-rc.6: 1500)", total)
	// Every message is still there, each with a line on every device.
	if rs := g.rows(last, g.user); len(rs) != 2 {
		t.Fatalf("the last message's lines: %+v", rs)
	}
}

// A burst that stops gets its final update within updatesEvery of its
// last push, with the newest text and the count then; not before.
func TestBurstThatStopsGetsItsFinalUpdate(t *testing.T) {
	g := newGroupEnv(t)
	g.start()
	d := g.deviceAs(g.user, uaChromeAndroid, "Android")
	first := g.send("Upstream unreachable", "try 1", 4)
	g.wait(time.Second)
	g.send("Upstream unreachable", "try 2", 4)
	g.wait(time.Second)
	third := g.send("Upstream unreachable", "try 3", 4)
	if n := len(g.taken()[d.ID]); n != 1 {
		t.Fatalf("%d pushes within the first 15 s, want the alert only", n)
	}
	g.wait(UpdateEvery - 3*time.Second)
	if n := len(g.taken()[d.ID]); n != 1 {
		t.Fatalf("%d pushes before 15 s after the alert", n)
	}
	g.wait(time.Second) // 15 s after the alert
	ps := g.taken()[d.ID]
	if len(ps) != 2 {
		t.Fatalf("%d pushes, want the alert and the final update", len(ps))
	}
	n := ps[1].Notification
	if gd := n.Data.Skirl.Group; gd == nil || !gd.Update || gd.Count != 3 || n.Body != "try 3" || n.Data.Skirl.ID != third.ID ||
		n.Tag != Tag(g.topic.ID, first.ID) || n.Title != "×3 Upstream unreachable" {
		t.Fatalf("the final update: %+v", n)
	}
	// It was the newest repeat's own line, turned from skipped to sent.
	if rs := g.rows(third, g.user); rs[0].Status != store.DeliverySent || !rs[0].Grouped {
		t.Fatalf("its line: %+v", rs[0])
	}
	g.wait(time.Hour)
	if n := len(g.taken()[d.ID]); n != 2 {
		t.Fatalf("%d pushes after the group ended", n)
	}
}

// A restart in the middle of a burst loses no trailing update: the new
// service reads back what each device was pushed and owes it the count.
func TestRestartMidBurstStillSendsTheFinalCount(t *testing.T) {
	g := newGroupEnv(t)
	g.start()
	d := g.deviceAs(g.user, uaChromeAndroid, "Android")
	first := g.send("Queue backed up", "1200 jobs", 3)
	for i := range 4 {
		g.wait(2 * time.Second)
		g.send("Queue backed up", strconv.Itoa(1300+i*100)+" jobs", 3)
	}
	// Stopped with the trailing update owed (the alert 8 s ago).
	g.svc.Stop()
	if n := len(g.taken()[d.ID]); n != 1 {
		t.Fatalf("%d pushes before the restart", n)
	}
	g.svc = New(g.svc.cfg)
	// A new process signs a VAPID token of its own, as at any restart;
	// what this test is about is the update, not how often Apple sees a
	// new token (helpers_test.go, checkRefresh).
	g.fake.mu.Lock()
	g.fake.tokens = map[string]seenToken{}
	g.fake.mu.Unlock()
	g.start()
	g.wait(UpdateEvery)
	ps := g.taken()[d.ID]
	if len(ps) != 2 || ps[1].Notification.Data.Skirl.Group.Count != 5 || ps[1].Notification.Body != "1600 jobs" ||
		ps[1].Notification.Tag != Tag(g.topic.ID, first.ID) {
		t.Fatalf("after the restart: %d pushes, last %+v", len(ps), ps[len(ps)-1].Notification)
	}
	// And the group goes on from what the store says.
	g.wait(UpdateEvery)
	g.send("Queue backed up", "1700 jobs", 3)
	ps = g.taken()[d.ID]
	if a, u := alertsAndUpdates(ps, first.Group.Seq); a != 1 || u != 2 || ps[2].Notification.Data.Skirl.Group.Count != 6 {
		t.Fatalf("after the restart: %d alerts, %d updates", a, u)
	}
}

// A notification the person closed gets no more updates until the group
// ends; the next group alerts afresh. A close report is kept once, and is
// awaited only for a delivery of a group's message not closed yet.
func TestClosedNotificationGetsNoMoreUpdates(t *testing.T) {
	g := newGroupEnv(t)
	g.start()
	ctx := context.Background()
	d := g.deviceAs(g.user, uaChromeAndroid, "Android")
	other := g.deviceAs(g.user, uaChromeMac, "macOS")
	first := g.send("Certificate expires soon", "7 days", 3)
	g.wait(20 * time.Second)
	g.send("Certificate expires soon", "7 days", 3)
	token := lastOf(g.taken()[d.ID], first.Group.Seq).Notification.Data.Skirl.Receipt
	if !g.svc.AwaitedClose(ctx, token) || g.svc.AwaitedClose(ctx, "AAAAAAAAAAAAAAAAAAAAAA") {
		t.Fatal("awaited: the token of the shown update, and no unknown one")
	}
	if err := g.svc.Closed(ctx, token); err != nil {
		t.Fatal(err)
	}
	if g.svc.AwaitedClose(ctx, token) {
		t.Fatal("a close report sent again is awaited")
	}
	for range 6 {
		g.wait(20 * time.Second)
		g.send("Certificate expires soon", "7 days", 3)
	}
	g.wait(time.Minute)
	if a, u := alertsAndUpdates(g.taken()[d.ID], first.Group.Seq); a != 1 || u != 1 {
		t.Fatalf("after it was closed: %d alerts, %d updates; want nothing more", a, u)
	}
	if _, u := alertsAndUpdates(g.taken()[other.ID], first.Group.Seq); u != 7 {
		t.Fatalf("the other device: %d updates, want 7: closing on one is for that one", u)
	}
	var closedAt int64
	if err := g.raw().QueryRow(`SELECT count(*) FROM delivery_groups WHERE closed_at > 0`).Scan(&closedAt); err != nil || closedAt != 1 {
		t.Fatalf("%d closed rows, %v", closedAt, err)
	}
	// Quiet for longer than the quiet time: the next is a new group.
	g.wait(16 * time.Minute)
	next := g.send("Certificate expires soon", "6 days", 3)
	if next.Group.Seq == first.Group.Seq {
		t.Fatal("no new group after the quiet time")
	}
	ps := g.taken()[d.ID]
	if a, _ := alertsAndUpdates(ps, next.Group.Seq); a != 1 || ps[len(ps)-1].Notification.Title != "Certificate expires soon" {
		t.Fatalf("the next group: %d alerts, %+v", a, ps[len(ps)-1].Notification)
	}
}

// Firefox's updates go at most once a minute, with the Topic header on
// Mozilla's push service only (unit: the wire sends what it is given).
func TestTopicHeaderOnTheWire(t *testing.T) {
	e := newEnv(t)
	_, sub := e.device(e.user)
	ep, _ := e.svc.checkEP(sub.endpoint)
	keys, _ := CheckKeys(sub.p256dh(), sub.authKey())
	resp, err := e.svc.send(context.Background(), ep, keys, e.keys, "https://notify.example.com", []byte(`{}`), 60, "low", "skirlg42")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := e.fake.next(t).header.Get("Topic"); got != "skirlg42" {
		t.Fatalf("Topic %q", got)
	}
}
