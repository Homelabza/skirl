// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

type setupRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
}

// setupAdmin creates the first admin and signs them in, only with the
// setup token in X-Setup-Token (docs/specs/SEC2.md, AUTH4). A wrong one
// counts as a bad token, before it is compared. Once anyone has had an
// account it answers 409, for good (store migration 0024).
func (h *Handler) setupAdmin(w http.ResponseWriter, r *http.Request, c caller) {
	ctx := r.Context()
	if open, err := h.setupOpen(ctx); err != nil || !open {
		if err == nil {
			err = errSetupDone
		}
		h.fail(w, r, err)
		return
	}
	if len(h.setupHash) > 0 {
		a, err := h.auth.ReserveToken(c.fail)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !auth.SetupTokenMatches(h.setupHash, r.Header.Get("X-Setup-Token")) {
			h.fail(w, r, errForbidden)
			return
		}
		a.Right()
	}
	var in setupRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	u, err := h.auth.CreateFirstAdmin(ctx, auth.NewUser{Username: in.Username, Password: in.Password, DisplayName: in.DisplayName})
	if errors.Is(err, store.ErrConflict) {
		err = errSetupDone // someone else was faster
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("first admin created", "user", u.Username)
	// The token has done its work: nothing of it is kept.
	if err := h.store.SetSetting(ctx, h.workspaceID, settings.KeySetupTokenHash, ""); err != nil {
		h.log.Warn("could not forget the setup token", "err", err)
	}
	if err := h.startSession(w, r, u, c); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toUserJSON(u))
}

// setupOpen reports whether the first admin may still be made: nobody has
// an account, and nobody ever had one (settings.KeySetupClosed, which the
// database sets with the first account, however it was made).
func (h *Handler) setupOpen(ctx context.Context) (bool, error) {
	n, err := h.store.CountUsers(ctx, h.workspaceID)
	if err != nil || n > 0 {
		return false, err
	}
	rows, err := h.store.Settings(ctx, h.workspaceID, settings.KeySetupClosed)
	if err != nil {
		return false, err
	}
	_, closed := rows[settings.KeySetupClosed]
	return !closed, nil
}

// startSession signs u in from the setup wizard: an installed app's
// session when the app says it runs installed, else a browser tab's.
func (h *Handler) startSession(w http.ResponseWriter, r *http.Request, u store.User, c caller) error {
	_, err := h.startSessionOf(w, r, u, c, auth.SessionKindOf(r, false))
	return err
}

// startSessionOf makes a session of this kind for u and sets its cookie.
func (h *Handler) startSessionOf(w http.ResponseWriter, r *http.Request, u store.User, c caller, kind string) (auth.SessionInfo, error) {
	sid, info, err := h.auth.StartSessionOf(r.Context(), u, kind, r.UserAgent(), c.addr.String())
	if err != nil {
		return auth.SessionInfo{}, err
	}
	h.setSession(w, r, sid, info.MaxAge)
	return info, nil
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	// Shared: "This is a shared computer" (SEC2): the session locks after
	// 15 minutes and ends when the browser closes.
	Shared bool `json:"shared"`
}

// login checks a username and password and sets the session cookie. A
// session this browser held before (locked, or someone else's) ends: one
// browser holds one sign-in.
func (h *Handler) login(w http.ResponseWriter, r *http.Request, c caller) {
	var in loginRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	u, err := h.auth.Login(r.Context(), in.Username, in.Password, c.fail)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.endSession(r, c.session.Hash); err != nil {
		h.fail(w, r, err)
		return
	}
	info, err := h.startSessionOf(w, r, u, c, auth.SessionKindOf(r, in.Shared))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toMeJSON(u, info))
}

// endSession ends a session ("" for none) and the streams it opened, and
// with it the devices it set up (DEV1).
func (h *Handler) endSession(r *http.Request, hash string) error {
	if hash == "" {
		return nil
	}
	if err := h.auth.EndSession(r.Context(), hash); err != nil {
		return err
	}
	h.hub.EndSession(hash)
	return nil
}

// logout ends the session of the cookie, if any, locked or not, with the
// devices it set up and its open streams, and clears the cookie. It sends
// no Clear-Site-Data (SEC3, A1): browsers hold back an answer carrying it
// until the clearing is done, and for "cache" Chromium looks at every entry
// of the whole HTTP cache, every site's, which took minutes on a big
// profile. Nothing of anyone's is in that cache to clear: every answer
// that carries data, files included, is no-store (DEV2), and the app
// forgets what it keeps itself (web/src/session/forget.ts).
func (h *Handler) logout(w http.ResponseWriter, r *http.Request, c caller) {
	if err := h.endSession(r, c.session.Hash); err != nil {
		h.fail(w, r, err)
		return
	}
	name, secure := h.cookieName(r)
	clearSessionCookie(w, name, secure)
	if !secure {
		clearSessionCookie(w, httpsSessionCookie, true) // see setSession
	}
	if c.session.Hash != "" {
		h.changed("sessions", toCaller|toAdmins, c.session.User.ID, "")
		h.changed("devices", toCaller|toAdmins, c.session.User.ID, "")
	}
	w.WriteHeader(http.StatusNoContent)
}

// meJSON is the signed-in user, and what the web app must know of the
// server's settings: whether its page may load images from other sites
// (docs/specs/M6b.md, section 8), and for a session its lock
// (native_sessions.go).
type meJSON struct {
	userJSON
	LoadExternalImages bool         `json:"load_external_images"`
	Session            *sessionJSON `json:"session,omitempty"`
}

func (h *Handler) toMeJSON(u store.User, info auth.SessionInfo) meJSON {
	out := meJSON{userJSON: toUserJSON(u)}
	if h.settings != nil {
		out.LoadExternalImages = h.settings.Get().Messages.ExternalImages
	}
	if info.Hash != "" {
		s := h.toSessionJSON(info)
		out.Session = &s
	}
	return out
}

// me returns the signed-in user.
func (h *Handler) me(w http.ResponseWriter, _ *http.Request, c caller) {
	writeJSON(w, http.StatusOK, h.toMeJSON(*c.id.User, c.session))
}

type passwordRequest struct {
	Current string `json:"current"`
	New     string `json:"new"`
}

// passwordChangedJSON answers a password change: the caller's tokens made
// before it that still work, for the app to ask whether to revoke them
// (SEC3, AUTH7). A session taken before the change could have made one.
type passwordChangedJSON struct {
	TokensBefore []tokenJSON `json:"tokens_before"`
}

// changePassword needs the current password (a wrong one counts as a
// failed login), ends the user's other sessions, and answers with the
// tokens that still work, made before the change. It revokes none: the
// person chooses, and the app revokes those with DELETE /api/v1/tokens/{id}.
func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request, c caller) {
	var in passwordRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := h.auth.VerifyPassword(ctx, *c.id.User, in.Current, c.fail); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.auth.SetPassword(ctx, c.id.UserID(), in.New, c.id.SessionHash); err != nil {
		h.fail(w, r, err)
		return
	}
	// The other sessions ended, with their devices: their open tabs too.
	h.hub.EndSessions(hub.User{WorkspaceID: h.workspaceID, UserID: c.id.UserID()}, c.id.SessionHash)
	h.changed("sessions", toCaller|toAdmins, c.id.UserID(), "")
	h.changed("devices", toCaller|toAdmins, c.id.UserID(), "")
	tokens, err := h.store.ListTokens(ctx, h.workspaceID, c.id.UserID())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := passwordChangedJSON{TokensBefore: []tokenJSON{}}
	now := h.now().Unix()
	for _, t := range tokens {
		if t.RevokedAt == 0 && (t.ExpiresAt == 0 || t.ExpiresAt > now) {
			out.TokensBefore = append(out.TokensBefore, toTokenJSON(t))
		}
	}
	writeJSON(w, http.StatusOK, out)
}
