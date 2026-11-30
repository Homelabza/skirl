// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// errLockInvalid: "Lock after" is Never or one of the choices.
var errLockInvalid = errParamInvalid.with("lock_after must be 0 (never), 900 (15 minutes), 3600 (1 hour), 28800 (8 hours), 86400 (1 day) or 604800 (7 days) seconds")

// Lock after inactivity, the absolute limit and the sessions lists
// (docs/specs/SEC2.md; auth/sessions.go has the rules). The server decides
// everything: the app reports use, shows the warning and the sign-in
// screen, and is refused once the session is locked.

// sessionJSON is the caller's session as the app needs it: where it was
// made, its lock, and how long until it locks or ends (in seconds from
// now, so the browser's clock does not matter).
type sessionJSON struct {
	// Kind: browser, shared, installed, or legacy (made before
	// 1.0.0-test.12, until the app uses it).
	Kind string `json:"kind"`
	// LockAfter is how long without use locks it (seconds; 0: never).
	LockAfter int64 `json:"lock_after"`
	LocksIn   int64 `json:"locks_in,omitempty"`
	EndsIn    int64 `json:"ends_in,omitempty"`
	// ServerLockAfter is the admin's "Lock after", the longest a person may
	// choose; OwnLockAfter the person's own (0: the server's).
	ServerLockAfter int64 `json:"server_lock_after"`
	OwnLockAfter    int64 `json:"own_lock_after"`
}

func kindJSON(kind string) string {
	if kind == "" {
		return "legacy"
	}
	return kind
}

func seconds(d time.Duration) int64 { return int64(d / time.Second) }

func (h *Handler) toSessionJSON(info auth.SessionInfo) sessionJSON {
	now := h.auth.Now()
	out := sessionJSON{Kind: kindJSON(info.Kind), LockAfter: seconds(info.LockAfter),
		ServerLockAfter: seconds(h.settings.Get().SignIn.LockAfter), OwnLockAfter: info.User.LockAfter}
	if !info.LocksAt.IsZero() {
		out.LocksIn = max(seconds(info.LocksAt.Sub(now)), 0)
	}
	if !info.EndsAt.IsZero() {
		out.EndsIn = max(seconds(info.EndsAt.Sub(now)), 1)
	}
	return out
}

// lockedJSON is 40140 with whose session it is: the sign-in screen asks
// for that person's password (as a computer's lock screen names its user).
type lockedJSON struct {
	*apiError
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

func writeLocked(w http.ResponseWriter, info auth.SessionInfo) {
	writeJSON(w, errSessionLocked.HTTP, lockedJSON{apiError: errSessionLocked, Username: info.User.Username, DisplayName: info.User.DisplayName})
}

// activity serves POST /api/v1/auth/activity: the person did something in
// the app (a click, a key, a touch, opening it), so the lock counts from
// now. The app sends it at most once a minute while in use, never from a
// timer of its own. A locked session gets 40140 (native).
func (h *Handler) activity(w http.ResponseWriter, r *http.Request, c caller) {
	info, err := h.auth.Active(r.Context(), c.session)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toSessionJSON(info))
}

type unlockRequest struct {
	Password string `json:"password"`
}

// unlock serves POST /api/v1/auth/unlock: the password of the person whose
// session the cookie holds (a wrong one counts as a failed sign-in) brings
// a locked session back, under a new id, with everything it had: its
// devices, its end, the page the person was on. Without a live session,
// 40101: sign in instead.
func (h *Handler) unlock(w http.ResponseWriter, r *http.Request, c caller) {
	var in unlockRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if c.session.Hash == "" {
		writeError(w, h.log, r, errUnauthorized)
		return
	}
	sid, info, err := h.auth.Unlock(r.Context(), c.session, in.Password, c.fail)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	// Streams still open under the old id end; the tabs reconnect.
	h.hub.EndSession(c.session.Hash)
	h.setSession(w, r, sid, info.MaxAge)
	h.changed("sessions", toCaller|toAdmins, info.User.ID, "")
	writeJSON(w, http.StatusOK, h.toMeJSON(info.User, info))
}

// sessionRowJSON is one session in a list of someone's sessions.
type sessionRowJSON struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Current      bool     `json:"current"`
	Locked       bool     `json:"locked"`
	CreatedAt    int64    `json:"created_at"`
	LastActiveAt int64    `json:"last_active_at"`
	LastSeenAt   int64    `json:"last_seen_at"`
	EndsAt       int64    `json:"ends_at,omitempty"` // 0: never
	UserAgent    string   `json:"user_agent"`
	IP           string   `json:"ip"`
	Devices      []string `json:"devices"`
}

func (h *Handler) sessionRows(r *http.Request, u store.User, current string) ([]sessionRowJSON, error) {
	views, infos, err := h.auth.Sessions(r.Context(), u)
	if err != nil {
		return nil, err
	}
	out := make([]sessionRowJSON, 0, len(views))
	for i, v := range views {
		row := sessionRowJSON{ID: auth.SessionRef(v.IDHash), Kind: kindJSON(v.Kind), Current: v.IDHash == current,
			Locked: infos[i].Locked, CreatedAt: v.CreatedAt, LastActiveAt: v.LastActiveAt, LastSeenAt: v.LastSeenAt,
			UserAgent: v.UserAgent, IP: v.IP, Devices: v.Devices}
		if row.Devices == nil {
			row.Devices = []string{}
		}
		if !infos[i].EndsAt.IsZero() {
			row.EndsAt = infos[i].EndsAt.Unix()
		}
		out = append(out, row)
	}
	return out, nil
}

// ownSessions serves GET /api/v1/auth/sessions: the caller's sessions,
// this one marked.
func (h *Handler) ownSessions(w http.ResponseWriter, r *http.Request, c caller) {
	out, err := h.sessionRows(r, *c.id.User, c.id.SessionHash)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// endOwnSession serves DELETE /api/v1/auth/sessions/{id}: one of the
// caller's sessions ends, with the devices it set up and its open tabs.
// Ending this one is signing out.
func (h *Handler) endOwnSession(w http.ResponseWriter, r *http.Request, c caller) {
	hash, err := h.auth.EndSessionByRef(r.Context(), *c.id.User, r.PathValue("id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.hub.EndSession(hash)
	h.changed("devices", toCaller|toAdmins, c.id.UserID(), "")
	if hash == c.id.SessionHash {
		// As logout: no Clear-Site-Data, which would hold this answer back
		// (SEC3, A1).
		name, secure := h.cookieName(r)
		clearSessionCookie(w, name, secure)
	}
	w.WriteHeader(http.StatusNoContent)
}

type lockRequest struct {
	// LockAfter in seconds: 0 (the server's), or one of the choices.
	LockAfter *int64 `json:"lock_after"`
}

// setOwnLock serves PUT /api/v1/auth/lock: the person's own "Lock after",
// which applies when shorter than the server's.
func (h *Handler) setOwnLock(w http.ResponseWriter, r *http.Request, c caller) {
	var in lockRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if in.LockAfter == nil || !auth.ValidLock(time.Duration(*in.LockAfter)*time.Second) {
		h.fail(w, r, errLockInvalid)
		return
	}
	if err := h.store.SetLockAfter(r.Context(), c.id.UserID(), *in.LockAfter); err != nil {
		h.fail(w, r, err)
		return
	}
	info, err := h.auth.CheckSession(r.Context(), c.id.SessionHash)
	if errors.Is(err, auth.ErrSessionLocked) {
		// Locked by the new choice itself: as any request of a locked
		// session is answered (native), so the app goes to its lock screen.
		writeLocked(w, info)
		return
	}
	if err != nil {
		// Ended meanwhile.
		writeError(w, h.log, r, accessError(err))
		return
	}
	writeJSON(w, http.StatusOK, h.toSessionJSON(info))
}

// userSessions serves GET /api/v1/users/{id}/sessions: an admin's view of
// someone's sessions.
func (h *Handler) userSessions(w http.ResponseWriter, r *http.Request, c caller) {
	u, err := h.userFromPath(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out, err := h.sessionRows(r, u, c.id.SessionHash)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// endUserSession serves DELETE /api/v1/users/{id}/sessions/{sid}: an
// admin ends one of someone's sessions, with its devices and its tabs.
func (h *Handler) endUserSession(w http.ResponseWriter, r *http.Request, c caller) {
	u, err := h.userFromPath(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	hash, err := h.auth.EndSessionByRef(r.Context(), u, r.PathValue("sid"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.hub.EndSession(hash)
	h.changed("devices", toCaller|toAdmins, u.ID, "")
	h.changed("sessions", toCaller, u.ID, "")
	h.log.Info("session ended", "user", u.Username, "by", c.id.User.Username)
	w.WriteHeader(http.StatusNoContent)
}

// sessionDeadline is when the stream of a session must look at it again:
// when it would lock or end (zero: never, or no session).
func (h *Handler) sessionDeadline(ctx context.Context, id auth.Identity) time.Time {
	if id.SessionHash == "" {
		return time.Time{}
	}
	info, err := h.auth.CheckSession(ctx, id.SessionHash)
	if err != nil {
		return h.auth.Now() // locked or ended already: look now
	}
	at := info.LocksAt
	if !info.EndsAt.IsZero() && (at.IsZero() || info.EndsAt.Before(at)) {
		at = info.EndsAt
	}
	return at
}

// signInJSON is Admin → Settings → Sign-in: the admin's "Lock after", and
// the rules no setting changes, so the page can say them (seconds).
type signInJSON struct {
	LockAfter       int64   `json:"lock_after"`
	LockChoices     []int64 `json:"lock_choices"`
	BrowserLifetime int64   `json:"browser_lifetime"`
	SharedLockAfter int64   `json:"shared_lock_after"`
	SharedLifetime  int64   `json:"shared_lifetime"`
	SharedAway      int64   `json:"shared_away"`
}

func toSignInJSON(s settings.SignIn) signInJSON {
	out := signInJSON{LockAfter: seconds(s.LockAfter), BrowserLifetime: seconds(auth.BrowserLifetime),
		SharedLockAfter: seconds(auth.SharedLockAfter), SharedLifetime: seconds(auth.SharedLifetime), SharedAway: seconds(auth.SharedAway)}
	for _, c := range auth.LockChoices {
		out.LockChoices = append(out.LockChoices, seconds(c))
	}
	return out
}

// signInPatchJSON is what an admin may change: "Lock after" (seconds).
type signInPatchJSON struct {
	LockAfter int64 `json:"lock_after"`
}

func (j signInPatchJSON) settings() settings.SignIn {
	return settings.SignIn{LockAfter: time.Duration(j.LockAfter) * time.Second}
}
