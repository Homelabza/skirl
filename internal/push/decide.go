// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// Skip reasons: short fixed text, shown in the delivery log.
const (
	ReasonUserDisabled  = "user disabled"
	ReasonMuted         = "muted"
	ReasonBelowMinimum  = "below topic minimum"
	ReasonDeviceFailing = "device failing"
	ReasonNoAccess      = "no access to the topic"
	// ReasonGrouped: a repeat on a device already alerted for its group
	// (RC7): the notification there shows it, with the count, and it does
	// not alert again.
	ReasonGrouped = "grouped"
)

// UpdateEvery is how often at most a group's notification is updated on
// one device while repeats keep coming (RC7). The last repeat always gets
// its update, at most this long after it.
const UpdateEvery = 15 * time.Second

// Failure reasons.
const (
	ReasonGone      = "the browser's push registration is gone"
	ReasonRestarted = "server restarted"
	ReasonTooLarge  = "message does not fit a push"
	ReasonNetwork   = "network error"
	// Named so Help's map finds them (docs/help/map.json, cmd/skirl/helpmap_test.go).
	ReasonEndpointNotAllowed = "endpoint not allowed"
	ReasonKeysInvalid        = "push keys invalid"
	// ReasonRefused is followed by ": " and the push service's HTTP status.
	ReasonRefused = "push service refused"
)

// mayRead is the M2 access rule: whether the user may read the topic now.
// A disabled user is a subscriber who may not receive; that is decided in
// decide, as a skip with a reason.
func mayRead(t store.PushTarget, topic store.Topic) bool {
	u := t.User
	u.DisabledAt = 0
	id := auth.Identity{User: &u}
	return id.Actor().May(auth.Read, auth.TopicFacts{Exists: true, ID: topic.ID, Visibility: topic.Visibility, Grant: t.Grant})
}

// effectivePriority: a message without a priority counts as 3.
func effectivePriority(p int) int {
	if p < 1 || p > 5 {
		return 3
	}
	return p
}

// decide is the table of docs/specs/M4.md, section 4, for one subscriber who
// may read the topic and one of their devices: a status (queued or skipped)
// and, for a skip, the reason. The first reason that applies wins.
func decide(t store.PushTarget, d store.Device, priority int, now int64) (status, reason string) {
	switch {
	case !t.User.Active():
		return store.DeliverySkipped, ReasonUserDisabled
	case t.MutedUntil > now:
		return store.DeliverySkipped, ReasonMuted
	case effectivePriority(priority) < t.MinPriority:
		return store.DeliverySkipped, ReasonBelowMinimum
	case effectivePriority(priority) < t.Quiet.MinPriority && InQuietHours(t.Quiet, time.Unix(now, 0)):
		return store.DeliverySkipped, ReasonQuietHours
	case d.State == store.DeviceFailing:
		return store.DeliverySkipped, ReasonDeviceFailing
	}
	return store.DeliveryQueued, ""
}
