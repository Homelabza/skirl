// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"fmt"
	"strings"

	"github.com/homelabza/skirl/internal/store"
)

// The devices check (docs/specs/M5.md, section 3) asks whether every
// person has a device that receives. It warns too when a device's service
// worker reported, in the last 24 hours, a step of its push handler that
// failed (docs/specs/T5.md, section 2): Skirl's own code failed there,
// which is how an iPhone went on showing notifications while confirming
// none, and nobody could see it. Like the deliveries check, it looks back
// 24 hours, so a fixed device stops warning by itself.
//
// A device is receiving once it has confirmed a notification, and stays so
// (SEC3 A2): a laptop asleep, a browser closed, or a person signing out and
// in again do not make it "waiting". It asks for a fresh confirmation, and
// the check warns about it, only for one of three reasons
// (store.Device.Attention): nothing confirmed for 30 days, Skirl's code on
// it changed since it last confirmed one, or a notification to it failed
// since. A device confirmed recently never warns.
//
// A device that needs to open Skirl once to update (it was sent a push and
// its worker has not named the server's build: store.Device.NeedsUpdate)
// is counted (needs_update) and said, but does not warn on its own: after
// every upgrade each device is behind until its person next opens Skirl
// there, which is expected and nothing an admin can do from the server.
//
// It counts the device list the admin's pages show (Runner.Devices), so
// the Devices card and the list below it cannot disagree.
func (r *Runner) devices(sum Summary, err error) Check {
	c := Check{ID: "devices"}
	if err != nil {
		c.Status, c.Found = Fail, "The device list could not be read."
		return c
	}
	since := r.cfg.Now().Add(-window).Unix()
	erred, behind := 0, 0
	attention := map[string]int{}
	for _, row := range sum.Rows {
		if row.LastError != nil && row.LastError.At >= since {
			erred++
		}
		if row.NeedsUpdate {
			behind++
		}
		if row.Attention != "" {
			attention[row.Attention]++
		}
	}
	test := attention[store.AttentionFailed] + attention[store.AttentionBuild] + attention[store.AttentionStale]
	failing := sum.ByState[store.DeviceFailing]
	c.Counts = map[string]int{
		store.DeviceReceiving: sum.ByState[store.DeviceReceiving], store.DeviceWaiting: sum.ByState[store.DeviceWaiting],
		store.DeviceFailing: failing, "people": sum.People, "not_receiving": sum.NotReceiving,
		"handler_errors": erred, "needs_update": behind, "needs_test": test,
		"test_" + store.AttentionFailed: attention[store.AttentionFailed], "test_" + store.AttentionBuild: attention[store.AttentionBuild],
		"test_" + store.AttentionStale: attention[store.AttentionStale],
	}
	c.Found = fmt.Sprintf("%s receiving, %d waiting, %d failing.", plural(sum.ByState[store.DeviceReceiving], "device", "devices"),
		sum.ByState[store.DeviceWaiting], failing)
	if behind > 0 {
		c.Found += fmt.Sprintf(" %s to open Skirl once to update.", plural(behind, "device needs", "devices need"))
	}
	if test > 0 {
		c.Found += " " + testText(attention, test)
	}
	missing := sum.NotReceiving > 0 || failing > 0
	if !missing && erred == 0 && test == 0 {
		c.Status = Pass
		return c
	}
	c.Status = Warn
	if sum.NotReceiving > 0 {
		c.Found += fmt.Sprintf(" %s no device receiving.", plural(sum.NotReceiving, "person has", "people have"))
	}
	if erred > 0 {
		c.Found += fmt.Sprintf(" On %s, Skirl's code failed in the last 24 hours.", plural(erred, "device", "devices"))
	}
	switch {
	case missing && erred > 0:
		c.Means = "They miss notifications on their phones and desktops, or get them without all Skirl does there."
		c.Fix = "The Devices list says why for each one, and where Skirl's code failed, at which step and with what error."
	case missing:
		c.Means = "They miss notifications on their phones and desktops."
		c.Fix = "The Devices list says why for each one: send them the install link, or ask them to turn notifications on again."
	case erred > 0:
		where := "that device"
		if erred > 1 {
			where = "those devices"
		}
		c.Means = "Skirl's code on " + where + " failed at a step: depending on the step, a notification was not shown, " +
			"came without its buttons or its picture, or was not confirmed."
		c.Fix = "The Devices list shows the step and the error for each one. Opening Skirl once on the device updates Skirl's code there; " +
			"if the error comes back after that, report it with the step and the error."
	default:
		c.Means = "Skirl cannot tell whether they still receive: it has a reason to doubt what they last confirmed."
		c.Fix = "Send a test from the Devices list (Send a test beside each one), or wait: the next notification that arrives there confirms it by itself."
	}
	return c
}

// testText says how many devices ask for a test, and why.
func testText(attention map[string]int, test int) string {
	why := map[string]string{
		store.AttentionFailed: "a notification failed to reach it since it last confirmed one",
		store.AttentionBuild:  "Skirl's code on it changed since it last confirmed a notification",
		store.AttentionStale:  "it has confirmed nothing for 30 days",
	}
	var parts []string
	for _, a := range []string{store.AttentionFailed, store.AttentionBuild, store.AttentionStale} {
		if n := attention[a]; n == test {
			return fmt.Sprintf("%s a test: %s.", plural(test, "device needs", "devices need"), why[a])
		} else if n > 0 {
			parts = append(parts, fmt.Sprintf("%d: %s", n, why[a]))
		}
	}
	return fmt.Sprintf("%s a test (%s).", plural(test, "device needs", "devices need"), strings.Join(parts, "; "))
}

// The device sign-ins check (SEC3 B6): devices set up before
// 1.0.0-test.12 are tied to no sign-in, so signing out on them does not
// stop their notifications (DEV1); Sign out everywhere, a password change
// or disabling the person does. Each is tied the first time Skirl is
// opened on it, signed in as its owner, and keeps its history (SEC3 A2).
func deviceSignIns(sum Summary, err error) Check {
	c := Check{ID: "device-sign-ins"}
	if err != nil {
		c.Status, c.Found = Fail, "The device list could not be read."
		return c
	}
	n := 0
	for _, row := range sum.Rows {
		if row.DeviceID != 0 && row.Untied {
			n++
		}
	}
	c.Counts = map[string]int{"untied": n}
	if n == 0 {
		c.Status, c.Found = Pass, "Every device is tied to the sign-in it was turned on in: signing out there stops its notifications."
		return c
	}
	c.Status = Warn
	c.Found = fmt.Sprintf("%s Skirl opened once: %s not tied to a sign-in yet.",
		plural(n, "device needs", "devices need"), map[bool]string{true: "it is", false: "they are"}[n == 1])
	c.Means = "Signing out on them does not stop their notifications yet. Sign out everywhere, a password change or disabling the person does."
	c.Fix = "Open Skirl once on each, signed in as its owner: the Devices list marks them Needs Skirl opened once. Or remove them in Settings → Devices."
	return c
}
