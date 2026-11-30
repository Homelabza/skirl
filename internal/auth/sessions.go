// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"time"

	"github.com/homelabza/skirl/internal/shorten"
	"github.com/homelabza/skirl/internal/store"
)

// Browser sessions (docs/specs/SEC2.md, "lock after inactivity"; Help:
// your-settings.md, "Signing in and the lock"). Where a session was made
// decides its rules:
//
//   - an ordinary browser tab: locks after the chosen time without use,
//     and ends for good BrowserLifetime after sign-in, however much it is
//     used (the absolute limit; ASVS 5.0 V7.3.2, NIST SP 800-63B-4 §2.1.3:
//     reauthenticate at least every 30 days at AAL1, the level a password
//     alone reaches);
//   - a browser the person said is a shared computer: locks after
//     SharedLockAfter whatever the settings say, ends SharedLifetime after
//     sign-in, and ends once its browser has been gone SharedAway (the
//     cookie is a session cookie, which the browser drops when it closes;
//     a browser that restores session cookies still finds the session
//     gone on the server);
//   - the installed app: never locks and never ends by itself; it lasts
//     until the person signs out, changes their password, is removed or
//     disabled, or someone ends it.
//
// What counts as use is the person doing something in the app (a click, a
// key, a touch, opening it), which the app reports (Active); no other
// request, and no open stream, moves the lock. A locked session is refused
// everywhere until the password is entered again (Unlock), and is not an
// end: its devices keep receiving notifications.
const (
	BrowserLifetime = 30 * 24 * time.Hour
	SharedLifetime  = 8 * time.Hour
	SharedLockAfter = 15 * time.Minute
	SharedAway      = 15 * time.Minute
	// CookieLifetime is the installed app's cookie: browsers keep none
	// longer than 400 days (RFC 6265bis), so it is sent again once a day
	// of use.
	CookieLifetime = 400 * 24 * time.Hour
	cookieRefresh  = 24 * time.Hour
	// seenEvery limits the writes that record a shared computer's
	// browser is still there.
	seenEvery = time.Minute
)

// Forever is the end of a session that has none (the installed app's):
// the last second of year 9999.
const Forever int64 = 253402300799

// LockChoices are the times "Lock after" offers, shortest first; 0 is
// Never.
var LockChoices = []time.Duration{15 * time.Minute, time.Hour, 8 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

// ValidLock reports whether d is Never or one of LockChoices.
func ValidLock(d time.Duration) bool {
	if d == 0 {
		return true
	}
	for _, c := range LockChoices {
		if d == c {
			return true
		}
	}
	return false
}

// DisplayHeader is the request header in which the app says how it runs:
// "standalone" in the installed app, "browser" in a tab. It is read when a
// session is made, and once for a session made before 1.0.0-test.12.
const DisplayHeader = "X-Skirl-Display"

// ErrSessionLocked: the session is locked; the password brings it back.
var ErrSessionLocked = errors.New("auth: session locked")

// SessionInfo is what a request's session cookie stands for.
type SessionInfo struct {
	Hash string // "" when no live session goes with the request
	Kind string // store.SessionBrowser, SessionShared, SessionInstalled; "" made before 1.0.0-test.12
	User store.User
	// Locked: the person must enter the password again.
	Locked bool
	// LockAfter is how long without use locks it (0: never); LocksAt when
	// it locks (zero: never) and EndsAt when it ends for good (zero:
	// never).
	LockAfter time.Duration
	LocksAt   time.Time
	EndsAt    time.Time
	// Resend: send the cookie again, with MaxAge seconds (0: a cookie the
	// browser drops when it closes).
	Resend bool
	MaxAge int
}

// SessionRef is the public name of a session in the lists of sessions: it
// says nothing of the cookie.
func SessionRef(hash string) string {
	sum := sha256.Sum256([]byte("skirl session ref\x00" + hash))
	return hex.EncodeToString(sum[:8])
}

// kindFromDisplay reads the header the app sends: "" when absent or
// unknown.
func kindFromDisplay(r *http.Request) string {
	if r == nil {
		return ""
	}
	switch r.Header.Get(DisplayHeader) {
	case "standalone":
		return store.SessionInstalled
	case "browser":
		return store.SessionBrowser
	}
	return ""
}

// SessionKindOf is where a session made by this request runs: the
// installed app when the app says so, else a browser tab; shared when the
// person ticked "This is a shared computer" (which wins).
func SessionKindOf(r *http.Request, shared bool) string {
	if shared {
		return store.SessionShared
	}
	if kindFromDisplay(r) == store.SessionInstalled {
		return store.SessionInstalled
	}
	return store.SessionBrowser
}

// endOf is when a session of this kind made at now ends for good.
func endOf(kind string, now time.Time) int64 {
	switch kind {
	case store.SessionInstalled:
		return Forever
	case store.SessionShared:
		return now.Add(SharedLifetime).Unix()
	}
	return now.Add(BrowserLifetime).Unix()
}

// Now is the time sessions are judged by (the server's clock, or a test's).
func (s *Service) Now() time.Time { return s.now() }

// StartSession creates an ordinary browser session for u and returns the
// cookie value.
func (s *Service) StartSession(ctx context.Context, u store.User, userAgent, ip string) (string, error) {
	id, _, err := s.StartSessionOf(ctx, u, store.SessionBrowser, userAgent, ip)
	return id, err
}

// StartSessionOf creates a session of this kind for u: the cookie value,
// and what the cookie must say.
func (s *Service) StartSessionOf(ctx context.Context, u store.User, kind, userAgent, ip string) (string, SessionInfo, error) {
	id, hash := NewSessionID()
	now := s.now()
	ss := store.Session{
		IDHash: hash, UserID: u.ID, CreatedAt: now.Unix(), LastSeenAt: now.Unix(), ExpiresAt: endOf(kind, now),
		UserAgent: shorten.Bytes(userAgent, 512), IP: ip, Kind: kind, LastActiveAt: now.Unix(),
	}
	if err := s.store.CreateSession(ctx, ss); err != nil {
		return "", SessionInfo{}, err
	}
	info := s.describe(ss, u, now)
	info.Resend = true
	return id, info, nil
}

// lockAfter is how long without use locks a session: never for the
// installed app, SharedLockAfter on a shared computer, else the shorter of
// the server's and the person's choice.
func (s *Service) lockAfter(ss store.Session, u store.User) time.Duration {
	switch ss.Kind {
	case store.SessionInstalled:
		return 0
	case store.SessionShared:
		return SharedLockAfter
	}
	server := time.Duration(0)
	if s.lockLimit != nil {
		server = s.lockLimit()
	}
	person := time.Duration(u.LockAfter) * time.Second
	switch {
	case server == 0:
		return person
	case person == 0:
		return server
	}
	return min(server, person)
}

// live: not ended. A session ends at its end time, when its user is
// disabled or of another workspace, and on a shared computer once its
// browser has been gone a while.
func (s *Service) live(ss store.Session, u store.User, now time.Time) bool {
	if ss.ExpiresAt <= now.Unix() || !u.Active() || u.WorkspaceID != s.ws {
		return false
	}
	return ss.Kind != store.SessionShared || now.Unix()-ss.LastSeenAt < int64(SharedAway/time.Second)
}

// describe works out a live session's lock and end at now.
func (s *Service) describe(ss store.Session, u store.User, now time.Time) SessionInfo {
	info := SessionInfo{Hash: ss.IDHash, Kind: ss.Kind, User: u, LockAfter: s.lockAfter(ss, u)}
	if info.LockAfter > 0 {
		info.LocksAt = time.Unix(ss.LastActiveAt, 0).Add(info.LockAfter)
		info.Locked = !now.Before(info.LocksAt)
	}
	if ss.ExpiresAt < Forever {
		info.EndsAt = time.Unix(ss.ExpiresAt, 0)
	}
	switch ss.Kind {
	case store.SessionShared:
		info.MaxAge = 0
	case store.SessionInstalled:
		info.MaxAge = int(CookieLifetime / time.Second)
	default:
		info.MaxAge = int(max(ss.ExpiresAt-now.Unix(), 1))
	}
	return info
}

// session finds the live session of a cookie value. r, when given, may
// classify a session made before 1.0.0-test.12 (DisplayHeader). A session
// that has ended is removed, and with it its devices.
func (s *Service) session(ctx context.Context, sessionID string, r *http.Request) (SessionInfo, error) {
	return s.sessionByHash(ctx, HashSessionID(sessionID), r)
}

func (s *Service) sessionByHash(ctx context.Context, hash string, r *http.Request) (SessionInfo, error) {
	ss, u, err := s.store.SessionByHash(ctx, hash)
	if errors.Is(err, store.ErrNotFound) {
		return SessionInfo{}, nil
	}
	if err != nil {
		return SessionInfo{}, err
	}
	now := s.now()
	if !s.live(ss, u, now) {
		// Ended by time: a real sign-out, so its devices go now rather
		// than at the next prune.
		if u.WorkspaceID == s.ws && u.Active() {
			if err := s.store.DeleteSession(ctx, hash); err != nil {
				s.log.Warn("could not remove an ended session", "err", err)
			}
		}
		return SessionInfo{}, nil
	}
	resend := false
	if ss.Kind == "" {
		if kind := kindFromDisplay(r); kind != "" {
			end := endOf(kind, now)
			ok, err := s.store.ClassifySession(ctx, hash, kind, now.Unix(), end)
			if err != nil {
				return SessionInfo{}, err
			}
			if ok {
				ss.Kind, ss.ExpiresAt, ss.LastActiveAt, ss.LastSeenAt, resend = kind, end, now.Unix(), now.Unix(), true
			}
		}
	}
	info := s.describe(ss, u, now)
	if info.Locked {
		return info, nil
	}
	since := now.Sub(time.Unix(ss.LastSeenAt, 0))
	switch {
	case ss.Kind == store.SessionShared && since >= seenEvery:
		err = s.store.SessionSeen(ctx, hash, now.Unix())
	case ss.Kind == store.SessionInstalled && since >= cookieRefresh:
		err = s.store.SessionSeen(ctx, hash, now.Unix())
		resend = true
	}
	if err != nil {
		return SessionInfo{}, err
	}
	info.Resend = resend
	return info, nil
}

// nativeSession is Native for a session cookie: a locked session is
// anonymous, with info saying so.
func (s *Service) nativeSession(ctx context.Context, r *http.Request, sessionID string) (Identity, SessionInfo, error) {
	info, err := s.session(ctx, sessionID, r)
	if err != nil || info.Hash == "" || info.Locked {
		return Identity{}, info, err
	}
	u := info.User
	return Identity{User: &u, SessionHash: info.Hash}, info, nil
}

// CheckSession is the session behind hash as it is now (for an open
// stream, at every keepalive and when it would lock or end): ErrAccessEnded
// once it has ended, ErrSessionLocked while it is locked.
func (s *Service) CheckSession(ctx context.Context, hash string) (SessionInfo, error) {
	info, err := s.sessionByHash(ctx, hash, nil)
	switch {
	case err != nil:
		return SessionInfo{}, err
	case info.Hash == "":
		return SessionInfo{}, ErrAccessEnded
	case info.Locked:
		return info, ErrSessionLocked
	}
	return info, nil
}

// Active records that the person used the session now: the lock counts
// from here. The app calls it for a click, a key, a touch or opening it.
func (s *Service) Active(ctx context.Context, info SessionInfo) (SessionInfo, error) {
	now := s.now()
	if err := s.store.SessionActive(ctx, info.Hash, now.Unix()); err != nil {
		return SessionInfo{}, err
	}
	if info.LockAfter > 0 {
		info.LocksAt = now.Add(info.LockAfter)
	}
	return info, nil
}

// Unlock checks the password of a session's person (a wrong one counts as
// a failed sign-in) and gives the session a new id: the cookie value to
// send. The session keeps its kind, its end and its devices.
func (s *Service) Unlock(ctx context.Context, info SessionInfo, password string, addr netip.Addr) (string, SessionInfo, error) {
	u, err := s.Login(ctx, info.User.Username, password, addr)
	if err != nil {
		return "", SessionInfo{}, err
	}
	if u.ID != info.User.ID {
		return "", SessionInfo{}, ErrInvalidCredentials
	}
	id, hash := NewSessionID()
	if err := s.store.RotateSession(ctx, info.Hash, hash, s.now().Unix()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", SessionInfo{}, ErrInvalidCredentials // ended meanwhile
		}
		return "", SessionInfo{}, err
	}
	fresh, err := s.sessionByHash(ctx, hash, nil)
	if err != nil {
		return "", SessionInfo{}, err
	}
	if fresh.Hash == "" {
		return "", SessionInfo{}, ErrInvalidCredentials
	}
	fresh.Resend = true
	return id, fresh, nil
}

// Sessions lists a person's sessions as they are now, newest first, with
// what each set up; ended ones are left out.
func (s *Service) Sessions(ctx context.Context, u store.User) ([]store.SessionView, []SessionInfo, error) {
	views, err := s.store.ListSessions(ctx, u.ID)
	if err != nil {
		return nil, nil, err
	}
	now := s.now()
	var out []store.SessionView
	var infos []SessionInfo
	for _, v := range views {
		if !s.live(v.Session, u, now) {
			continue
		}
		out = append(out, v)
		infos = append(infos, s.describe(v.Session, u, now))
	}
	return out, infos, nil
}

// EndSession deletes a session (logout), and the devices it set up.
func (s *Service) EndSession(ctx context.Context, hash string) error {
	return s.store.DeleteSession(ctx, hash)
}

// EndSessionByRef ends one of u's sessions, named as the lists name it;
// store.ErrNotFound if u has none by that name. It returns the session's
// hash.
func (s *Service) EndSessionByRef(ctx context.Context, u store.User, ref string) (string, error) {
	views, err := s.store.ListSessions(ctx, u.ID)
	if err != nil {
		return "", err
	}
	for _, v := range views {
		if SessionRef(v.IDHash) == ref {
			return v.IDHash, s.store.DeleteSession(ctx, v.IDHash)
		}
	}
	return "", store.ErrNotFound
}
