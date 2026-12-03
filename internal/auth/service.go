// SPDX-License-Identifier: AGPL-3.0-only

// Package auth decides who is calling and what they may do: passwords,
// access tokens, browser sessions, and the access rules for topics. The
// HTTP layer and the command line both go through Service, so the rules
// live in one place.
package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/homelabza/skirl/internal/durations"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// SessionLifetime is how long an ordinary browser session lasts, however
// much it is used (sessions.go has the other kinds).
const (
	SessionLifetime = BrowserLifetime
	// tokenTouchEvery limits last_used_at writes to one a minute per token.
	tokenTouchEvery = 60
)

var (
	// ErrInvalidCredentials: wrong password, unknown user, or a token that
	// is unknown, expired, revoked or owned by a disabled user. Callers
	// cannot tell which.
	ErrInvalidCredentials = errors.New("auth: invalid credentials")
	// ErrForbidden: the caller may not do this, or the topic does not exist.
	ErrForbidden = errors.New("auth: forbidden")
)

// LimitError reports that too many attempts failed: tokens from an
// address, passwords for a user name from an address, or (Account)
// passwords for the account from anywhere, which slows down the places it
// has not signed in from.
type LimitError struct {
	RetryAfter time.Duration
	Account    bool
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("auth: too many failed attempts; retry in %s", durations.Format(e.RetryAfter.Round(time.Second)))
}

// FailureLimiter counts failed credential checks: tokens (and anything
// else that names nobody) per client address, passwords per address, user
// name and account (ratelimit.Limiter; docs/specs/T3.md, item 1;
// docs/specs/SEC2.md, AUTH1 and AUTH3). Each check is reserved before it
// is made, so requests arriving together cannot all pass a limit that only
// one of them may: a nil Attempt means refused, for retryAfter.
type FailureLimiter interface {
	ReserveToken(addr netip.Addr) (a ratelimit.Attempt, retryAfter time.Duration)
	ReservePassword(addr netip.Addr, username string) (a ratelimit.Attempt, retryAfter time.Duration, account bool)
}

// noAttempt is the Attempt of a Service without limits.
type noAttempt struct{}

func (noAttempt) Right()     {}
func (noAttempt) Undecided() {}

// Identity is who a request comes from.
type Identity struct {
	User        *store.User  // nil: anonymous
	Token       *store.Token // set when a token authenticated the request
	SessionHash string       // set when a session cookie did
}

// Anonymous reports a request without (valid) credentials.
func (id Identity) Anonymous() bool { return id.User == nil }

// UserID is 0 for anonymous requests.
func (id Identity) UserID() int64 {
	if id.User == nil {
		return 0
	}
	return id.User.ID
}

// Admin reports an admin acting with an admin's full rights (a narrowed
// token is not enough for admin-only operations).
func (id Identity) Admin() bool {
	return id.User != nil && id.User.Role == store.RoleAdmin && id.Unrestricted()
}

// Unrestricted reports whether the caller acts with the owner's full
// rights: a password, a session, or an unscoped token that may read and
// publish. Account and admin operations need this.
func (id Identity) Unrestricted() bool {
	if id.User == nil {
		return false
	}
	t := id.Token
	return t == nil || (t.ScopeTopicID == 0 && t.CanRead && t.CanPublish)
}

// Actor reduces the identity for access decisions.
func (id Identity) Actor() Actor {
	if id.User == nil {
		return Actor{}
	}
	a := Actor{UserID: id.User.ID, Admin: id.User.Role == store.RoleAdmin, CanCreateTopics: id.User.CanCreateTopics}
	if id.Token != nil {
		a.Token = &Scope{TopicID: id.Token.ScopeTopicID, Read: id.Token.CanRead, Publish: id.Token.CanPublish}
	}
	return a
}

// Service authenticates requests and manages accounts for one workspace.
type Service struct {
	store  store.Store
	ws     int64
	hasher *Hasher
	cache  *verifyCache
	limits FailureLimiter
	now    func() time.Time
	log    *slog.Logger
	// topicDefaults: retention and visibility of a topic made by publishing;
	// topicGrouping its grouping of repeats.
	topicDefaults func() (int, string)
	topicGrouping func() store.Grouping
	// lockLimit: the server's "Lock after" (0: never).
	lockLimit func() time.Duration
}

// Config configures a Service. Store and WorkspaceID are required.
type Config struct {
	Store       store.Store
	WorkspaceID int64
	// Params defaults to DefaultParams.
	Params *Params
	// Limits counts failed attempts; nil means unlimited (the command line).
	Limits FailureLimiter
	Now    func() time.Time
	Log    *slog.Logger
	// TopicDefaults gives the retention (days) and visibility of a topic
	// created by publishing; nil means 30 days, private.
	TopicDefaults func() (retentionDays int, visibility string)
	// TopicGrouping gives the grouping of repeats of a topic created by
	// publishing (RC7); nil means store.DefaultGrouping.
	TopicGrouping func() store.Grouping
	// LockAfter is the server's "Lock after", the longest any browser
	// session may go without use (0: never); nil means never.
	LockAfter func() time.Duration
}

// NewService returns a Service.
func NewService(cfg Config) *Service {
	p := DefaultParams
	if cfg.Params != nil {
		p = *cfg.Params
	}
	s := &Service{
		store: cfg.Store, ws: cfg.WorkspaceID, hasher: NewHasher(p), cache: newVerifyCache(CacheTTL),
		limits: cfg.Limits, now: cfg.Now, log: cfg.Log, topicDefaults: cfg.TopicDefaults, lockLimit: cfg.LockAfter,
		topicGrouping: cfg.TopicGrouping,
	}
	if s.topicGrouping == nil {
		s.topicGrouping = func() store.Grouping { return store.DefaultGrouping }
	}
	if s.topicDefaults == nil {
		s.topicDefaults = func() (int, string) { return 30, store.VisibilityPrivate }
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	return s
}

// Sweep drops expired cache entries; the server calls it now and then.
func (s *Service) Sweep() { s.cache.sweep(s.now()) }

// ReserveToken counts a token from addr, or another secret that names
// nobody (the setup token), as a failure before it is checked: call Right
// on the Attempt once it proved right, Undecided if it could not be
// checked. A *LimitError when addr may not present one now.
func (s *Service) ReserveToken(addr netip.Addr) (ratelimit.Attempt, error) {
	if s.limits == nil {
		return noAttempt{}, nil
	}
	a, wait := s.limits.ReserveToken(addr)
	if a == nil {
		return nil, &LimitError{RetryAfter: wait}
	}
	return a, nil
}

// settle takes a reserved attempt back unless the credential was wrong:
// right (err nil), or not decided (any error but ErrInvalidCredentials:
// the database, the request's end).
func settle(a ratelimit.Attempt, err error) {
	switch {
	case err == nil:
		a.Right()
	case !errors.Is(err, ErrInvalidCredentials):
		a.Undecided()
	}
}

// Ntfy authenticates a request to the ntfy-compatible routes. Cookies are
// ignored. No credentials means anonymous; bad ones are an error.
func (s *Service) Ntfy(ctx context.Context, r *http.Request, addr netip.Addr) (Identity, error) {
	return s.authenticate(ctx, ntfyCredentials(r), addr)
}

// Native authenticates a request to /api/v1: a bearer token, or else the
// session cookie's value (sessionID, may be empty). info is the session's
// (sessions.go): a locked session is anonymous with info.Locked, and
// info.Resend asks for the cookie to be sent again. An unknown or ended
// session is anonymous, not an error, and is not counted as a failure: a
// stale cookie is not a guess. Tokens never lock.
func (s *Service) Native(ctx context.Context, r *http.Request, sessionID string, addr netip.Addr) (id Identity, info SessionInfo, err error) {
	if c := bearerCredentials(r); c.kind != credNone {
		id, err := s.authenticate(ctx, c, addr)
		return id, SessionInfo{}, err
	}
	if sessionID == "" {
		return Identity{}, SessionInfo{}, nil
	}
	return s.nativeSession(ctx, r, sessionID)
}

func (s *Service) authenticate(ctx context.Context, c credentials, addr netip.Addr) (Identity, error) {
	switch c.kind {
	case credNone:
		return Identity{}, nil
	case credPassword:
		u, err := s.Login(ctx, c.username, c.password, addr)
		if err != nil {
			return Identity{}, err
		}
		return Identity{User: &u}, nil
	}
	// A token, or credentials that cannot be read: counted per address,
	// before the check.
	a, err := s.ReserveToken(addr)
	if err != nil {
		return Identity{}, err
	}
	id, err := Identity{}, ErrInvalidCredentials
	if c.kind == credToken {
		id, err = s.checkToken(ctx, c.token)
	}
	settle(a, err)
	return id, err
}

// Login checks a username and password. The attempt is counted before the
// password is checked, against the user name at addr, against addr and
// against the account (see ratelimit.Limiter), and taken back only when
// the password is right.
func (s *Service) Login(ctx context.Context, username, password string, addr netip.Addr) (store.User, error) {
	var a ratelimit.Attempt = noAttempt{}
	if s.limits != nil {
		var wait time.Duration
		var account bool
		if a, wait, account = s.limits.ReservePassword(addr, limitName(username)); a == nil {
			return store.User{}, &LimitError{RetryAfter: wait, Account: account}
		}
	}
	u, err := s.checkPassword(ctx, username, password)
	settle(a, err)
	return u, err
}

// limitName is the name wrong passwords count against: the user name as
// accounts have it, or "" for one no account can have (they share a count).
func limitName(username string) string {
	name, err := NormalizeUsername(username)
	if err != nil {
		return ""
	}
	return name
}

// checkPassword verifies a password against the stored hash, through the
// cache. Unknown usernames are verified against a dummy hash so that they
// take as long as wrong passwords.
func (s *Service) checkPassword(ctx context.Context, username, password string) (store.User, error) {
	if len(password) > MaxPasswordLen {
		return store.User{}, ErrInvalidCredentials
	}
	name, nameErr := NormalizeUsername(username)
	var u store.User
	err := nameErr
	if err == nil {
		u, err = s.store.UserByName(ctx, s.ws, name)
	}
	if err != nil {
		if nameErr == nil && !errors.Is(err, store.ErrNotFound) {
			return store.User{}, err
		}
		// As for a real user, a check that ended before it was made is
		// not decided (not counted), so the counts say nothing about which
		// names exist.
		if err := s.hasher.VerifyDummy(ctx, password); err != nil {
			return store.User{}, err
		}
		return store.User{}, ErrInvalidCredentials
	}
	now := s.now()
	if u.Active() && s.cache.check(u.ID, u.PasswordHash, password, now) {
		return u, nil
	}
	ok, rehash, err := s.hasher.Verify(ctx, u.PasswordHash, password)
	if err != nil {
		return store.User{}, err
	}
	if !ok || !u.Active() {
		return store.User{}, ErrInvalidCredentials
	}
	if rehash {
		if h, err := s.hasher.Hash(ctx, password); err == nil {
			if nu, err := s.store.UpdateUser(ctx, s.ws, u.ID, store.UserChange{PasswordHash: &h}); err == nil {
				u = nu
			} else {
				s.log.Warn("could not upgrade a password hash", "user", u.Username, "err", err)
			}
		}
	}
	s.cache.add(u.ID, u.PasswordHash, password, now)
	return u, nil
}

// VerifyPassword checks a signed-in user's current password (before a
// password change), counting failures as Login does.
func (s *Service) VerifyPassword(ctx context.Context, u store.User, password string, addr netip.Addr) error {
	_, err := s.Login(ctx, u.Username, password, addr)
	return err
}

func (s *Service) checkToken(ctx context.Context, token string) (Identity, error) {
	if !LooksLikeToken(token) {
		return Identity{}, ErrInvalidCredentials
	}
	t, u, err := s.store.TokenByHash(ctx, HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return Identity{}, ErrInvalidCredentials
	}
	if err != nil {
		return Identity{}, err
	}
	now := s.now().Unix()
	if !s.tokenValid(t, u, now) {
		return Identity{}, ErrInvalidCredentials
	}
	if now-t.LastUsedAt >= tokenTouchEvery {
		if err := s.store.TouchToken(ctx, t.ID, now); err != nil {
			s.log.Warn("could not record token use", "token_id", t.ID, "err", err)
		}
		t.LastUsedAt = now
	}
	return Identity{User: &u, Token: &t}, nil
}

// tokenValid: not revoked, not expired, its owner active and of this
// workspace.
func (s *Service) tokenValid(t store.Token, u store.User, now int64) bool {
	return t.RevokedAt == 0 && (t.ExpiresAt == 0 || t.ExpiresAt > now) && u.Active() &&
		u.WorkspaceID == s.ws && t.WorkspaceID == s.ws
}

// ErrAccessEnded: an open subscription's caller may no longer read one of
// its topics, or its credentials stopped being valid.
var ErrAccessEnded = errors.New("auth: access ended")

// Recheck re-validates the caller of a long-lived request (an open
// subscription, at every keepalive): the user must still exist and be
// active, the token or session still be valid (or, for a password, the
// stored password hash be the one it was verified against), and every topic
// still be readable. It returns the identity as it is now, or ErrAccessEnded.
// Errors reading the database are returned as they are; callers end the
// stream on any error.
func (s *Service) Recheck(ctx context.Context, id Identity, topics []string) (Identity, error) {
	fresh, err := s.refresh(ctx, id)
	if err != nil {
		return Identity{}, err
	}
	for _, name := range topics {
		if _, _, err := s.ReadTopic(ctx, fresh, name); err != nil {
			if errors.Is(err, ErrForbidden) {
				err = ErrAccessEnded
			}
			return Identity{}, err
		}
	}
	return fresh, nil
}

// refresh reloads the user, and the token or session, behind an identity.
func (s *Service) refresh(ctx context.Context, id Identity) (Identity, error) {
	now := s.now().Unix()
	ended := func(err error) (Identity, error) {
		if errors.Is(err, store.ErrNotFound) {
			return Identity{}, ErrAccessEnded
		}
		return Identity{}, err
	}
	switch {
	case id.User == nil:
		return id, nil
	case id.Token != nil:
		t, u, err := s.store.TokenByHash(ctx, id.Token.Hash)
		if err != nil {
			return ended(err)
		}
		if !s.tokenValid(t, u, now) {
			return Identity{}, ErrAccessEnded
		}
		return Identity{User: &u, Token: &t}, nil
	case id.SessionHash != "":
		// Ended or locked: either way the stream stops (sessions.go).
		info, err := s.CheckSession(ctx, id.SessionHash)
		if errors.Is(err, ErrSessionLocked) {
			return Identity{}, ErrAccessEnded
		}
		if err != nil {
			return ended(err)
		}
		u := info.User
		return Identity{User: &u, SessionHash: id.SessionHash}, nil
	default: // a password, checked when the request began
		u, err := s.store.UserByID(ctx, s.ws, id.User.ID)
		if err != nil {
			return ended(err)
		}
		// The password the request was verified with no longer holds once
		// the stored hash changes. A rehash on login (stronger parameters)
		// also counts as a change; such a stream just reconnects.
		if !u.Active() || u.PasswordHash != id.User.PasswordHash {
			return Identity{}, ErrAccessEnded
		}
		return Identity{User: &u}, nil
	}
}
