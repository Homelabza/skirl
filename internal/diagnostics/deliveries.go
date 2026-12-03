// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
)

// The deliveries check (docs/specs/T4.md, item 5) answers one question: do
// the notifications Skirl sends reach the devices they are sent to? It
// looks at the last 24 hours, and a test notification counts as any other.
// Whether each person has a device to send to is the devices check's.
//
// It warns when a notification of those 24 hours failed at the push
// service or on the way to it: one that ended failed is one Skirl gave up
// on after its retries, so that device never got it. (A late receipt turns
// it received, and it no longer counts.) A quiet server, or notifications
// skipped by people's own choices (muted, quiet hours, a topic's minimum),
// is not a problem.
//
// What counts (SEC3 E3; push.FailureKind): a device that is off, asleep or
// has its browser closed never makes a notification fail. Its push
// service takes the push and keeps it until it expires, then drops it
// without a word, so the line stays "sent, not confirmed". A failure is
// the push service refusing it (with its answer), being busy or down at
// every try, or this server not reaching it, and the check says which. One
// Skirl stopped sending because the person lost access to the topic is
// not a failure at all and is left out; one given up because Skirl was
// stopped too long is counted and said, but does not warn on its own.
//
// Repeats (RC7): a repeat on a device already alerted for its group is
// skipped as grouped, or pushed quietly as an update of the notification
// there. A grouped one is said as such, never counted with the skips a
// person chose, and is no problem; an update is a notification sent, said
// apart.

// window is how far back the check looks.
const window = 24 * time.Hour

// namedFailures is how many failing devices the check names.
const namedFailures = 3

func (r *Runner) deliveries(ctx context.Context) Check {
	c := Check{ID: "deliveries"}
	since := r.cfg.Now().Add(-window).Unix()
	counts, err := r.cfg.Store.DeliveryCounts(ctx, r.cfg.WorkspaceID, since)
	if err != nil {
		c.Status, c.Found = Fail, "The delivery log could not be read."
		return c
	}
	messages, err := r.cfg.Store.MessagesSince(ctx, r.cfg.WorkspaceID, since)
	if err != nil {
		c.Status, c.Found = Fail, "The delivery log could not be read."
		return c
	}
	// Recent deliveries lists messages: the card says how many were tests.
	tests, err := r.cfg.Store.TestsSince(ctx, r.cfg.WorkspaceID, since)
	if err != nil {
		c.Status, c.Found = Fail, "The delivery log could not be read."
		return c
	}
	grouped, err := r.cfg.Store.GroupedSince(ctx, r.cfg.WorkspaceID, since)
	if err != nil {
		c.Status, c.Found = Fail, "The delivery log could not be read."
		return c
	}
	queued, sent, received := counts[store.DeliveryQueued], counts[store.DeliverySent], counts[store.DeliveryReceived]
	skipped, failed := counts[store.DeliverySkipped], counts[store.DeliveryFailed]
	// Repeats grouped with a device's notification are not skips anyone
	// chose; the updates pushed are notifications like the others.
	repeats := grouped[store.DeliverySkipped]
	skipped -= repeats
	updates := grouped[store.DeliveryQueued] + grouped[store.DeliverySent] + grouped[store.DeliveryReceived] + grouped[store.DeliveryFailed]
	var devices []store.FailedDevice
	kinds := map[string]int{}
	said := ""
	if failed > 0 {
		lines, err := r.cfg.Store.FailedDevices(ctx, r.cfg.WorkspaceID, since)
		if err != nil {
			c.Status, c.Found = Fail, "The delivery log could not be read."
			return c
		}
		said = sharedAnswer(lines)
		devices = failuresByDevice(lines, kinds)
	}
	// Stopped because the person lost access: as it should be, not a
	// failure (it is counted apart).
	stopped := kinds[push.FailNoAccess]
	failed -= stopped
	c.Counts = map[string]int{store.DeliveryQueued: queued, store.DeliverySent: sent, store.DeliveryReceived: received,
		store.DeliverySkipped: skipped, store.DeliveryFailed: failed, "messages": messages, "stopped": stopped, "tests": tests,
		push.FailRefused: kinds[push.FailRefused], push.FailBusy: kinds[push.FailBusy], push.FailNetwork: kinds[push.FailNetwork],
		push.FailRestarted: kinds[push.FailRestarted], "grouped": repeats, "updates": updates}
	tried := queued + sent + received + failed
	c.Status = Pass
	switch {
	case tried == 0 && skipped == 0 && repeats == 0 && messages == 0:
		c.Found = "Nothing was published in the last 24 hours, so there was nothing to send. Nothing to do."
	case tried == 0 && skipped > 0:
		c.Found = fmt.Sprintf("No notification went out in the last 24 hours: %s skipped (muted, quiet hours, below a topic's minimum, "+
			"or a device that is failing). Nothing failed.", plural(skipped, "was", "were"))
	case tried == 0 && repeats > 0:
		c.Found = "No notification went out in the last 24 hours: every message was a repeat of one already on its devices. Nothing failed."
	case tried == 0:
		their := "their topics"
		if messages == 1 {
			their = "its topic"
		}
		c.Found = fmt.Sprintf("%s published in the last 24 hours, and no notification was due: nobody subscribed to %s has a device "+
			"with notifications on.", capitalise(plural(messages, "message was", "messages were")), their)
	case failed == 0:
		c.Found = sentText(tried, received, sent, queued)
	default:
		if kinds[push.FailRefused]+kinds[push.FailBusy]+kinds[push.FailNetwork] > 0 {
			c.Status = Warn
		}
		c.Found = fmt.Sprintf("In the last 24 hours %d of %d notifications failed: %s. %s", failed, tried, failedText(devices), kindsText(kinds, failed))
		if said != "" {
			c.Found += fmt.Sprintf(" The push service said each time: %q.", said)
		}
		c.Means = "Those devices missed these notifications. A device that was off, asleep or had its browser closed is not among them: " +
			"its notifications wait at the push service and stay \"sent, not confirmed\"."
		switch {
		case kinds[push.FailNetwork] > 0 && kinds[push.FailNetwork] >= kinds[push.FailRefused]+kinds[push.FailBusy]:
			c.Fix = "This server could not reach the push service: check that it can open HTTPS connections to it (Push services answer, " +
				"on the Push card, tries). The delivery log, with Status set to Failed, shows each one."
		case c.Status == Pass:
			c.Fix = "Nothing to do: Skirl was stopped for over an hour while it was still sending them."
		default:
			c.Fix = "The delivery log, with Status set to Failed, shows what the push service answered for each, and Help says what each answer means."
		}
		// Admin → Delivery log (web/src/router.tsx), which reads its filters
		// from the address; web/tools/appLinks.test.ts resolves this.
		to := "/admin/log?status=failed"
		if len(devices) == 1 {
			to += "&device=" + strconv.FormatInt(devices[0].DeviceID, 10)
		}
		c.Link = &Link{Label: "Open the failed deliveries", To: to}
	}
	if stopped > 0 {
		c.Found += fmt.Sprintf(" %s stopped because the person may no longer read the topic.", capitalise(plural(stopped, "notification was", "notifications were")))
	}
	c.Found += groupedText(repeats, updates)
	return c
}

// groupedText says what repeats came to (RC7): the updates among the
// notifications sent, and the repeats added to a notification already on
// their device. "" when there were none.
func groupedText(repeats, updates int) string {
	s := ""
	switch {
	case updates == 1:
		s += " One of them was a quiet update: the count of a repeated message, on the notification already on the device."
	case updates > 1:
		s += fmt.Sprintf(" %d of them were quiet updates: the count of a repeated message, on the notification already on the device.", updates)
	}
	if repeats > 0 {
		s += fmt.Sprintf(" %s grouped with the notification already on their device instead of alerting again: as it should be.",
			capitalise(plural(repeats, "repeat was", "repeats were")))
	}
	return s
}

// sharedAnswer is what the push service said, when every failure (those
// Skirl stopped for lost access left out) has the same reason and it said
// the same words each time (T6): one cause, worth naming in the summary.
// "" otherwise, or when it said nothing.
func sharedAnswer(lines []store.FailedDevice) string {
	reason, answer, seen := "", "", false
	for _, l := range lines {
		if push.FailureKind(l.Reason) == push.FailNoAccess {
			continue
		}
		if seen && (l.Reason != reason || l.Answer != answer) {
			return ""
		}
		reason, answer, seen = l.Reason, l.Answer, true
	}
	return answer
}

// failuresByDevice adds up the failures of each device, those Skirl
// stopped for lost access left out, and counts every failure by kind
// (push.FailureKind); the most failures first.
func failuresByDevice(lines []store.FailedDevice, kinds map[string]int) []store.FailedDevice {
	var out []store.FailedDevice
	at := map[int64]int{}
	for _, l := range lines {
		k := push.FailureKind(l.Reason)
		kinds[k] += l.Failed
		if k == push.FailNoAccess {
			continue
		}
		i, ok := at[l.DeviceID]
		if !ok {
			at[l.DeviceID] = len(out)
			l.Reason = ""
			out = append(out, l)
			continue
		}
		out[i].Failed += l.Failed
	}
	slices.SortStableFunc(out, func(a, b store.FailedDevice) int { return b.Failed - a.Failed })
	return out
}

// kindsText says where the failures happened, one sentence per kind of
// push.FailureKind: "The push service refused 58. For 3 this server could
// not reach the push service." What the push service answered is in the
// delivery log, and in the summary only when it was one answer for all
// (sharedAnswer).
func kindsText(kinds map[string]int, failed int) string {
	var parts []string
	some := func(n int) string {
		switch {
		case n == failed && n == 1:
			return "it"
		case n == failed:
			return "them"
		}
		return strconv.Itoa(n)
	}
	if n := kinds[push.FailRefused]; n > 0 {
		parts = append(parts, fmt.Sprintf("The push service refused %s.", some(n)))
	}
	if n := kinds[push.FailBusy]; n > 0 {
		parts = append(parts, fmt.Sprintf("The push service was busy or down for %s at every try, for about 45 minutes.", some(n)))
	}
	if n := kinds[push.FailNetwork]; n > 0 {
		parts = append(parts, fmt.Sprintf("This server could not reach the push service for %s.", some(n)))
	}
	if n := kinds[push.FailRestarted]; n > 0 {
		were := map[string]string{"it": "It was", "them": "They were"}[some(n)]
		if were == "" {
			were = plural(n, "was", "were")
		}
		parts = append(parts, were+" given up: Skirl was stopped for over an hour while sending.")
	}
	return strings.Join(parts, " ")
}

// sentText: notifications were sent and none failed.
func sentText(tried, received, sent, queued int) string {
	if received == tried {
		if tried == 1 {
			return "In the last 24 hours 1 notification was sent, and it was received."
		}
		return fmt.Sprintf("In the last 24 hours %d notifications were sent, and all were received.", tried)
	}
	var parts []string
	if received > 0 {
		parts = append(parts, fmt.Sprintf("%d received", received))
	}
	if sent > 0 {
		parts = append(parts, fmt.Sprintf("%d not confirmed yet", sent))
	}
	if queued > 0 {
		parts = append(parts, fmt.Sprintf("%d still being sent", queued))
	}
	return fmt.Sprintf("In the last 24 hours %s sent: %s. None failed.", plural(tried, "notification was", "notifications were"), strings.Join(parts, ", "))
}

// failedText names the devices with how many failed to each, the most
// first: "2 to Pixel 8 (ann) and 1 to Firefox on Linux (bob)".
func failedText(devices []store.FailedDevice) string {
	var parts []string
	for i, d := range devices {
		if i == namedFailures {
			rest := 0
			for _, o := range devices[i:] {
				rest += o.Failed
			}
			parts = append(parts, fmt.Sprintf("%d to %s", rest, plural(len(devices)-i, "other device", "other devices")))
			break
		}
		label := d.Label
		if label == "" {
			label = "a device"
		}
		parts = append(parts, fmt.Sprintf("%d to %s (%s)", d.Failed, label, d.Username))
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}
