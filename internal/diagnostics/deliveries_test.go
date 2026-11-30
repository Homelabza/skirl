// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// docs/specs/T4.md, item 5: the deliveries check on a quiet server, a busy
// one, and one where notifications fail. A test notification counts as any
// other.

type deliveryFixture struct {
	*fixture
	topic store.Topic
	n     int
}

func newDeliveryFixture(t *testing.T) *deliveryFixture {
	f := newFixture(t)
	topic, _, err := f.st.CreateTopic(context.Background(), store.Topic{WorkspaceID: f.ws, Name: "alerts", CreatedAt: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return &deliveryFixture{fixture: f, topic: topic}
}

func (f *deliveryFixture) device(t *testing.T, u store.User, label string) *store.Device {
	t.Helper()
	d := &store.Device{WorkspaceID: f.ws, UserID: u.ID, Label: label, Origin: "https://x", Endpoint: "https://fcm.googleapis.com/" + label,
		P256dh: "p", Auth: "a", CreatedAt: 1, LastSeenAt: 1}
	if _, err := f.st.RegisterDevice(context.Background(), d, 20); err != nil {
		t.Fatal(err)
	}
	return d
}

// message publishes one, ago seconds before now.
func (f *deliveryFixture) message(t *testing.T, ago int64) *store.Message {
	t.Helper()
	f.n++
	m := &store.Message{ID: fmt.Sprintf("msg%09d", f.n), WorkspaceID: f.ws, TopicID: f.topic.ID, Time: f.now.Unix() - ago, Expires: f.now.Unix() + 3600, Body: "x"}
	if err := f.st.InsertMessage(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

// deliver records how a notification ended, ago seconds before now; a nil
// message is a test notification.
func (f *deliveryFixture) deliver(t *testing.T, m *store.Message, d *store.Device, status string, ago int64) {
	t.Helper()
	f.n++
	row := &store.Delivery{DeviceID: d.ID, Status: status, ReceiptHash: fmt.Sprintf("r%d", f.n), CreatedAt: f.now.Unix() - ago}
	if m != nil {
		row.MessageSeq = m.Seq
	}
	if err := f.st.CreateDeliveries(context.Background(), []*store.Delivery{row}); err != nil {
		t.Fatal(err)
	}
}

func (f *deliveryFixture) check(t *testing.T) Check {
	t.Helper()
	return byID(must(f.runner().Run(context.Background(), Asked)))["deliveries"]
}

func TestDeliveriesOnAQuietServer(t *testing.T) {
	f := newDeliveryFixture(t)
	ann := f.user(t, "ann")
	phone := f.device(t, ann, "Pixel 8")
	// Older than the 24 hours: not counted, a failure included.
	f.deliver(t, f.message(t, 90000), phone, store.DeliveryFailed, 90000)
	c := f.check(t)
	if c.Status != Pass || c.Found != "Nothing was published in the last 24 hours, so there was nothing to send. Nothing to do." ||
		c.Counts["messages"] != 0 || c.Counts["failed"] != 0 || c.Link != nil {
		t.Errorf("%+v", c)
	}
}

func TestDeliveriesWithNothingDue(t *testing.T) {
	f := newDeliveryFixture(t)
	ann := f.user(t, "ann")
	phone := f.device(t, ann, "Pixel 8")
	// Published, to a topic nobody with a device subscribes to.
	f.message(t, 60)
	if c := f.check(t); c.Status != Pass || c.Counts["messages"] != 1 ||
		c.Found != "1 message was published in the last 24 hours, and no notification was due: nobody subscribed to its topic has a device with notifications on." {
		t.Errorf("none due: %+v", c)
	}
	// Each one skipped (muted, quiet hours): people's own choice, not a fault.
	f.deliver(t, f.message(t, 30), phone, store.DeliverySkipped, 30)
	f.deliver(t, f.message(t, 20), phone, store.DeliverySkipped, 20)
	if c := f.check(t); c.Status != Pass || c.Counts["skipped"] != 2 ||
		c.Found != "No notification went out in the last 24 hours: 2 were skipped (muted, quiet hours, below a topic's minimum, or a device that is failing). Nothing failed." {
		t.Errorf("skipped: %+v", c)
	}
}

func TestDeliveriesGettingThrough(t *testing.T) {
	f := newDeliveryFixture(t)
	ann := f.user(t, "ann")
	phone := f.device(t, ann, "Pixel 8")
	// A test notification alone counts (before T4 it said nothing was sent).
	f.deliver(t, nil, phone, store.DeliveryReceived, 120)
	if c := f.check(t); c.Status != Pass || c.Found != "In the last 24 hours 1 notification was sent, and it was received." || c.Counts["received"] != 1 {
		t.Errorf("a test: %+v", c)
	}
	f.deliver(t, f.message(t, 60), phone, store.DeliveryReceived, 60)
	if c := f.check(t); c.Found != "In the last 24 hours 2 notifications were sent, and all were received." {
		t.Errorf("all received: %+v", c)
	}
	f.deliver(t, f.message(t, 50), phone, store.DeliverySent, 50)
	f.deliver(t, f.message(t, 1), phone, store.DeliveryQueued, 1)
	c := f.check(t)
	if c.Status != Pass || c.Found != "In the last 24 hours 4 notifications were sent: 2 received, 1 not confirmed yet, 1 still being sent. None failed." ||
		c.Counts["messages"] != 3 || c.Means != "" || c.Link != nil {
		t.Errorf("mixed: %+v", c)
	}
}

func TestDeliveriesFailing(t *testing.T) {
	f := newDeliveryFixture(t)
	ann, bob := f.user(t, "ann"), f.user(t, "bob")
	phone, laptop := f.device(t, ann, "Pixel 8"), f.device(t, bob, "Firefox on Linux")
	for range 9 {
		f.deliver(t, f.message(t, 300), phone, store.DeliveryReceived, 300)
	}
	// One failed test notification is enough: under the old rule (20 sent,
	// more than 1 in 20 failed) 1 of 10 passed.
	f.deliver(t, nil, laptop, store.DeliveryFailed, 60)
	c := f.check(t)
	want := fmt.Sprintf("/admin/log?status=failed&device=%d", laptop.ID)
	if c.Status != Warn || c.Found != "In the last 24 hours 1 of 10 notifications failed: 1 to Firefox on Linux (bob). The push service refused it." ||
		!strings.HasPrefix(c.Means, "Those devices missed these notifications. A device that was off, asleep or had its browser closed is not among them") ||
		c.Fix != "The delivery log, with Status set to Failed, shows what the push service answered for each, and Help says what each answer means." ||
		c.Link == nil || c.Link.To != want || c.Link.Label != "Open the failed deliveries" {
		t.Errorf("one failed: %+v %+v", c, c.Link)
	}
	// More devices: each named with its person, the most failures first;
	// the link shows every failure.
	f.deliver(t, f.message(t, 40), phone, store.DeliveryFailed, 40)
	f.deliver(t, f.message(t, 30), phone, store.DeliveryFailed, 30)
	c = f.check(t)
	if c.Status != Warn || c.Found != "In the last 24 hours 3 of 12 notifications failed: 2 to Pixel 8 (ann) and 1 to Firefox on Linux (bob). The push service refused them." ||
		c.Link == nil || c.Link.To != "/admin/log?status=failed" || c.Counts["failed"] != 3 {
		t.Errorf("two devices: %+v %+v", c, c.Link)
	}
	// Past three devices, the rest are counted.
	cat, dan := f.user(t, "cat"), f.user(t, "dan")
	f.deliver(t, nil, f.device(t, cat, "iPhone"), store.DeliveryFailed, 20)
	f.deliver(t, nil, f.device(t, dan, ""), store.DeliveryFailed, 10)
	if c := f.check(t); c.Found != "In the last 24 hours 5 of 14 notifications failed: 2 to Pixel 8 (ann), 1 to Firefox on Linux (bob), 1 to iPhone (cat) and 1 to 1 other device. The push service refused them." {
		t.Errorf("four devices: %+v", c)
	}
}

// failWith records a failed delivery with a reason, as Skirl gives up.
func (f *deliveryFixture) failWith(t *testing.T, d *store.Device, reason string, ago int64) {
	t.Helper()
	f.n++
	row := &store.Delivery{DeviceID: d.ID, Status: store.DeliveryQueued, ReceiptHash: fmt.Sprintf("r%d", f.n), CreatedAt: f.now.Unix() - ago}
	if err := f.st.CreateDeliveries(context.Background(), []*store.Delivery{row}); err != nil {
		t.Fatal(err)
	}
	if err := f.st.DeliveryFailed(context.Background(), row.ID, 1, reason); err != nil {
		t.Fatal(err)
	}
}

// sentUnconfirmed records a push the push service took that was never
// confirmed: what a laptop asleep, or a browser closed, leaves.
func (f *deliveryFixture) sentUnconfirmed(t *testing.T, d *store.Device, ago int64) {
	t.Helper()
	f.deliver(t, f.message(t, ago), d, store.DeliverySent, ago)
}

// SEC3 E3: the owner's check said "61 of 1008 notifications failed to
// Chrome on macOS". A laptop asleep, or Chrome closed, makes none fail:
// its pushes stay sent and unconfirmed, and the check passes. A failure
// says where it happened, and only the push service's refusals, its being
// busy, and this server not reaching it warn.
func TestSEC3_E3_DeliveriesCheckTellsFailuresApart(t *testing.T) {
	f := newDeliveryFixture(t)
	ann := f.user(t, "ann")
	mac := f.device(t, ann, "Chrome on macOS")
	f.deliver(t, f.message(t, 3000), mac, store.DeliveryReceived, 3000)
	for i := range 40 {
		f.sentUnconfirmed(t, mac, int64(2000-i)) // the lid closed overnight
	}
	if c := f.check(t); c.Status != Pass || c.Counts["failed"] != 0 || !strings.Contains(c.Found, "40 not confirmed yet. None failed.") {
		t.Fatalf("a laptop asleep: %+v", c)
	}

	// Lost access is not a failure; a restart is said but does not warn.
	f.failWith(t, mac, "no access to the topic", 100)
	f.failWith(t, mac, "server restarted", 90)
	c := f.check(t)
	if c.Status != Pass || c.Counts["failed"] != 1 || c.Counts["stopped"] != 1 || c.Counts["restarted"] != 1 ||
		!strings.Contains(c.Found, "1 to Chrome on macOS (ann). It was given up: Skirl was stopped") ||
		!strings.HasSuffix(c.Found, "1 notification was stopped because the person may no longer read the topic.") {
		t.Fatalf("lost access and a restart: %+v", c)
	}

	// The push service refusing, being busy, and not being reached warn,
	// each said.
	f.failWith(t, mac, "push service refused: 403", 80)
	f.failWith(t, mac, "push service refused: 503", 70)
	f.failWith(t, mac, "network error", 60)
	f.failWith(t, mac, "network error", 50)
	c = f.check(t)
	if c.Status != Warn || c.Counts["failed"] != 5 || c.Counts["refused"] != 1 || c.Counts["busy"] != 1 || c.Counts["network"] != 2 ||
		!strings.Contains(c.Found, "5 to Chrome on macOS (ann). The push service refused 1. The push service was busy or down for 1 at every try") ||
		!strings.Contains(c.Found, "This server could not reach the push service for 2.") ||
		!strings.HasPrefix(c.Fix, "This server could not reach the push service") {
		t.Fatalf("every kind: %+v", c)
	}
	if b, _ := json.Marshal(c); strings.Contains(string(b), "403") || strings.Contains(string(b), "503") {
		t.Errorf("a push service answer is in the summary: %s", b)
	}
}

// The names of devices with no label.
func TestFailedText(t *testing.T) {
	if got := failedText([]store.FailedDevice{{Label: "", Username: "ann", Failed: 2}}); got != "2 to a device (ann)" {
		t.Errorf("%q", got)
	}
}

// T6: when every failure has the same reason and the push service said the
// same words each time (the owner's: every priority-1 message to Chrome,
// "invalid urgency header defined…"), the summary says what it said, as
// plain text; with two answers, or one failure without, it names none.
func TestDeliveriesCheckNamesTheOneAnswer(t *testing.T) {
	f := newDeliveryFixture(t)
	ann := f.user(t, "ann")
	mac := f.device(t, ann, "Chrome on macOS")
	const fcm = "invalid urgency header defined. Valid options are: high, normal and low."
	answered := func(ago int64, reason, answer string) {
		f.n++
		row := &store.Delivery{DeviceID: mac.ID, Status: store.DeliveryQueued, ReceiptHash: fmt.Sprintf("a%d", f.n), CreatedAt: f.now.Unix() - ago}
		ctx := context.Background()
		if err := f.st.CreateDeliveries(ctx, []*store.Delivery{row}); err != nil {
			t.Fatal(err)
		}
		if err := f.st.DeliveryAnswer(ctx, row.ID, answer); err != nil {
			t.Fatal(err)
		}
		if err := f.st.DeliveryFailed(ctx, row.ID, 1, reason); err != nil {
			t.Fatal(err)
		}
	}
	answered(100, "push service refused: 400", fcm)
	answered(90, "push service refused: 400", fcm)
	f.failWith(t, mac, "no access to the topic", 80) // stopped, not a failure: does not count
	c := f.check(t)
	if want := ` The push service said each time: "` + fcm + `".`; c.Status != Warn || !strings.HasSuffix(strings.TrimSuffix(c.Found,
		" 1 notification was stopped because the person may no longer read the topic."), want) {
		t.Fatalf("one answer: %+v", c)
	}
	answered(70, "push service refused: 400", `{"reason":"BadJwtToken"}`)
	if c := f.check(t); strings.Contains(c.Found, "said each time") {
		t.Fatalf("two answers: %+v", c)
	}
}
