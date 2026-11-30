// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"strconv"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
)

// personJSON is a user with what the People list shows.
type personJSON struct {
	userJSON
	LastLoginAt int64          `json:"last_login_at"`
	Devices     map[string]int `json:"devices"`
	Tokens      int            `json:"tokens"`
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request, _ caller) {
	users, err := h.store.ListUsers(r.Context(), h.workspaceID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	counts, err := h.store.CountsPerUser(r.Context(), h.workspaceID, h.now().Unix())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]personJSON, 0, len(users))
	for _, u := range users {
		c := counts[u.ID]
		devices := c.DevicesByState
		if devices == nil {
			devices = map[string]int{}
		}
		out = append(out, personJSON{userJSON: toUserJSON(u), LastLoginAt: u.LastLoginAt, Devices: devices, Tokens: c.Tokens})
	}
	writeJSON(w, http.StatusOK, out)
}

// revokeSessions signs a user out everywhere: every session ends, and
// their open tabs find out at once.
func (h *Handler) revokeSessions(w http.ResponseWriter, r *http.Request, c caller) {
	u, err := h.userFromPath(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.store.DeleteUserSessions(r.Context(), u.ID, ""); err != nil {
		h.fail(w, r, err)
		return
	}
	// Their devices went with the sessions (DEV1); the open tabs end now.
	h.hub.EndSessions(hub.User{WorkspaceID: h.workspaceID, UserID: u.ID}, "")
	h.notifyTopics(u.ID)
	h.changed("devices", toCaller|toAdmins, u.ID, "")
	h.log.Info("signed out everywhere", "user", u.Username, "by", c.id.User.Username)
	w.WriteHeader(http.StatusNoContent)
}

type createUserRequest struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	DisplayName     string `json:"display_name"`
	Role            string `json:"role"`
	CanCreateTopics *bool  `json:"can_create_topics"`
}

// createUser adds a person. Whether they may create topics defaults to
// the admin's setting.
func (h *Handler) createUser(w http.ResponseWriter, r *http.Request, c caller) {
	var in createUserRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	canCreate := h.settings.Get().CanCreateTopics
	if in.CanCreateTopics != nil {
		canCreate = *in.CanCreateTopics
	}
	u, err := h.auth.CreateUser(r.Context(), auth.NewUser{
		Username: in.Username, Password: in.Password, DisplayName: in.DisplayName, Role: in.Role,
		NoTopicCreation: !canCreate,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("person added", "user", u.Username, "role", u.Role, "can_create_topics", u.CanCreateTopics, "by", c.id.User.Username)
	writeJSON(w, http.StatusCreated, toUserJSON(u))
}

func (h *Handler) userFromPath(r *http.Request) (store.User, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return store.User{}, store.ErrNotFound
	}
	return h.store.UserByID(r.Context(), h.workspaceID, id)
}

func (h *Handler) getUser(w http.ResponseWriter, r *http.Request, _ caller) {
	u, err := h.userFromPath(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserJSON(u))
}

type updateUserRequest struct {
	DisplayName     *string `json:"display_name"`
	Role            *string `json:"role"`
	CanCreateTopics *bool   `json:"can_create_topics"`
	Disabled        *bool   `json:"disabled"`
	// Password sets a new password and ends all of the user's sessions.
	Password *string `json:"password"`
}

// updateUser changes a user. Demoting or disabling the last active admin
// is refused (409).
func (h *Handler) updateUser(w http.ResponseWriter, r *http.Request, c caller) {
	u, err := h.userFromPath(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in updateUserRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if in.Password != nil {
		if err := auth.CheckPassword(*in.Password); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	change := store.UserChange{DisplayName: in.DisplayName, Role: in.Role, CanCreateTopics: in.CanCreateTopics}
	if in.Disabled != nil {
		var at int64
		if *in.Disabled {
			at = h.now().Unix()
			if !u.Active() {
				at = u.DisabledAt // already disabled: keep the original time
			}
		}
		change.DisabledAt = &at
	}
	if u, err = h.auth.UpdateUser(ctx, u.ID, change); err != nil {
		h.fail(w, r, err)
		return
	}
	if in.Password != nil {
		if err := h.auth.SetPassword(ctx, u.ID, *in.Password, ""); err != nil {
			h.fail(w, r, err)
			return
		}
		h.hub.EndSessions(hub.User{WorkspaceID: h.workspaceID, UserID: u.ID}, "")
	}
	if !u.Active() {
		// Disabled: their sessions and devices are gone (the store), and
		// every stream they hold ends now, a token's too.
		h.hub.EndStreams(hub.User{WorkspaceID: h.workspaceID, UserID: u.ID})
	}
	if in.Password != nil || !u.Active() {
		h.changed("sessions", toAdmins, 0, "")
		h.changed("devices", toCaller|toAdmins, u.ID, "")
	}
	h.notifyTopics(u.ID) // a role change changes what they may read
	h.log.Info("person changed", "user", u.Username, "display_name", in.DisplayName != nil, "role", u.Role,
		"can_create_topics", u.CanCreateTopics, "disabled", !u.Active(), "password_reset", in.Password != nil, "by", c.id.User.Username)
	writeJSON(w, http.StatusOK, toUserJSON(u))
}

// deleteUser removes a user with their sessions, tokens, devices and
// grants (the foreign keys take them, and with the devices every push
// still on its way), and ends every stream they hold at once; the last
// active admin cannot be deleted (409). Their id is never given again.
func (h *Handler) deleteUser(w http.ResponseWriter, r *http.Request, c caller) {
	u, err := h.userFromPath(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.auth.DeleteUser(r.Context(), u.ID); err != nil {
		h.fail(w, r, err)
		return
	}
	h.hub.EndUser(hub.User{WorkspaceID: h.workspaceID, UserID: u.ID})
	if h.attach != nil {
		h.attach.Forget(u.ID) // their files stay, counted against nobody
	}
	h.notifyTopics(u.ID)
	h.log.Info("person deleted", "user", u.Username, "by", c.id.User.Username)
	w.WriteHeader(http.StatusNoContent)
}
