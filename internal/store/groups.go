// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// Repeats (docs/specs/RC7.md, section 1). Two messages are repeats when
// they are in the same topic, with the same priority as it counts (none is
// 3) and the same subject: the title, or the text when there is no title;
// and they come from the same sender, as a sequence belongs to its sender
// (SEC2, AUTHZ2: the person, a narrowed token itself, or anyone sending
// without credentials), so that someone else who may send to the topic
// cannot keep a real alert from ringing by sending its title first.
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

// GroupSubject is what makes two messages of a topic the same thing to a
// reader: the title trimmed, or the text trimmed when there is no title.
// Exact bytes: no case folding.
func GroupSubject(title, body string) string {
	if t := strings.TrimSpace(title); t != "" {
		return t
	}
	return strings.TrimSpace(body)
}

// GroupKey names what repeats share (message_groups.key): the first 32 hex
// characters of the SHA-256 of the topic, the priority as it counts (0 is
// 3), the subject (GroupSubject) and the sender (SenderKey), each
// separated by a NUL. The topic is in it, so a key never matches across
// topics.
func GroupKey(topicID int64, priority int, subject, sender string) string {
	if priority == 0 {
		priority = 3
	}
	sum := sha256.Sum256([]byte(strconv.FormatInt(topicID, 10) + "\x00" + strconv.Itoa(priority) + "\x00" +
		subject + "\x00" + sender))
	return hex.EncodeToString(sum[:])[:32]
}

// SenderKey is the sender a sequence owner stands for, as repeats and
// separate sequences tell senders apart: "t<id>" for a narrowed token,
// "u<id>" for a person, "a" for anyone sending without credentials (and
// for an owner nobody recorded).
func SenderKey(o SequenceOwner) string {
	switch o.Kind {
	case OwnerToken:
		return "t" + strconv.FormatInt(o.TokenID, 10)
	case OwnerUser:
		return "u" + strconv.FormatInt(o.UserID, 10)
	}
	return "a"
}

// GroupingSaved is what grouping saved: Repeats, the messages that joined
// a group (all but each group's first); Saved, the alerts devices did not
// make for them (delivery_groups.grouped = 1: skipped as grouped, or shown
// quietly as an update of the notification there).
type GroupingSaved struct {
	Repeats, Saved int
}

// GroupingQuery says what GroupingSaved counts: the workspace's messages
// from Since on (their time; Saved also needs the delivery made since
// then), of one topic if TopicID is not 0; Saved only on UserID's devices
// if UserID is not 0.
type GroupingQuery struct {
	WorkspaceID, TopicID, UserID, Since int64
}

// GroupStore answers what repeat groups did (sqlite_groups.go).
type GroupStore interface {
	GroupingSaved(ctx context.Context, q GroupingQuery) (GroupingSaved, error)
}
