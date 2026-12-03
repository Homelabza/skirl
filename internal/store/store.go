// SPDX-License-Identifier: AGPL-3.0-only

// Package store is Skirl's persistence layer. Everything else talks to the
// Store interface; SQLite is the implementation today, PostgreSQL arrives in M7.
package store

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("store: not found")

// Store is the persistence interface used by the rest of the server.
type Store interface {
	// Ping succeeds only if the database answers a real query.
	Ping(ctx context.Context) error
	// DefaultWorkspace returns the self-hosted workspace.
	DefaultWorkspace(ctx context.Context) (Workspace, error)
	UserStore
	SessionStore
	TokenStore
	TopicStore
	SettingStore
	InboxStore
	DeviceStore
	PushKeyStore
	DeliveryStore
	DiagnosticsStore
	ConsoleStore
	AttachmentStore
	CaptureStore
	SequenceStore
	SenderStore
	GroupStore
	// InsertMessage stores m and sets m.Seq.
	InsertMessage(ctx context.Context, m *Message) error
	// PlanReplay decides which stored messages a subscription replays: for
	// each topic, the newest unexpired ones whose sizes fit in ReplayLimit.
	// It reads sizes only and holds nothing once it returns.
	PlanReplay(ctx context.Context, q MessageQuery) (*ReplayPlan, error)
	// Replay calls fn for each message of the plan, ordered by time and then
	// insertion order. It reads in pages, so it never holds more than one.
	Replay(ctx context.Context, plan *ReplayPlan, fn func(*Message) error) error
	// DueMessages, DeliverScheduled, ScheduledInTopic and CancelScheduled
	// are scheduled delivery (sqlite_scheduled.go).
	DueMessages(ctx context.Context, now int64, limit int) ([]*Message, error)
	DeliverScheduled(ctx context.Context, m *Message) error
	ScheduledInTopic(ctx context.Context, workspaceID, topicID int64) ([]*Message, error)
	CancelScheduled(ctx context.Context, workspaceID, topicID int64, id string) error
	// Templates, TemplateByName, PutTemplate and DeleteTemplate keep custom
	// message templates (sqlite_templates.go).
	Templates(ctx context.Context, workspaceID int64) ([]Template, error)
	TemplateByName(ctx context.Context, workspaceID int64, name string) (Template, error)
	PutTemplate(ctx context.Context, workspaceID int64, t Template, userID, now int64) (bool, error)
	DeleteTemplate(ctx context.Context, workspaceID int64, name string) (bool, error)
	// TemplateRenames lists the saved templates the upgrade renamed (auto
	// and forgejo, migration 0015) until DismissTemplateRenames
	// (sqlite_template_renames.go).
	TemplateRenames(ctx context.Context, workspaceID int64) ([]TemplateRename, error)
	DismissTemplateRenames(ctx context.Context, workspaceID int64) error
	// QuietHours and SetQuietHours keep a user's quiet hours (sqlite_quiet.go).
	QuietHours(ctx context.Context, userID int64) (QuietHours, error)
	SetQuietHours(ctx context.Context, userID int64, q QuietHours, now int64) error
	// SequenceVersions, DeleteSequence, DeleteScheduledSequence and
	// SubscriberIDs are update, clear and delete (sqlite_sequences.go).
	SequenceVersions(ctx context.Context, topicID int64, sequence string, now int64) ([]*Message, error)
	DeleteSequence(ctx context.Context, topicID int64, sequence string, now int64) (int64, error)
	DeleteScheduledSequence(ctx context.Context, topicID int64, sequence string) (int64, error)
	SubscriberIDs(ctx context.Context, topicID int64) ([]int64, error)
	// SequenceDevices and RecentSequenceEvents are what taking down a
	// deleted or cleared message's notification needs (sqlite_sequences.go).
	SequenceDevices(ctx context.Context, topicID int64, sequence string) ([]Device, error)
	RecentSequenceEvents(ctx context.Context, topicIDs []int64, since int64, limit int) ([]SequenceEvent, error)
	// DeleteExpired removes messages whose expiry is at or before now (and
	// their deliveries) and reports how many went.
	DeleteExpired(ctx context.Context, now int64) (int64, error)
	Close() error
}

// Workspace is a tenant. Self-hosted installs have exactly one.
type Workspace struct {
	ID        int64
	Name      string
	CreatedAt int64
	Plan      string
}

// Topic is a named message stream.
type Topic struct {
	ID            int64
	WorkspaceID   int64
	Name          string
	DisplayName   string
	Visibility    string
	RetentionDays int
	CreatedAt     int64
	CreatedBy     int64  // user id, 0 if unknown or deleted
	CreatedByName string // filled on read
	// RunBy is who runs the topic besides admins (SEC3, AUTHZ5): its
	// creator, until an admin removed them from it (TakeTopic); 0 when
	// only admins do. RunByAdmin: that person is an admin. Filled on read.
	RunBy      int64
	RunByAdmin bool
	// Grouping is how the topic groups repeats (RC7; topic_grouping).
	Grouping Grouping
}

// Message is a stored notification. Times are Unix seconds.
type Message struct {
	Seq         int64 // insertion order, set by InsertMessage
	ID          string
	WorkspaceID int64
	TopicID     int64
	Topic       string // topic name as stored, filled on read
	Time        int64
	Expires     int64 // 0 for messages that are not stored (Cache: no)
	SequenceID  string
	Title       string
	Body        string
	Priority    int // 1-5, or 0 when the publisher did not set one (counts as 3)
	Tags        []string
	Click       string
	Icon        string
	// Actions is a JSON array, validated and normalised by the API layer
	// before it reaches the store. Nil means none.
	Actions  json.RawMessage
	Markdown bool
	SenderIP string
	// Size is what the message counts against the replay limit, computed by
	// the publisher with ntfy's accounting.
	Size int64
	// Attachment is nil when there is none.
	Attachment *Attachment
	// Scheduled: stored, not yet due; Time is when it comes due.
	Scheduled bool
	// Event is "" or "message" for a message, or message_clear or
	// message_delete for a sequence's clear or delete (M6b).
	Event string
	// Group is the repeats group the message is in (RC7; message_groups),
	// nil for none. InsertMessage and DeliverScheduled set it; the reads
	// that show messages fill it.
	Group *Group
	// GroupSender is who sent it, as repeats tell senders apart
	// (SenderKey): the API sets it when it accepts a publish, and
	// InsertMessage reads it. Never stored and never sent: a scheduled
	// message's is read back from the owner of its own sequence when it
	// is delivered.
	GroupSender string
}

// Events of stored rows (ntfy's names).
const (
	EventMessage = "message"
	EventClear   = "message_clear"
	EventDelete  = "message_delete"
)

// EventName is m's event: "message" unless it is a clear or a delete.
func (m *Message) EventName() string {
	if m.Event == "" {
		return EventMessage
	}
	return m.Event
}

// Sequence is the sequence m belongs to: its sequence id, or its id.
func (m *Message) Sequence() string {
	if m.SequenceID == "" {
		return m.ID
	}
	return m.SequenceID
}

// ReplayLimit is ntfy's per-topic replay budget: a replay returns the newest
// messages whose sizes add up to at most this many bytes (always at least one).
const ReplayLimit = 10 << 20

// ReplayPlan is the outcome of PlanReplay.
type ReplayPlan struct {
	Query MessageQuery
	// HighWater is the newest Seq stored when the plan was made. The replay
	// covers stored messages up to it; anything newer arrives live.
	HighWater int64
	// Truncated reports that a topic held more than ReplayLimit; its oldest
	// messages are left out.
	Truncated bool
	// from holds, per truncated topic, the oldest position replayed.
	from map[int64]position
	// sinceSeq is where since=<id> starts, looked up once, when the plan
	// is made; latest is the seqs since=latest replays, chosen then too.
	sinceSeq int64
	latest   []int64
}

type position struct{ time, seq int64 }

// SinceKind selects which stored messages a subscription replays.
type SinceKind int

const (
	SinceNone   SinceKind = iota // no replay
	SinceAll                     // every unexpired message
	SinceTime                    // messages with time >= Since.Time
	SinceID                      // messages stored after Since.ID, or after where it was if deleted (all of them if the ID is unknown or expired)
	SinceLatest                  // the most recent message of each topic
)

// Since describes the start of a replay.
type Since struct {
	Kind SinceKind
	Time int64
	ID   string
}

// MessageQuery selects messages for replay.
type MessageQuery struct {
	TopicIDs []int64
	Since    Since
	// Now is the current Unix time; expired messages are never returned.
	Now int64
	// Scheduled includes messages not yet due (ntfy's scheduled=1).
	Scheduled bool
}
