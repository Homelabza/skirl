// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/durations"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/textsafe"
)

// Validation errors. The HTTP layer maps each to an error code; the command
// line prints them.
var (
	ErrUsernameInvalid   = errors.New("invalid username: use 1-64 of a-z, 0-9, '_', '.' and '-', starting with a letter or digit")
	ErrRoleInvalid       = errors.New("invalid role: want admin or member")
	ErrNameInvalid       = errors.New("invalid name: at most 128 bytes of UTF-8, on one line, without control characters")
	ErrRightsInvalid     = errors.New("needs read, publish or both")
	ErrExpiryInvalid     = errors.New("invalid expiry: want a length of time such as 12 hours or 30 days, at most 100 years")
	ErrVisibilityInvalid = errors.New("invalid visibility: want private, public_read, public_write or public")
	ErrRetentionInvalid  = errors.New("invalid retention: want 1 to 3650 days")
	ErrTooManyTokens     = fmt.Errorf("too many tokens: a user may hold %d that are neither revoked nor expired; revoke one first", MaxTokensPerUser)
)

// MaxTokensPerUser caps the tokens a user holds that are neither revoked
// nor expired.
const MaxTokensPerUser = 100

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)

// MaxRetentionDays caps a topic's retention at about ten years.
const MaxRetentionDays = 3650

const maxNameBytes = 128

// NormalizeUsername lowercases and checks a username.
func NormalizeUsername(s string) (string, error) {
	s = strings.ToLower(s)
	if !usernamePattern.MatchString(s) {
		return "", ErrUsernameInvalid
	}
	return s, nil
}

// checkName is the rule for a name people choose (a token's name, the name
// shown for a person or a topic): at most 128 bytes of UTF-8 on one line,
// with no control character and no bidirectional override (textsafe.Clean;
// SEC1 XSS5), which would act on a terminal that lists it or reorder the
// text around it. Only what is set is checked: a name stored before this
// rule keeps working, and the commands and the app show it escaped.
func checkName(s string, required bool) error {
	if (required && strings.TrimSpace(s) == "") || len(s) > maxNameBytes || !textsafe.Clean(s) {
		return ErrNameInvalid
	}
	return nil
}

// CheckLabel is checkName for a label that may be empty (a device's name).
func CheckLabel(s string) error { return checkName(s, false) }

// CheckTokenName validates a token's name.
func CheckTokenName(s string) error { return checkName(s, true) }

// CheckTopicChange validates what may be set on a topic.
func CheckTopicChange(c store.TopicChange) error {
	if c.Visibility != nil {
		switch *c.Visibility {
		case store.VisibilityPrivate, store.VisibilityPublicRead, store.VisibilityPublicWrite, store.VisibilityPublic:
		default:
			return ErrVisibilityInvalid
		}
	}
	if c.RetentionDays != nil && (*c.RetentionDays < 1 || *c.RetentionDays > MaxRetentionDays) {
		return ErrRetentionInvalid
	}
	if c.DisplayName != nil {
		return checkName(*c.DisplayName, false)
	}
	return nil
}

// NewUser describes an account to create.
type NewUser struct {
	Username    string
	DisplayName string
	Password    string
	Role        string // admin or member; empty means member
	// CanCreateTopics defaults to true (the column default); set
	// NoTopicCreation to turn it off.
	NoTopicCreation bool
}

func (s *Service) prepareUser(ctx context.Context, nu NewUser) (store.User, error) {
	name, err := NormalizeUsername(nu.Username)
	if err != nil {
		return store.User{}, err
	}
	role := nu.Role
	if role == "" {
		role = store.RoleMember
	}
	if role != store.RoleAdmin && role != store.RoleMember {
		return store.User{}, ErrRoleInvalid
	}
	if err := checkName(nu.DisplayName, false); err != nil {
		return store.User{}, err
	}
	if err := CheckPassword(nu.Password); err != nil {
		return store.User{}, err
	}
	hash, err := s.hasher.Hash(ctx, nu.Password)
	if err != nil {
		return store.User{}, err
	}
	return store.User{
		WorkspaceID: s.ws, Username: name, DisplayName: nu.DisplayName, PasswordHash: hash,
		Role: role, CanCreateTopics: !nu.NoTopicCreation, CreatedAt: s.now().Unix(),
	}, nil
}

// CreateUser adds an account. store.ErrConflict if the username is taken.
func (s *Service) CreateUser(ctx context.Context, nu NewUser) (store.User, error) {
	u, err := s.prepareUser(ctx, nu)
	if err != nil {
		return store.User{}, err
	}
	return u, s.store.CreateUser(ctx, &u)
}

// CreateFirstAdmin adds the first account, as an admin, only while there
// are no users; store.ErrConflict otherwise.
func (s *Service) CreateFirstAdmin(ctx context.Context, nu NewUser) (store.User, error) {
	nu.Role = store.RoleAdmin
	u, err := s.prepareUser(ctx, nu)
	if err != nil {
		return store.User{}, err
	}
	return u, s.store.CreateFirstAdmin(ctx, &u)
}

// SetPassword replaces a user's password and ends their other sessions
// (keepSession is the hash of the one to keep, or "").
func (s *Service) SetPassword(ctx context.Context, userID int64, password, keepSession string) error {
	if err := CheckPassword(password); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	if _, err := s.store.UpdateUser(ctx, s.ws, userID, store.UserChange{PasswordHash: &hash}); err != nil {
		return err
	}
	s.cache.drop(userID)
	return s.store.DeleteUserSessions(ctx, userID, keepSession)
}

// UpdateUser changes a user's profile, role, topic creation or state. Use
// SetPassword for passwords.
func (s *Service) UpdateUser(ctx context.Context, userID int64, c store.UserChange) (store.User, error) {
	c.PasswordHash = nil
	if c.Role != nil && *c.Role != store.RoleAdmin && *c.Role != store.RoleMember {
		return store.User{}, ErrRoleInvalid
	}
	if c.DisplayName != nil {
		if err := checkName(*c.DisplayName, false); err != nil {
			return store.User{}, err
		}
	}
	u, err := s.store.UpdateUser(ctx, s.ws, userID, c)
	if err == nil && !u.Active() {
		s.cache.drop(userID)
	}
	return u, err
}

// DisableUser and EnableUser are UpdateUser shorthands for the CLI.
func (s *Service) DisableUser(ctx context.Context, userID int64) (store.User, error) {
	now := s.now().Unix()
	return s.UpdateUser(ctx, userID, store.UserChange{DisabledAt: &now})
}

// EnableUser re-enables a disabled user.
func (s *Service) EnableUser(ctx context.Context, userID int64) (store.User, error) {
	zero := int64(0)
	return s.UpdateUser(ctx, userID, store.UserChange{DisabledAt: &zero})
}

// DeleteUser removes a user with their sessions, tokens and grants.
func (s *Service) DeleteUser(ctx context.Context, userID int64) error {
	if err := s.store.DeleteUser(ctx, s.ws, userID); err != nil {
		return err
	}
	s.cache.drop(userID)
	return nil
}

// NewToken describes a token to create.
type NewToken struct {
	UserID    int64
	Name      string
	Topic     string // empty: any topic the owner can use
	Read      bool
	Publish   bool
	ExpiresIn time.Duration // 0: never
	// MadeBy is where it is made (store.TokenMadeBySession, ...), kept
	// with it (SEC3, AUTH7).
	MadeBy string
}

// CreateToken creates a token and returns it once; only its hash is kept.
// store.ErrNotFound if the scope topic does not exist.
func (s *Service) CreateToken(ctx context.Context, nt NewToken) (string, store.Token, error) {
	if err := checkName(nt.Name, true); err != nil {
		return "", store.Token{}, err
	}
	if !nt.Read && !nt.Publish {
		return "", store.Token{}, ErrRightsInvalid
	}
	if nt.ExpiresIn < 0 {
		return "", store.Token{}, ErrExpiryInvalid
	}
	now := s.now()
	t := store.Token{
		WorkspaceID: s.ws, UserID: nt.UserID, Name: nt.Name, CanRead: nt.Read, CanPublish: nt.Publish,
		CreatedAt: now.Unix(), MadeBy: nt.MadeBy,
	}
	if nt.ExpiresIn > 0 {
		t.ExpiresAt = now.Add(nt.ExpiresIn).Unix()
	}
	if nt.Topic != "" {
		topic, err := s.store.TopicByName(ctx, s.ws, nt.Topic)
		if err != nil {
			return "", store.Token{}, err
		}
		t.ScopeTopicID, t.ScopeTopic = topic.ID, topic.Name
	}
	secret, hash, prefix := GenerateToken()
	t.Hash, t.DisplayPrefix = hash, prefix
	err := s.store.CreateToken(ctx, &t, MaxTokensPerUser)
	if errors.Is(err, store.ErrLimit) {
		err = ErrTooManyTokens
	}
	if err != nil {
		return "", store.Token{}, err
	}
	return secret, t, nil
}

// RotateToken makes a replacement of old with the same name, scope, rights
// and expiry, and revokes old, in one transaction. The new secret is
// returned once; madeBy is where (store.TokenMadeBySession, ...).
// store.ErrNotFound if old is not active.
func (s *Service) RotateToken(ctx context.Context, old store.Token, madeBy string) (string, store.Token, error) {
	secret, hash, display := GenerateToken()
	t := store.Token{
		WorkspaceID: s.ws, UserID: old.UserID, Name: old.Name, Hash: hash, DisplayPrefix: display,
		ScopeTopicID: old.ScopeTopicID, ScopeTopic: old.ScopeTopic, CanRead: old.CanRead, CanPublish: old.CanPublish,
		ExpiresAt: old.ExpiresAt, CreatedAt: s.now().Unix(), MadeBy: madeBy,
	}
	if err := s.store.RotateToken(ctx, s.ws, old.ID, &t); err != nil {
		return "", store.Token{}, err
	}
	return secret, t, nil
}

// Topic access for the ntfy routes.

func (s *Service) facts(ctx context.Context, id Identity, name string) (store.Topic, TopicFacts, error) {
	t, g, err := s.store.TopicForUser(ctx, s.ws, name, id.UserID())
	if errors.Is(err, store.ErrNotFound) {
		return store.Topic{}, TopicFacts{}, nil
	}
	if err != nil {
		return store.Topic{}, TopicFacts{}, err
	}
	return t, TopicFacts{Exists: true, ID: t.ID, Visibility: t.Visibility, Grant: g}, nil
}

// ErrRunByOther: an admin's token or password sent to a topic that someone
// else runs, without having chosen it (SEC3, AUTHZ6; FeedsOther).
var ErrRunByOther = errors.New("the topic is run by someone else")

// FeedsOther reports an admin's script sending to a topic that a member
// runs, which the admin has not chosen: an admin may send everywhere, so
// without this a member who made "docker" or "grafana" before the admin's
// integration first sent there would silently receive everything it sends
// (SEC1 AUTHZ6). Chosen means the admin is on the topic's Access tab with
// Send, or sends with a token limited to that topic; the web app (a
// session) is someone at the topic's page, not a script.
func FeedsOther(id Identity, t store.Topic, grant store.Grant) bool {
	u := id.User
	if u == nil || u.Role != store.RoleAdmin || id.SessionHash != "" {
		return false
	}
	if id.Token != nil && id.Token.ScopeTopicID == t.ID {
		return false
	}
	if t.RunBy == 0 || t.RunBy == u.ID || t.RunByAdmin {
		return false
	}
	return !grant.CanPublish
}

// PublishTarget decides a publish. It returns the topic, or exists false
// when the topic does not exist and the caller may create it. A topic the
// caller may not use and one that does not exist (and may not be created)
// both give ErrForbidden, after the same single query. An admin's script
// sending to a topic someone else runs gets ErrRunByOther (FeedsOther).
func (s *Service) PublishTarget(ctx context.Context, id Identity, name string) (topic store.Topic, exists bool, err error) {
	t, f, err := s.facts(ctx, id, name)
	if err != nil {
		return store.Topic{}, false, err
	}
	a := id.Actor()
	switch {
	case f.Exists && a.May(Publish, f) && FeedsOther(id, t, f.Grant):
		return store.Topic{}, false, ErrRunByOther
	case f.Exists && a.May(Publish, f):
		return t, true, nil
	case !f.Exists && a.MayCreate():
		return store.Topic{}, false, nil
	}
	return store.Topic{}, false, ErrForbidden
}

// CreateTopic creates a topic by publishing, with the admin's defaults
// for new topics (retention, visibility, grouping of repeats); the caller
// (the token's owner, for a token) gets read and publish on it.
func (s *Service) CreateTopic(ctx context.Context, id Identity, name string) (store.Topic, error) {
	if !id.Actor().MayCreate() {
		return store.Topic{}, ErrForbidden
	}
	retention, visibility := s.topicDefaults()
	t, created, err := s.store.CreateTopic(ctx, store.Topic{WorkspaceID: s.ws, Name: name, CreatedAt: s.now().Unix(),
		RetentionDays: retention, Visibility: visibility, Grouping: s.topicGrouping()}, id.UserID())
	if err != nil || created {
		return t, err
	}
	// Someone else created the topic between PublishTarget and here, so the
	// caller got no grant: decide again, as for any existing topic.
	t, f, err := s.facts(ctx, id, name)
	if err != nil {
		return store.Topic{}, err
	}
	if !f.Exists || !id.Actor().May(Publish, f) {
		return store.Topic{}, ErrForbidden
	}
	if FeedsOther(id, t, f.Grant) {
		return store.Topic{}, ErrRunByOther
	}
	return t, nil
}

// ErrTopicExists: a topic of that name exists already.
var ErrTopicExists = errors.New("a topic of that name exists")

// CreateTopicAs creates a topic as the caller asked (POST /api/v1/topics):
// admins, and members who may create topics, signed in; the creator gets
// read and publish and runs the topic.
func (s *Service) CreateTopicAs(ctx context.Context, id Identity, t store.Topic) (store.Topic, error) {
	if id.User == nil || !id.Unrestricted() || !id.Actor().MayCreate() {
		return store.Topic{}, ErrForbidden
	}
	t.WorkspaceID = s.ws
	created, ok, err := s.store.CreateTopic(ctx, t, id.UserID())
	if err != nil {
		return store.Topic{}, err
	}
	if !ok {
		return store.Topic{}, ErrTopicExists
	}
	return created, nil
}

// ReadTopic decides a subscription to one topic. exists is false for a
// topic an admin may wait for.
func (s *Service) ReadTopic(ctx context.Context, id Identity, name string) (topic store.Topic, exists bool, err error) {
	t, f, err := s.facts(ctx, id, name)
	if err != nil {
		return store.Topic{}, false, err
	}
	if !id.Actor().May(Read, f) {
		return store.Topic{}, false, ErrForbidden
	}
	return t, f.Exists, nil
}

// UsableTopic returns a topic the caller may read or publish to, with the
// caller's rights on it. ErrForbidden covers both "no access" and "no such
// topic" for everyone but admins, who get store.ErrNotFound.
func (s *Service) UsableTopic(ctx context.Context, id Identity, name string) (store.Topic, store.Grant, error) {
	t, f, err := s.facts(ctx, id, name)
	if err != nil {
		return store.Topic{}, store.Grant{}, err
	}
	a := id.Actor()
	if !f.Exists {
		if id.Admin() {
			return store.Topic{}, store.Grant{}, store.ErrNotFound
		}
		return store.Topic{}, store.Grant{}, ErrForbidden
	}
	rights := store.Grant{CanRead: a.May(Read, f), CanPublish: a.May(Publish, f)}
	if !rights.CanRead && !rights.CanPublish {
		return store.Topic{}, store.Grant{}, ErrForbidden
	}
	return t, rights, nil
}

// maxExpiry is the longest token lifetime: 100 years.
const maxExpiry = 100 * 365 * 24 * time.Hour

// ParseExpiry reads a token lifetime as durations.Parse reads it: as people
// write it ("12 hours", "30 days") or as before ("12h", "90m", "30d"). It
// must be longer than 0 and at most 100 years.
func ParseExpiry(s string) (time.Duration, error) {
	d, err := durations.Parse(s)
	if err != nil || d <= 0 || d > maxExpiry {
		return 0, ErrExpiryInvalid
	}
	return d, nil
}
