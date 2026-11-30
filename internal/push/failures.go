// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"strconv"
	"strings"
)

// What a failed delivery's reason says about where it failed (SEC3 E3).
// A device that is off, asleep, or a computer whose browser is closed
// never makes a delivery fail: the push service takes the push (201) and
// keeps it until its time to live runs out, then drops it without telling
// anyone (RFC 8030, section 5.2; FCM, Mozilla's and Apple's services do
// so). Such a delivery stays "sent, not confirmed". A delivery fails only
// when the push service refused it, could not be reached, or Skirl stopped
// trying:
const (
	// FailRefused: the push service refused this push for this device:
	// its registration is gone (404, 410), it was made with another push
	// key, Skirl's signature was refused (400, 401, 403), or the push was
	// too large (413); or Skirl itself could not use the registration
	// (its endpoint or keys), or fit the message.
	FailRefused = "refused"
	// FailBusy: the push service answered 429, 500 and up, or 406
	// (Microsoft's throttle) to every try (busy, send.go).
	FailBusy = "busy"
	// FailNetwork: Skirl could not reach the push service at all.
	FailNetwork = "network"
	// FailRestarted: Skirl stopped while it was still trying, and was back
	// too late to send it.
	FailRestarted = "restarted"
	// FailNoAccess: the person may no longer read the topic. Not a
	// failure: nothing should have been sent.
	FailNoAccess = "no_access"
)

// FailureKind is the kind of failure a failed delivery's reason is.
func FailureKind(reason string) string {
	switch {
	case reason == ReasonNoAccess:
		return FailNoAccess
	case reason == ReasonRestarted:
		return FailRestarted
	case reason == ReasonNetwork:
		return FailNetwork
	case strings.HasPrefix(reason, ReasonRefused+": "):
		code, _ := strconv.Atoi(strings.TrimPrefix(reason, ReasonRefused+": "))
		if busy(code) {
			return FailBusy
		}
	}
	return FailRefused
}

// CountsAgainstDevice reports whether a failure says something about the
// device, so that it asks for a fresh confirmation (SEC3 A2): the push
// service refused a push for it, or was busy for it at every try. A
// server that could not reach the push service, or was restarted, says
// nothing about the device; nor does a person who lost access.
func CountsAgainstDevice(reason string) bool {
	k := FailureKind(reason)
	return k == FailRefused || k == FailBusy
}
