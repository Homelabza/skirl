// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"math"
	"time"
)

// NotSubscribed is the high-water mark of a topic outside the user's
// inbox: every message counts as read unless it is marked unread.
const NotSubscribed int64 = math.MaxInt64

// UrgentPriority is the lowest priority the Urgent filter and counts take.
const UrgentPriority = 4

// SubscribedTopic is a topic in a user's inbox, with the user's grant on it
// and the high-water mark.
type SubscribedTopic struct {
	Topic
	Grant          Grant
	ReadThroughSeq int64
}

// TopicStats is what a user's topic list shows about one topic. A group
// of repeats counts once, as its newest message (RC7).
type TopicStats struct {
	Subscribed bool
	// Unread and UnreadUrgent are 0 when not subscribed.
	Unread       int
	UnreadUrgent int
	// LastMessageTime is 0 when the topic holds no unexpired message.
	LastMessageTime int64
	// The subscription's push settings: MutedUntil 0 (not muted) or a
	// Unix time (MutedForever: until switched back on); no push below
	// MinPriority (1 when not subscribed).
	MutedUntil  int64
	MinPriority int
}

// InboxTopic is one topic a message list draws from.
type InboxTopic struct {
	ID int64
	// ReadThrough is the user's high-water mark, or NotSubscribed.
	ReadThrough int64
}

// InboxQuery selects messages for one user's message list. Topics must
// already be limited to what the user may read.
type InboxQuery struct {
	UserID int64
	Topics []InboxTopic
	Unread bool
	// MinPriority keeps messages at or above it (no priority counts as 3);
	// 0 keeps all.
	MinPriority int
	// Search holds plain-text words, already split: every word must occur
	// in the title, body or tags, and the last one may be a prefix. Each
	// implementation turns them into its own query syntax; nothing a user
	// types is ever read as that syntax.
	Search []string
	// Before is a Seq cursor: only older messages (0: no cursor).
	Before int64
	Limit  int
	Now    int64
	// SearchRows and SearchTime bound the work of one search (INPUT3): it
	// looks at no more than SearchRows of the newest matches in each 64
	// of the given topics, and stops after SearchTime. 0 means the
	// defaults, DefaultSearchRows and DefaultSearchTime.
	SearchRows int
	SearchTime time.Duration
	// Group, when not 0, lists the messages of that group (its Seq) in
	// the one topic given instead, newest first, each its own row, with
	// Before and Limit (RC7); the other filters do not apply.
	Group int64
}

// The bounds of one search. Each match costs a few microseconds (its row,
// whether a later version replaces it, the reader's mark), so the newest
// 10,000 take some tens of milliseconds; the time bound is for a slow
// disk.
const (
	DefaultSearchRows = 10_000
	DefaultSearchTime = 2 * time.Second
)

// InboxPage is what ListInboxPage found. CutShort: a search stopped at its
// bounds (InboxQuery.SearchRows, SearchTime) before it had looked at every
// match, so older matches are missing. Resume, when not 0, is where the
// next page goes on (its Before): every match at or above it was looked
// at, none below.
type InboxPage struct {
	Messages []InboxMessage
	CutShort bool
	Resume   int64
}

// InboxMessage is a stored message with the user's read state.
type InboxMessage struct {
	*Message
	Read bool
	// Updates is how many earlier versions of its sequence there are.
	Updates int
}

// InboxStore keeps inbox subscriptions and read state.
//
// A message is read for a user when it has a read mark saying so, or has
// no mark and its Seq is at or below the subscription's high-water mark.
type InboxStore interface {
	// Subscribe adds a topic to the user's inbox. Messages stored so far
	// count as read, unless fromStart. created is false if it was there.
	Subscribe(ctx context.Context, userID, topicID int64, fromStart bool, now int64) (created bool, err error)
	// Unsubscribe removes it; removed is false if it was not there.
	Unsubscribe(ctx context.Context, userID, topicID int64) (removed bool, err error)
	// Subscriptions lists the user's subscribed topics, by name.
	Subscriptions(ctx context.Context, workspaceID, userID int64) ([]SubscribedTopic, error)
	// TopicStats reports, for each topic id, the user's subscription and
	// counts.
	TopicStats(ctx context.Context, userID int64, topicIDs []int64, now int64) (map[int64]TopicStats, error)
	// ListInboxPage returns the newest messages matching q, newest first,
	// at most q.Limit, and whether a search was cut short. A list shows
	// each group of repeats once, as its newest message; a search shows
	// every match (RC7). Each message has its group.
	ListInboxPage(ctx context.Context, q InboxQuery) (InboxPage, error)
	// MessageByID returns an unexpired stored message; ErrNotFound if
	// there is none.
	MessageByID(ctx context.Context, workspaceID int64, id string, now int64) (*Message, error)
	// IsRead reports the user's read state of one message.
	IsRead(ctx context.Context, userID int64, m *Message) (bool, error)
	// SetRead marks one message read or unread for the user.
	SetRead(ctx context.Context, userID int64, m *Message, read bool) error
	// MarkAllRead marks every message up to and including Seq through as
	// read in the given topics: it raises their high-water marks and drops
	// the read marks they now cover. Newer messages are not touched.
	MarkAllRead(ctx context.Context, userID int64, topicIDs []int64, through int64) error
	// SetGroupRead marks every message still in a group of a topic read
	// or unread for the user (RC7).
	SetGroupRead(ctx context.Context, userID, topicID, groupSeq int64, read bool, now int64) error
}
