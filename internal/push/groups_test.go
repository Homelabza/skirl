// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Planning a repeat (docs/specs/RC7.md, section 1, "Notifications"): one
// alert per device for a group, the rest grouped. Every test here fails
// on 1.0.0-rc.6, which pushed every message to every device as an alert of
// its own and wrote no delivery_groups rows.

// 375 repeats to 4 devices: one alert per device, and a grouped row for
// every other repeat on each (skipped, or pushed as a quiet update).
func TestRepeatsAlertEachDeviceOnce(t *testing.T) {
	g := newGroupEnv(t)
	g.start()
	bob := g.member("bob", true)
	devices := []store.Device{
		g.deviceAs(g.user, uaChromeAndroid, "Android"), g.deviceAs(g.user, uaChromeMac, "macOS"),
		g.deviceAs(bob, uaFirefoxLinux, "Linux"), g.deviceAs(bob, uaIPhoneApp, "iOS"),
	}
	first := g.send("Integrity checksum changed.", "File /etc/hosts", 3)
	for i := 2; i <= 375; i++ {
		g.wait(320 * time.Millisecond)
		g.send("Integrity checksum changed.", "File /etc/file"+strconv.Itoa(i), 3)
	}
	taken := g.taken()
	for _, d := range devices {
		alerts, _ := alertsAndUpdates(taken[d.ID], first.Group.Seq)
		if alerts != 1 {
			t.Errorf("device %d (%s): %d alerts, want 1", d.ID, engineOf(d), alerts)
		}
		rows := g.groupRows(first.Group.Seq, d.ID)
		if rows["sent"] != 1 || rows["sent"]+rows["sent/grouped"]+rows["skipped/grouped"] != 375 {
			t.Errorf("device %d: rows %v, want one alert and 374 grouped", d.ID, rows)
		}
	}
	// The delivery lines read what the rows say.
	vs, err := g.st.DeliveriesForMessage(context.Background(), g.user.ID, first.Seq+300)
	if err != nil || len(vs) != 2 || !vs[0].Grouped || !vs[1].Grouped {
		t.Fatalf("a repeat's lines: %+v, %v", vs, err)
	}
	if vs := g.rows(first, g.user); len(vs) != 2 || vs[0].Grouped || vs[0].Status != store.DeliverySent {
		t.Fatalf("the first message's lines: %+v", vs)
	}
}

// A mute, quiet hours and the minimum priority apply to each message as
// they do today, each person's to their own devices: a device whose first
// was skipped is alerted by the first repeat it would get, and one
// person's choices change nothing for another.
func TestRepeatsKeepEachPersonsChoices(t *testing.T) {
	g := newGroupEnv(t)
	g.start()
	ctx := context.Background()
	bob := g.member("bob", true)
	carol := g.member("carol", true)
	ann := g.deviceAs(g.user, uaChromeAndroid, "Android")
	bobs := g.deviceAs(bob, uaChromeMac, "macOS")
	carols := g.deviceAs(carol, uaChromeAndroid, "Android")
	// Ann muted the topic, Bob is in his quiet hours, Carol wants 4 and up.
	if err := g.st.SetSubscriptionPush(ctx, g.user.ID, g.topic.ID, g.step.Now().Unix()+60, 1); err != nil {
		t.Fatal(err)
	}
	local := g.step.Now().UTC()
	m0 := local.Hour()*60 + local.Minute()
	q := store.QuietHours{Enabled: true, Start: m0, End: (m0 + 2) % (24 * 60), Days: 0x7f, Timezone: "UTC", MinPriority: 5}
	if err := g.st.SetQuietHours(ctx, bob.ID, q, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.st.SetSubscriptionPush(ctx, carol.ID, g.topic.ID, 0, 4); err != nil {
		t.Fatal(err)
	}
	first := g.send("Disk almost full", "91%", 3)
	if rs := g.rows(first, g.user); rs[0].Reason != ReasonMuted {
		t.Fatalf("ann's first: %+v", rs[0])
	}
	if rs := g.rows(first, bob); rs[0].Reason != ReasonQuietHours {
		t.Fatalf("bob's first: %+v", rs[0])
	}
	// Ann's mute is over; Bob is still in his quiet hours.
	g.wait(70 * time.Second)
	second := g.send("Disk almost full", "92%", 3)
	if rs := g.rows(second, g.user); rs[0].Status != store.DeliverySent || rs[0].Grouped {
		t.Fatalf("ann's first repeat after her mute is her alert: %+v", rs[0])
	}
	if rs := g.rows(second, bob); rs[0].Reason != ReasonQuietHours || rs[0].Grouped {
		t.Fatalf("bob's: %+v", rs[0])
	}
	taken := g.taken()
	if got := taken[ann.ID]; len(got) != 1 || got[0].Notification.Title != "×2 Disk almost full" || got[0].Notification.Silent {
		t.Fatalf("ann's alert: %+v", got)
	}
	// Bob's quiet hours end: his next repeat is his alert, and Ann's is
	// grouped with hers.
	g.wait(70 * time.Second)
	third := g.send("Disk almost full", "93%", 3)
	if rs := g.rows(third, bob); rs[0].Status != store.DeliverySent || rs[0].Grouped {
		t.Fatalf("bob's alert: %+v", rs[0])
	}
	if rs := g.rows(third, g.user); !rs[0].Grouped {
		t.Fatalf("ann's third is grouped with her alert: %+v", rs[0])
	}
	taken = g.taken()
	if a, _ := alertsAndUpdates(taken[bobs.ID], first.Group.Seq); a != 1 {
		t.Fatalf("bob was alerted %d times", a)
	}
	if a, _ := alertsAndUpdates(taken[ann.ID], first.Group.Seq); a != 1 {
		t.Fatalf("ann was alerted %d times", a)
	}
	// Carol's minimum keeps every one of them from her, as before.
	for _, m := range []*store.Message{first, second, third} {
		if rs := g.rows(m, carol); rs[0].Reason != ReasonBelowMinimum || rs[0].Grouped {
			t.Fatalf("carol's: %+v", rs[0])
		}
	}
	if len(taken[carols.ID]) != 0 {
		t.Fatalf("carol was pushed %d times", len(taken[carols.ID]))
	}
}

// The same subject at another priority is another group, and alerts; a
// member who may not read the topic gets nothing, as today.
func TestRepeatsOtherPriorityAlertsAndNoAccessGetsNothing(t *testing.T) {
	g := newGroupEnv(t)
	g.start()
	outsider := g.member("dave", false)
	d := g.deviceAs(g.user, uaChromeAndroid, "Android")
	g.deviceAs(outsider, uaChromeAndroid, "Android")
	run := g.send("Backup failed", "nas1", 3)
	for range 5 {
		g.wait(time.Second)
		g.send("Backup failed", "nas1", 3)
	}
	urgent := g.send("Backup failed", "nas1", 5)
	if urgent.Group.Seq == run.Group.Seq {
		t.Fatal("another priority joined the group")
	}
	ps := g.taken()[d.ID]
	if a, _ := alertsAndUpdates(ps, run.Group.Seq); a != 1 {
		t.Fatalf("%d alerts for the run at 3", a)
	}
	last := ps[len(ps)-1]
	if gd := last.Notification.Data.Skirl.Group; gd == nil || gd.Seq != urgent.Seq || gd.Update || last.Notification.Title != "Backup failed" || last.Notification.Silent {
		t.Fatalf("priority 5 after a run at 3 is an alert of its own: %+v", last)
	}
	if rs := g.rows(urgent, outsider); len(rs) != 0 {
		t.Fatalf("lines for someone who may not read the topic: %+v", rs)
	}
	for id, ps := range g.taken() {
		if id != d.ID && len(ps) > 0 {
			t.Fatalf("device %d of someone who may not read was pushed", id)
		}
	}
}

// A device added while a group goes on is alerted once, by the first
// repeat it gets; one removed gets nothing more and changes nothing for
// the others.
func TestRepeatsNewDeviceAlertedOnce(t *testing.T) {
	g := newGroupEnv(t)
	g.start()
	ctx := context.Background()
	old := g.deviceAs(g.user, uaChromeAndroid, "Android")
	gone := g.deviceAs(g.user, uaChromeMac, "macOS")
	first := g.send("Service down", "web1", 4)
	for range 9 {
		g.wait(20 * time.Second)
		g.send("Service down", "web1", 4)
	}
	if err := g.st.DeleteDevice(ctx, g.ws, g.user.ID, gone.ID); err != nil {
		t.Fatal(err)
	}
	added := g.deviceAs(g.user, uaChromeAndroid, "Android")
	for range 5 {
		g.wait(20 * time.Second)
		g.send("Service down", "web1", 4)
	}
	taken := g.taken()
	ps := taken[added.ID]
	if a, _ := alertsAndUpdates(ps, first.Group.Seq); a != 1 || ps[0].Notification.Title != "×11 Service down" || ps[0].Notification.Silent {
		t.Fatalf("the new device's pushes: %d alerts, first %+v", a, ps[0].Notification)
	}
	if a, u := alertsAndUpdates(taken[old.ID], first.Group.Seq); a != 1 || u != 14 {
		t.Fatalf("the old device: %d alerts, %d updates; want 1 and 14 (one every 20 s)", a, u)
	}
	if n := len(taken[gone.ID]); n != 10 {
		t.Fatalf("the removed device was pushed %d times, want 10 (before it went)", n)
	}
}

// A device whose alert's message is deleted (its notification is
// withdrawn, its lines go with it) is alerted afresh by the next repeat;
// the book learns it from the store.
func TestRepeatsAlertAgainAfterTheAlertIsDeleted(t *testing.T) {
	g := newGroupEnv(t)
	g.start()
	ctx := context.Background()
	d := g.deviceAs(g.user, uaChromeAndroid, "Android")
	first := g.send("Login failed", "root from 10.0.0.9", 4)
	g.wait(time.Second)
	g.send("Login failed", "root from 10.0.0.9", 4)
	if _, err := g.st.DeleteSequence(ctx, g.topic.ID, first.ID, g.step.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	g.wait(time.Second)
	third := g.send("Login failed", "root from 10.0.0.9", 4)
	if third.Group.Seq != first.Group.Seq {
		t.Fatal("the group did not go on")
	}
	ps := g.taken()[d.ID]
	if a, _ := alertsAndUpdates(ps, first.Group.Seq); a != 2 {
		t.Fatalf("%d alerts, want 2: the first, and one after it was deleted", a)
	}
	last := ps[len(ps)-1]
	if last.Notification.Tag != Tag(g.topic.ID, third.ID) || last.Notification.Silent {
		t.Fatalf("the new alert: %+v", last.Notification)
	}
}

// What a device's engine allows decides its updates (DESIGN 5, per engine).
func TestUpdatesByEngine(t *testing.T) {
	for _, c := range []struct {
		endpoint, ua, platform string
		engine                 string
		every                  time.Duration
		topic                  bool
	}{
		{"https://fcm.googleapis.com/fcm/send/x", uaChromeAndroid, "Android", engineChromium, UpdateEvery, false},
		{"https://wns2-par02p.notify.windows.com/w/?token=x", uaEdgeWindows, "Windows", engineChromium, UpdateEvery, false},
		{"https://updates.push.services.mozilla.com/wpush/v2/x", uaFirefoxLinux, "Linux", engineFirefox, time.Minute, true},
		{"https://updates.push.services.mozilla.com/wpush/v2/x", uaFirefoxAndroid, "Android", engineFirefox, time.Minute, true},
		{"https://web.push.apple.com/x", uaChromeMac, "macOS", engineWebKit, 0, false}, // Safari's push service, whatever it says
		{"http://127.0.0.1:9/push/1", uaIPhoneApp, "iOS", engineWebKit, 0, false},
		{"http://127.0.0.1:9/push/1", uaChromeMac, "macOS", engineChromium, UpdateEvery, false},
		{"http://127.0.0.1:9/push/1", uaFirefoxLinux, "Linux", engineFirefox, time.Minute, false},
		{"http://127.0.0.1:9/push/1", uaSafariMac, "macOS", engineWebKit, 0, false},
		{"http://127.0.0.1:9/push/1", "", "", engineChromium, UpdateEvery, false},
	} {
		d := store.Device{Endpoint: c.endpoint, UserAgent: c.ua, Platform: c.platform}
		if got := engineOf(d); got != c.engine {
			t.Errorf("%s %q: engine %s, want %s", c.endpoint, c.ua, got, c.engine)
		}
		if got := updatesEvery(d); got != c.every {
			t.Errorf("%s %q: updates every %s, want %s", c.endpoint, c.ua, got, c.every)
		}
		if got := updateTopic(d, 42); (got != "") != c.topic || (got != "" && got != "skirlg42") {
			t.Errorf("%s: topic %q", c.endpoint, got)
		}
	}
}
