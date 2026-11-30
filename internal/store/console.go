// SPDX-License-Identifier: AGPL-3.0-only

package store

import "context"

// TopicSummary is one row of the admin's topic list.
type TopicSummary struct {
	Topic
	Messages        int
	Subscribers     int
	LastMessageTime int64
}

// UserCounts are the figures the admin's People list shows per user.
type UserCounts struct {
	DevicesByState map[string]int
	Tokens         int // neither revoked nor expired
}

// Overview are the admin console's figures.
type Overview struct {
	Users, Topics  int
	DevicesByState map[string]int
	// Messages stored since 24 hours and 7 days ago.
	Messages24h, Messages7d int
	// Deliveries since 24 hours and 7 days ago, by status.
	Deliveries24h, Deliveries7d map[string]int
	Busiest                     []BusyTopic
	// SignedIn counts the active people with a browser session that has
	// not expired, Sessions those sessions.
	SignedIn, Sessions int
}

// BusyTopic is a topic with its messages in the last 7 days.
type BusyTopic struct {
	Name     string
	Messages int
}

// DeliveryFilter selects rows of the delivery log. Zero fields match all.
type DeliveryFilter struct {
	Status   string
	UserID   int64
	TopicID  int64
	DeviceID int64
	// Before is the cursor: only rows with an id below it.
	Before int64
	Limit  int
}

// DeliveryLogRow is one delivery with what the log shows of it. A test
// notification has no message: MessageID and Topic are empty.
type DeliveryLogRow struct {
	Delivery
	MessageID    string
	MessageTitle string
	MessageBody  string
	Topic        string
	UserID       int64
	Username     string
	DeviceLabel  string
}

// ConsoleStore answers the admin console.
type ConsoleStore interface {
	// DeleteTopic removes a topic with its messages, grants, subscriptions,
	// deliveries and the tokens scoped to it.
	DeleteTopic(ctx context.Context, workspaceID, id int64) error
	// CountMessages counts a topic's stored messages.
	CountMessages(ctx context.Context, topicID int64) (int, error)
	AdminTopics(ctx context.Context, workspaceID int64) ([]TopicSummary, error)
	// CountsPerUser gives every user's device and token counts at now.
	CountsPerUser(ctx context.Context, workspaceID, now int64) (map[int64]UserCounts, error)
	Overview(ctx context.Context, workspaceID, now int64) (Overview, error)
	// DeliveryLog lists deliveries, newest first: of messages, and test
	// notifications (MessageID and Topic empty), which a topic filter
	// leaves out.
	DeliveryLog(ctx context.Context, workspaceID int64, f DeliveryFilter) ([]DeliveryLogRow, error)
}
