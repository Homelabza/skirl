// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
)

var (
	// ErrConflict is returned when a unique value (a username, say) is taken,
	// or when the first admin is created while users already exist.
	ErrConflict = errors.New("store: conflict")
	// ErrLastAdmin is returned when a change would leave the workspace
	// without an active admin.
	ErrLastAdmin = errors.New("store: last admin")
	// ErrLimit is returned when a creation would exceed a count limit.
	ErrLimit = errors.New("store: limit reached")
)

// Roles.
const (
	RoleAdmin  = "admin"
	RoleMember = "member"
)

// Topic visibilities: who may use a topic without credentials.
const (
	VisibilityPrivate     = "private"
	VisibilityPublicRead  = "public_read"
	VisibilityPublicWrite = "public_write"
	VisibilityPublic      = "public"
)

// User is an account. Times are Unix seconds; DisabledAt is 0 while active.
type User struct {
	ID              int64
	WorkspaceID     int64
	Username        string
	DisplayName     string
	PasswordHash    string
	Role            string
	CanCreateTopics bool
	CreatedAt       int64
	DisabledAt      int64
	LastLoginAt     int64 // 0: never signed in
	// LockAfter is the person's own "Lock after" in seconds, shorter than
	// the server's; 0 follows the server (SEC2).
	LockAfter int64
}

// Active reports whether the user may sign in.
func (u User) Active() bool { return u.DisabledAt == 0 }

// UserChange lists the fields UpdateUser sets; nil fields stay as they are.
type UserChange struct {
	DisplayName     *string
	PasswordHash    *string
	Role            *string
	CanCreateTopics *bool
	// DisabledAt: 0 enables the user, anything else disables them.
	DisabledAt *int64
}

// Session kinds (SEC2): where a session was made. A session made before
// 1.0.0-test.12 has no kind ("") until the app uses it again.
const (
	SessionBrowser   = "browser"
	SessionShared    = "shared"
	SessionInstalled = "installed"
)

// Session is a browser login. IDHash is the SHA-256 of the cookie value.
// ExpiresAt is when it ends for good, however much it is used (the
// absolute lifetime); LastSeenAt is its last request of any kind, and
// LastActiveAt the last time the person did something in the app, which
// is what the lock counts from.
type Session struct {
	IDHash       string
	UserID       int64
	CreatedAt    int64
	LastSeenAt   int64
	ExpiresAt    int64
	UserAgent    string
	IP           string
	Kind         string
	LastActiveAt int64
}

// SessionView is a session as the list of someone's sessions shows it,
// with the labels of the devices it set up.
type SessionView struct {
	Session
	Devices []string
}

// Token is an access token. Hash is the SHA-256 of the whole token; the
// token itself is never stored. Zero times mean "never" (or "not yet").
type Token struct {
	ID            int64
	WorkspaceID   int64
	UserID        int64
	Username      string // filled on read
	Name          string
	Hash          string
	DisplayPrefix string
	ScopeTopicID  int64  // 0: any topic the owner can use
	ScopeTopic    string // filled on read
	CanRead       bool
	CanPublish    bool
	ExpiresAt     int64
	LastUsedAt    int64
	CreatedAt     int64
	RevokedAt     int64
	// MadeBy is where the token was made: TokenMadeBySession,
	// TokenMadeByPassword or TokenMadeByCommand; "" for one made before
	// 1.0.0-test.13, when it was not recorded (SEC3, AUTH7).
	MadeBy string
}

// Where a token was made (Token.MadeBy).
const (
	TokenMadeBySession  = "session"  // the web app, signed in
	TokenMadeByPassword = "password" // a user name and password (ntfy's account API)
	TokenMadeByCommand  = "command"  // the skirl command on the server
)

// Grant is one user's access to one topic (a topic_access row).
type Grant struct {
	CanRead    bool
	CanPublish bool
}

// TopicGrant names the user a grant belongs to.
type TopicGrant struct {
	UserID      int64
	Username    string
	DisplayName string
	Grant
}

// TopicChange lists the fields UpdateTopic sets; nil fields stay as they are.
type TopicChange struct {
	DisplayName   *string
	Visibility    *string
	RetentionDays *int
	// Grouping is the whole setting (RC7), checked by the API first.
	Grouping *Grouping
}

// UserStore keeps accounts.
type UserStore interface {
	// CountUsers counts every user, disabled ones included.
	CountUsers(ctx context.Context, workspaceID int64) (int, error)
	// CreateUser stores u and sets u.ID. ErrConflict if the name is taken.
	CreateUser(ctx context.Context, u *User) error
	// CreateFirstAdmin stores u only while the workspace has no users at
	// all; otherwise ErrConflict. The check and the insert are atomic.
	CreateFirstAdmin(ctx context.Context, u *User) error
	UserByID(ctx context.Context, workspaceID, id int64) (User, error)
	UserByName(ctx context.Context, workspaceID int64, username string) (User, error)
	ListUsers(ctx context.Context, workspaceID int64) ([]User, error)
	// UpdateUser applies c. Demoting or disabling the last active admin is
	// refused with ErrLastAdmin. Disabling a user also ends their sessions.
	UpdateUser(ctx context.Context, workspaceID, id int64, c UserChange) (User, error)
	// DeleteUser removes the user with their sessions, tokens and grants.
	// Deleting the last active admin is refused with ErrLastAdmin.
	DeleteUser(ctx context.Context, workspaceID, id int64) error
}

// SessionStore keeps browser logins.
type SessionStore interface {
	CreateSession(ctx context.Context, s Session) error
	// SessionByHash returns the session and its user, expired or not.
	SessionByHash(ctx context.Context, idHash string) (Session, User, error)
	TouchSession(ctx context.Context, idHash string, lastSeen, expires int64) error
	DeleteSession(ctx context.Context, idHash string) error
	// DeleteUserSessions removes all of a user's sessions except keep (a
	// session id hash, or "" to remove all), with the devices they set up
	// and the user's devices that no session is known to have set up (made
	// before 1.0.0-test.12).
	DeleteUserSessions(ctx context.Context, userID int64, keep string) error
	DeleteExpiredSessions(ctx context.Context, now int64) (int64, error)
	// SessionActive records that the person used the session at now.
	SessionActive(ctx context.Context, idHash string, now int64) error
	// SessionSeen records a request of the session at now.
	SessionSeen(ctx context.Context, idHash string, now int64) error
	// ClassifySession gives a session made before 1.0.0-test.12 its kind
	// and its end, once: false if it had a kind already.
	ClassifySession(ctx context.Context, idHash, kind string, now, expires int64) (bool, error)
	// RotateSession gives the session a new id (its devices follow) and
	// records use at now; ErrNotFound if it is gone.
	RotateSession(ctx context.Context, oldHash, newHash string, now int64) error
	// ListSessions lists the user's sessions, newest first.
	ListSessions(ctx context.Context, userID int64) ([]SessionView, error)
	// SetLockAfter stores the person's own "Lock after" (seconds, 0: the
	// server's).
	SetLockAfter(ctx context.Context, userID, seconds int64) error
}

// TokenStore keeps access tokens.
type TokenStore interface {
	// CreateToken stores t and sets t.ID. With maxActive > 0 it refuses
	// (ErrLimit) when the owner already holds that many tokens that are
	// neither revoked nor expired at t.CreatedAt.
	CreateToken(ctx context.Context, t *Token, maxActive int) error
	// TokenByHash returns the token and its owner, whatever its state.
	TokenByHash(ctx context.Context, hash string) (Token, User, error)
	TokenByID(ctx context.Context, workspaceID, id int64) (Token, error)
	// ListTokens lists a user's tokens, or everyone's when userID is 0.
	ListTokens(ctx context.Context, workspaceID, userID int64) ([]Token, error)
	RevokeToken(ctx context.Context, workspaceID, id, now int64) error
	TouchToken(ctx context.Context, id, now int64) error
	// UpdateToken renames a token or changes when it expires.
	UpdateToken(ctx context.Context, workspaceID, id int64, c TokenChange) (Token, error)
	// RotateToken stores t as the replacement of token oldID and revokes
	// that one, in one transaction: ErrNotFound if oldID is not an active
	// token of the workspace (revoked, expired or missing).
	RotateToken(ctx context.Context, workspaceID, oldID int64, t *Token) error
}

// TokenChange lists the fields UpdateToken sets; nil fields stay as they
// are. ExpiresAt 0 means never.
type TokenChange struct {
	Name      *string
	ExpiresAt *int64
}

// TopicStore keeps topics and who may use them. Names compare
// case-insensitively.
type TopicStore interface {
	TopicByName(ctx context.Context, workspaceID int64, name string) (Topic, error)
	// TopicForUser returns the topic and userID's grant on it in one query,
	// so a topic that does not exist and one the user may not use cost the
	// same. userID 0 (anonymous) never has a grant.
	TopicForUser(ctx context.Context, workspaceID int64, name string, userID int64) (Topic, Grant, error)
	// CreateTopic stores t (private unless t.Visibility says otherwise) and,
	// when creatorID is not 0, records
	// the creator and gives them read and publish. If the name was taken
	// meanwhile, the existing topic is returned with created false.
	CreateTopic(ctx context.Context, t Topic, creatorID int64) (topic Topic, created bool, err error)
	ListTopics(ctx context.Context, workspaceID int64) ([]Topic, error)
	// ListTopicsForUser lists the topics userID has a grant on or that are
	// public in any way, with the user's grant.
	ListTopicsForUser(ctx context.Context, workspaceID, userID int64) ([]Topic, []Grant, error)
	UpdateTopic(ctx context.Context, workspaceID, id int64, c TopicChange) (Topic, error)
	SetGrant(ctx context.Context, topicID, userID int64, g Grant) error
	DeleteGrant(ctx context.Context, topicID, userID int64) error
	// TakeTopic records that an admin (by) removed the topic's creator from
	// it: from then on only admins run it (SEC3, AUTHZ5; Topic.RunBy).
	TakeTopic(ctx context.Context, topicID, by, at int64) error
	ListGrants(ctx context.Context, topicID int64) ([]TopicGrant, error)
}

// SettingStore keeps per-workspace settings as text.
type SettingStore interface {
	// EnsureSettings stores each default whose key is not set yet.
	EnsureSettings(ctx context.Context, workspaceID int64, defaults map[string]string) error
	// Settings returns every setting whose key starts with prefix.
	Settings(ctx context.Context, workspaceID int64, prefix string) (map[string]string, error)
	SetSetting(ctx context.Context, workspaceID int64, key, value string) error
}
