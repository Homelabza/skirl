// SPDX-License-Identifier: AGPL-3.0-only

package store

import "time"

// Repeats (docs/specs/RC7.md, section 1). Two messages are repeats when
// they are in the same topic, with the same priority as it counts (none is
// 3) and the same subject: the title, or the text when there is no title.
// A message that is not a repeat of an open group starts a group of its
// own; one that is joins it. A group is open while its newest message
// still stored is younger than the topic's quiet time and its first is
// younger than GroupLongestLife. Never grouped: a message sent with a
// sequence id, one waiting for its time (it is grouped when it is
// delivered), a clear or delete event, one not stored (Cache: no), and
// one sent while its topic does not group.

// Grouping is a topic's setting.
type Grouping struct {
	// Repeats: the topic groups repeats.
	Repeats bool
	// QuietMinutes: a group ends when nothing joined it for this long
	// (MinGroupQuiet to MaxGroupQuiet).
	QuietMinutes int
}

// The grouping of a topic without a setting of its own: every topic made
// before 1.0.0-rc.7, and the built-in default for new ones.
const (
	DefaultGroupQuiet = 15
	MinGroupQuiet     = 5
	MaxGroupQuiet     = 60
)

// DefaultGrouping is the built-in default.
var DefaultGrouping = Grouping{Repeats: true, QuietMinutes: DefaultGroupQuiet}

// GroupLongestLife ends a group however often it repeats, so something
// that fires all day alerts again.
const GroupLongestLife = 4 * time.Hour

// Group is what a list shows of a message's group.
type Group struct {
	// Seq names the group: the seq of its first message, which stays its
	// name after that message is deleted or expires.
	Seq int64
	// Count is how many of its messages are still stored (delivered, not
	// deleted, not expired), this one included.
	Count int
	// First and Last are the times of the oldest and the newest of those.
	First, Last int64
}
