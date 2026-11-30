// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// The part of ntfy's account API that integrations call (docs/specs/M6a.md,
// section 1.2; shapes captured from ntfy v2.38.2 with auth on, in
// testdata/ntfy). Home Assistant's integration (aiontfy) signs in with
// GET /v1/account and makes itself a token with POST /v1/account/token;
// PATCH and DELETE complete the token calls; GET /<topics>/auth is what the
// Android app and aiontfy check before subscribing. Authenticated like the
// other ntfy routes: Basic or Bearer, never cookies.

const (
	// defaultTokenLife is how long a token made without "expires" lasts,
	// as in ntfy.
	defaultTokenLife = 72 * time.Hour
	// ntfyTokenLabel names a token whose caller sent no label.
	ntfyTokenLabel = "Created by an ntfy client" //nolint:gosec // G101: a token's name, not a credential
	maxAccountBody = 4 << 10
)

type accountLimitsJSON struct {
	Basis                    string `json:"basis"`
	Messages                 int64  `json:"messages"`
	MessagesExpiryDuration   int64  `json:"messages_expiry_duration"`
	Emails                   int64  `json:"emails"`
	Calls                    int64  `json:"calls"`
	Reservations             int64  `json:"reservations"`
	AttachmentTotalSize      int64  `json:"attachment_total_size"`
	AttachmentFileSize       int64  `json:"attachment_file_size"`
	AttachmentExpiryDuration int64  `json:"attachment_expiry_duration"`
	AttachmentBandwidth      int64  `json:"attachment_bandwidth"`
}

type accountStatsJSON struct {
	Messages                     int64 `json:"messages"`
	MessagesRemaining            int64 `json:"messages_remaining"`
	Emails                       int64 `json:"emails"`
	EmailsRemaining              int64 `json:"emails_remaining"`
	Calls                        int64 `json:"calls"`
	CallsRemaining               int64 `json:"calls_remaining"`
	Reservations                 int64 `json:"reservations"`
	ReservationsRemaining        int64 `json:"reservations_remaining"`
	AttachmentTotalSize          int64 `json:"attachment_total_size"`
	AttachmentTotalSizeRemaining int64 `json:"attachment_total_size_remaining"`
	ResetAt                      int64 `json:"reset_at"`
}

type accountTokenJSON struct {
	Token      string `json:"token"`
	Label      string `json:"label,omitempty"`
	LastAccess int64  `json:"last_access,omitempty"`
	LastOrigin string `json:"last_origin,omitempty"`
	Expires    int64  `json:"expires,omitempty"`
}

type accountJSON struct {
	Username string             `json:"username"`
	Role     string             `json:"role,omitempty"`
	Tokens   []accountTokenJSON `json:"tokens,omitempty"`
	Limits   accountLimitsJSON  `json:"limits"`
	Stats    accountStatsJSON   `json:"stats"`
}

// accountGet answers GET /v1/account: the caller's account, or for an
// anonymous caller ntfy's "*" entry. Skirl keeps no secrets of tokens, so
// a token is listed in its masked form; Skirl has no per-user message
// counts, no e-mail, calls, reservations or (until M6b) attachments, which
// give ntfy's values for a server without them.
//
// A token narrowed to one topic or to reading or publishing only (which
// ntfy has not) learns only its owner's user name and itself: no role, no
// other token (SEC1 AUTHZ3: a leaked send-only token must not tell its
// finder whether its owner is an admin, or what else they run). The user
// name stays: Home Assistant compares it with the account it was set up
// with (homeassistant/components/ntfy/config_flow.py), and aiontfy needs
// only username and stats to read the answer (role and tokens are
// optional there). Full-rights tokens, passwords and anonymous callers get
// ntfy's answer.
func (h *Handler) accountGet(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	out := accountJSON{Username: "*", Role: "anonymous"}
	if !c.id.Anonymous() {
		u := c.id.User
		out.Username, out.Role = u.Username, "user"
		if u.Role == store.RoleAdmin {
			out.Role = "admin"
		}
		tokens, err := h.accountTokens(r, c)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !c.id.Unrestricted() {
			out.Role = ""
		}
		now := h.now().Unix()
		for _, t := range tokens {
			if t.RevokedAt != 0 || (t.ExpiresAt != 0 && t.ExpiresAt <= now) {
				continue
			}
			out.Tokens = append(out.Tokens, toAccountToken(t, ""))
		}
	}
	class := h.limits.ClassOf(c.visitor())
	perDay := int64(0)
	if class.RequestEvery > 0 {
		perDay = int64(24 * time.Hour / class.RequestEvery)
	}
	out.Limits = accountLimitsJSON{Basis: "ip", Messages: perDay, MessagesExpiryDuration: int64(h.defaultRetention()) * 86400}
	out.Stats = accountStatsJSON{MessagesRemaining: perDay, ResetAt: nextMidnight(h.now())}
	// Attachments (M6b): the limits in force, and what the caller holds.
	if h.attach != nil {
		lim := h.attach.Limits()
		out.Limits.AttachmentFileSize, out.Limits.AttachmentTotalSize = lim.FileSizeLimit, lim.VisitorSizeLimit
		out.Limits.AttachmentExpiryDuration = int64(lim.AttachmentExpiry / time.Second)
		out.Limits.AttachmentBandwidth = lim.VisitorDailyBytes
		used, _, err := h.store.FileUsage(r.Context(), h.workspaceID, ownerOf(c).Key(), h.now().Unix())
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out.Stats.AttachmentTotalSize, out.Stats.AttachmentTotalSizeRemaining = used, max(0, lim.VisitorSizeLimit-used)
	}
	writeJSON(w, http.StatusOK, out)
}

// accountTokens is what GET /v1/account lists: the caller's tokens, or for
// a narrowed token only itself (accountGet).
func (h *Handler) accountTokens(r *http.Request, c caller) ([]store.Token, error) {
	if c.id.Token != nil && !c.id.Unrestricted() {
		return []store.Token{*c.id.Token}, nil
	}
	return h.store.ListTokens(r.Context(), h.workspaceID, c.id.User.ID)
}

// defaultRetention is how many days a new topic keeps its messages.
func (h *Handler) defaultRetention() int { return h.settings.Get().RetentionDays }

func nextMidnight(now time.Time) int64 {
	y, m, d := now.UTC().Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC).Unix()
}

func toAccountToken(t store.Token, origin string) accountTokenJSON {
	last := t.LastUsedAt
	if last == 0 {
		last = t.CreatedAt
	}
	return accountTokenJSON{Token: auth.DisplayToken(t.DisplayPrefix), Label: t.Name, LastAccess: last, LastOrigin: origin, Expires: t.ExpiresAt}
}

type accountTokenRequest struct {
	Token   string  `json:"token"`
	Label   *string `json:"label"`
	Expires *int64  `json:"expires"`
}

// readAccountBody reads an optional JSON body, as ntfy does: an empty
// body is fine, unknown fields are ignored.
func readAccountBody(w http.ResponseWriter, r *http.Request) (accountTokenRequest, error) {
	var in accountTokenRequest
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAccountBody))
	if err != nil {
		return in, errJSONBodyTooLarge
	}
	if len(b) > 0 && json.Unmarshal(b, &in) != nil {
		return in, errJSONInvalid
	}
	return in, nil
}

// accountCaller is the signed-in caller allowed to revoke tokens: not
// anonymous (401), and not a token narrowed to a topic or to reading or
// publishing only (403).
func accountCaller(c caller) (*store.User, error) {
	if c.id.Anonymous() {
		return nil, errUnauthorized
	}
	if !c.id.Unrestricted() {
		return nil, errForbidden
	}
	return c.id.User, nil
}

// passwordCaller is the caller allowed to make or change tokens: signed in
// with a user name and password (Basic, or ?auth= carrying them). Any token
// gets 403, full rights or not: a token can never create or extend tokens
// (the M2 rule), though ntfy lets one. Revoking stays open to tokens.
func passwordCaller(c caller) (*store.User, error) {
	if c.id.Anonymous() {
		return nil, errUnauthorized
	}
	if c.id.Token != nil {
		return nil, errForbidden
	}
	return c.id.User, nil
}

// expiryFrom turns ntfy's "expires" (Unix seconds; 0 never; absent the
// default) into a lifetime.
func (h *Handler) expiryFrom(expires *int64, otherwise time.Duration) (time.Duration, error) {
	switch {
	case expires == nil:
		return otherwise, nil
	case *expires == 0:
		return 0, nil
	}
	life := time.Unix(*expires, 0).Sub(h.now())
	if life <= 0 {
		return 0, errAccountExpiry
	}
	return life, nil
}

// accountTokenCreate answers POST /v1/account/token: a new unscoped token
// of the caller's, which may read and publish whatever they may. Only with
// a password.
func (h *Handler) accountTokenCreate(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	u, err := passwordCaller(c)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	in, err := readAccountBody(w, r)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	life, err := h.expiryFrom(in.Expires, defaultTokenLife)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	label := ntfyTokenLabel
	if in.Label != nil && *in.Label != "" {
		label = *in.Label
	}
	secret, t, err := h.auth.CreateToken(r.Context(), auth.NewToken{UserID: u.ID, Name: label, Read: true, Publish: true, ExpiresIn: life, MadeBy: store.TokenMadeByPassword})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("token created through the ntfy account API", "user", u.Username, "token", t.ID, "label", label)
	out := toAccountToken(t, c.addr.String())
	out.Token, out.LastAccess = secret, h.now().Unix()
	writeJSON(w, http.StatusOK, out)
}

// accountToken finds the token a PATCH or DELETE names: the given secret,
// or with none the token the caller signed in with (DELETE only: PATCH
// needs a password). Another user's token
// and an unknown one are both 404 (ntfy answers 500).
func (h *Handler) accountToken(r *http.Request, c caller, secret string) (store.Token, error) {
	if secret == "" {
		if c.id.Token == nil {
			return store.Token{}, errNoTokenProvided
		}
		return *c.id.Token, nil
	}
	if !auth.LooksLikeToken(secret) {
		return store.Token{}, errNoSuchThing
	}
	t, _, err := h.store.TokenByHash(r.Context(), auth.HashToken(secret))
	if errors.Is(err, store.ErrNotFound) || (err == nil && (t.UserID != c.id.UserID() || t.WorkspaceID != h.workspaceID || t.RevokedAt != 0)) {
		return store.Token{}, errNoSuchThing
	}
	return t, err
}

// accountTokenUpdate answers PATCH /v1/account/token: a new label, a new
// expiry, or with neither the expiry pushed 72 hours on, as in ntfy. Only
// with a password.
func (h *Handler) accountTokenUpdate(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	u, err := passwordCaller(c)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	in, err := readAccountBody(w, r)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	t, err := h.accountToken(r, c, in.Token)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var change store.TokenChange
	if in.Label != nil {
		if err := auth.CheckTokenName(*in.Label); err != nil {
			h.fail(w, r, err)
			return
		}
		change.Name = in.Label
	}
	if in.Expires != nil || in.Label == nil {
		life, err := h.expiryFrom(in.Expires, defaultTokenLife)
		if err != nil {
			writeError(w, h.log, r, err)
			return
		}
		at := int64(0)
		if life > 0 {
			at = h.now().Add(life).Unix()
		}
		change.ExpiresAt = &at
	}
	t, err = h.store.UpdateToken(r.Context(), h.workspaceID, t.ID, change)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("token changed through the ntfy account API", "user", u.Username, "token", t.ID)
	writeJSON(w, http.StatusOK, toAccountToken(t, ""))
}

// accountTokenDelete answers DELETE /v1/account/token: the token named in
// X-Token (DELETE has no body), or the caller's own. A full-rights token
// may: revoking is safe.
func (h *Handler) accountTokenDelete(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	u, err := accountCaller(c)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	secret := r.Header.Get("X-Token")
	if secret == "" {
		secret = r.Header.Get("Token")
	}
	t, err := h.accountToken(r, c, secret)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.store.RevokeToken(r.Context(), h.workspaceID, t.ID, h.now().Unix()); err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("token revoked through the ntfy account API", "user", u.Username, "token", t.ID)
	writeJSON(w, http.StatusOK, successJSON{Success: true})
}

type successJSON struct {
	Success bool `json:"success"`
}

// topicAuth answers GET /<topics>/auth: 200 if the caller may read every
// listed topic, else 403 as a subscription would be refused.
func (h *Handler) topicAuth(w http.ResponseWriter, r *http.Request) {
	names, err := parseTopicList(r.PathValue("topics"))
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	c := callerOf(r)
	for _, name := range names {
		if _, _, err := h.auth.ReadTopic(r.Context(), c.id, name); err != nil {
			writeError(w, h.log, r, accessError(err))
			return
		}
	}
	writeJSON(w, http.StatusOK, successJSON{Success: true})
}

type versionJSON struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// version answers GET /v1/version as ntfy (2.17 and later) does: the
// build to admins, 401 to everyone else. Home Assistant asks for it every
// few hours and accepts the 401; anything else stops its setup.
func (h *Handler) version(w http.ResponseWriter, r *http.Request) {
	if !callerOf(r).id.Admin() {
		writeError(w, h.log, r, errUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, versionJSON{Version: h.build.Version, Commit: h.build.Commit, Date: h.build.Date})
}
