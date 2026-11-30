// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// tokenOwner is whose tokens a request is about: the caller's own, or, for
// an admin, those of ?user=<username> (listed only: createToken).
func (h *Handler) tokenOwner(r *http.Request, c caller) (store.User, error) {
	name := r.URL.Query().Get("user")
	if name == "" || strings.EqualFold(name, c.id.User.Username) {
		return *c.id.User, nil
	}
	if !c.id.Admin() {
		return store.User{}, errForbidden
	}
	return h.store.UserByName(r.Context(), h.workspaceID, strings.ToLower(name))
}

func (h *Handler) listTokens(w http.ResponseWriter, r *http.Request, c caller) {
	owner, err := h.tokenOwner(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	tokens, err := h.store.ListTokens(r.Context(), h.workspaceID, owner.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	topic := r.URL.Query().Get("topic") // ?topic=: only tokens limited to it
	out := make([]tokenJSON, 0, len(tokens))
	for _, t := range tokens {
		if topic == "" || strings.EqualFold(t.ScopeTopic, topic) {
			out = append(out, toTokenJSON(t))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// ownToken is the token in the path, if it is the caller's (or, for an
// admin, anyone's); otherwise 404, as if it did not exist.
func (h *Handler) ownToken(r *http.Request, c caller) (store.Token, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return store.Token{}, store.ErrNotFound
	}
	t, err := h.store.TokenByID(r.Context(), h.workspaceID, id)
	if err == nil && t.UserID != c.id.UserID() && !c.id.Admin() {
		err = store.ErrNotFound
	}
	return t, err
}

type renameTokenRequest struct {
	Name string `json:"name"`
}

// renameToken changes a token's name.
func (h *Handler) renameToken(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.ownToken(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in renameTokenRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := auth.CheckTokenName(in.Name); err != nil {
		h.fail(w, r, err)
		return
	}
	if t, err = h.store.UpdateToken(r.Context(), h.workspaceID, t.ID, store.TokenChange{Name: &in.Name}); err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("token renamed", "token", t.ID, "owner", t.Username, "by", c.id.User.Username)
	writeJSON(w, http.StatusOK, toTokenJSON(t))
}

// rotateToken replaces a token with a new secret, same name, scope, rights
// and expiry, and revokes the old one at once. The secret is returned once,
// so only to the token's owner (SEC3): an admin who rotated someone's
// token would hold a secret that acts as them. Admins revoke instead.
// A token that can read needs the current password, in the body
// ({"password": ...}), as making one does (SEC3, AUTH7).
func (h *Handler) rotateToken(w http.ResponseWriter, r *http.Request, c caller) {
	old, err := h.ownToken(r, c)
	if err == nil && old.UserID != c.id.UserID() {
		err = errTokenNotYours
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in passwordConfirm
	if r.ContentLength != 0 {
		if err := decodeBody(w, r, &in); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	if old.CanRead {
		if err := h.confirmPassword(r, c, in.Password); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	secret, t, err := h.auth.RotateToken(r.Context(), old, store.TokenMadeBySession)
	if errors.Is(err, store.ErrNotFound) {
		err = errTokenNotActive
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	t.Username = old.Username
	h.log.Info("token rotated", "old", old.ID, "new", t.ID, "owner", old.Username, "by", c.id.User.Username)
	out := toTokenJSON(t)
	out.Token = secret
	writeJSON(w, http.StatusCreated, out)
}

// adminTokens lists every user's tokens, never their secrets.
func (h *Handler) adminTokens(w http.ResponseWriter, r *http.Request, _ caller) {
	tokens, err := h.store.ListTokens(r.Context(), h.workspaceID, 0)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]tokenJSON, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, toTokenJSON(t))
	}
	writeJSON(w, http.StatusOK, out)
}

type createTokenRequest struct {
	Name       string `json:"name"`
	Topic      string `json:"topic"`
	CanRead    bool   `json:"can_read"`
	CanPublish bool   `json:"can_publish"`
	// ExpiresIn is a length of time such as "12 hours" or "30 days" (or
	// "12h", "30d"), read by auth.ParseExpiry; empty means never.
	ExpiresIn string `json:"expires_in"`
	// Password: the caller's current one, needed for a token that can read.
	Password string `json:"password"`
}

// passwordConfirm is the body of a rotation: the current password, for a
// token that can read.
type passwordConfirm struct {
	Password string `json:"password"`
}

// confirmPassword checks the caller's current password before a token that
// can read is made or rotated (SEC3, AUTH7). A session alone, taken for a
// moment on a shared or unlocked computer, could otherwise leave behind a
// credential that reads everything the person may for as long as it
// lives, past a password change and Sign out everywhere. None given:
// 40372. A wrong one counts as a failed sign-in, as at a password change.
// A token that can only send needs none: Connect a system makes those in
// one step, and they read nothing.
func (h *Handler) confirmPassword(r *http.Request, c caller, password string) error {
	if password == "" {
		return errPasswordNeeded
	}
	return h.auth.VerifyPassword(r.Context(), *c.id.User, password, c.fail)
}

// createToken returns the new token once, in "token". A token is made by
// the person it belongs to (SEC3): an admin's ?user= lists someone's
// tokens but makes none in their name (`skirl token create <user>`, on
// the server, does).
func (h *Handler) createToken(w http.ResponseWriter, r *http.Request, c caller) {
	owner, err := h.tokenOwner(r, c)
	if err == nil && owner.ID != c.id.UserID() {
		err = errTokenNotYours
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in createTokenRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	var expires time.Duration
	if in.ExpiresIn != "" {
		if expires, err = auth.ParseExpiry(in.ExpiresIn); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	// A non-admin may scope a token only to a topic they can use; one that
	// does not exist gets the same 403.
	if in.Topic != "" && !c.id.Admin() {
		if _, _, err := h.auth.UsableTopic(r.Context(), c.id, in.Topic); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	// The password last, once the request is otherwise good: a name or
	// expiry to correct does not cost a failed sign-in.
	if in.CanRead {
		if err := auth.CheckTokenName(in.Name); err != nil {
			h.fail(w, r, err)
			return
		}
		if err := h.confirmPassword(r, c, in.Password); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	secret, t, err := h.auth.CreateToken(r.Context(), auth.NewToken{
		UserID: owner.ID, Name: in.Name, Topic: in.Topic, Read: in.CanRead, Publish: in.CanPublish, ExpiresIn: expires,
		MadeBy: store.TokenMadeBySession,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	t.Username = owner.Username
	h.log.Info("token created", "token", t.ID, "owner", owner.Username, "name", t.Name, "topic", t.ScopeTopic,
		"read", t.CanRead, "publish", t.CanPublish, "by", c.id.User.Username)
	out := toTokenJSON(t)
	out.Token = secret
	writeJSON(w, http.StatusCreated, out)
}

// deleteToken revokes one of the caller's tokens (an admin's: anyone's).
// Someone else's token is a 404, as if it did not exist.
func (h *Handler) deleteToken(w http.ResponseWriter, r *http.Request, c caller) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.fail(w, r, store.ErrNotFound)
		return
	}
	t, err := h.store.TokenByID(ctx, h.workspaceID, id)
	if err == nil && t.UserID != c.id.UserID() && !c.id.Admin() {
		err = store.ErrNotFound
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.store.RevokeToken(ctx, h.workspaceID, id, h.now().Unix()); err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("token revoked", "token", id, "owner", t.Username, "by", c.id.User.Username)
	h.changed("tokens", toCaller|toAdmins, t.UserID, "") // the owner's pages, whoever revoked it
	w.WriteHeader(http.StatusNoContent)
}
