// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
)

// Topic management (docs/specs/M6a.md, section 2): admins, and a topic's
// creator for the topics they made, whether or not they may still create
// new ones, until an admin removes them from the topic (SEC3, AUTHZ5:
// store.Topic.RunBy).

// mayManage reports whether c runs topic t: an admin, or the person who
// runs it (its creator, unless an admin took it from them) signed in with
// a session.
func mayManage(c caller, t store.Topic) bool {
	if c.id.Admin() {
		return true
	}
	return c.id.SessionHash != "" && t.RunBy != 0 && t.RunBy == c.id.UserID()
}

// managedTopic is the topic in the path, if c runs it. For anyone but an
// admin, a topic they do not run and one that does not exist are the same
// 403.
func (h *Handler) managedTopic(r *http.Request, c caller) (store.Topic, error) {
	t, err := h.store.TopicByName(r.Context(), h.workspaceID, r.PathValue("name"))
	if errors.Is(err, store.ErrNotFound) && !c.id.Admin() {
		return store.Topic{}, errForbidden
	}
	if err != nil {
		return store.Topic{}, err
	}
	if !mayManage(c, t) {
		return store.Topic{}, errForbidden
	}
	return t, nil
}

type newTopicRequest struct {
	Name          string  `json:"name"`
	DisplayName   string  `json:"display_name"`
	Visibility    *string `json:"visibility"`
	RetentionDays *int    `json:"retention_days"`
}

// createTopicNative creates a topic: admins, and members who may create
// topics (they own it: read, publish and managing it). Visibility,
// retention and the grouping of repeats default to the admin's settings.
func (h *Handler) createTopicNative(w http.ResponseWriter, r *http.Request, c caller) {
	var in newTopicRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := checkTopic(in.Name); err != nil {
		h.fail(w, r, err)
		return
	}
	d := h.settings.Get().Defaults
	t := store.Topic{WorkspaceID: h.workspaceID, Name: in.Name, DisplayName: in.DisplayName, Visibility: d.Visibility,
		RetentionDays: d.RetentionDays, CreatedAt: h.now().Unix(), Grouping: d.Grouping}
	if in.Visibility != nil {
		t.Visibility = *in.Visibility
	}
	if in.RetentionDays != nil {
		t.RetentionDays = *in.RetentionDays
	}
	if err := auth.CheckTopicChange(store.TopicChange{DisplayName: &t.DisplayName, Visibility: &t.Visibility, RetentionDays: &t.RetentionDays}); err != nil {
		h.fail(w, r, err)
		return
	}
	if ok, wait := h.limits.AllowTopicCreation(c.visitor()); !ok {
		writeError(w, h.log, r, tooMany(errTooManyNewTopics, wait))
		return
	}
	created, err := h.auth.CreateTopicAs(r.Context(), c.id, t)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("topic created", "topic", created.Name, "visibility", created.Visibility, "retention_days", created.RetentionDays, "by", c.id.User.Username)
	if created.Visibility != store.VisibilityPrivate {
		h.hub.PublishWorkspace(h.workspaceID, hub.Event{Name: eventTopics, Data: struct{}{}})
	} else {
		h.notifyTopics(c.id.UserID())
	}
	h.writeTopic(w, r, c, created, store.Grant{CanRead: true, CanPublish: true}, http.StatusCreated)
}

// deleteTopic removes a topic with its messages, grants, subscriptions,
// deliveries and scoped tokens, and ends every stream open on it.
func (h *Handler) deleteTopic(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.managedTopic(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	n, err := h.store.CountMessages(r.Context(), t.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	// A large topic's messages take a while to go, a batch at a time, each
	// taking its words out of the search index (SEC2 DATA1): a client or
	// proxy that stops waiting does not leave the topic half deleted.
	if err := h.store.DeleteTopic(context.WithoutCancel(r.Context()), h.workspaceID, t.ID); err != nil {
		h.fail(w, r, err)
		return
	}
	h.hub.EndTopic(hub.KeyFor(h.workspaceID, t.Name))
	h.setListening(t.ID, 0) // its capture went with it
	h.hub.PublishWorkspace(h.workspaceID, hub.Event{Name: eventTopics, Data: struct{}{}})
	h.log.Info("topic deleted", "topic", t.Name, "messages", n, "by", c.id.User.Username)
	w.WriteHeader(http.StatusNoContent)
}

type accessEntryJSON struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	CanRead     bool   `json:"can_read"`
	CanPublish  bool   `json:"can_publish"`
	// Runs: this person made the topic and runs it (Access and Settings
	// tabs); an admin who removes them takes it from them.
	Runs bool `json:"runs,omitempty"`
}

// topicAccess lists who has a grant on a topic.
func (h *Handler) topicAccess(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.managedTopic(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	grants, err := h.store.ListGrants(r.Context(), t.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]accessEntryJSON, 0, len(grants))
	for _, g := range grants {
		out = append(out, accessEntryJSON{Username: g.Username, DisplayName: g.DisplayName, CanRead: g.CanRead, CanPublish: g.CanPublish,
			Runs: t.RunBy != 0 && g.UserID == t.RunBy})
	}
	writeJSON(w, http.StatusOK, out)
}

// grantUser is the person in the path, for a grant on t.
func (h *Handler) grantUser(r *http.Request) (store.User, error) {
	return h.store.UserByName(r.Context(), h.workspaceID, strings.ToLower(r.PathValue("username")))
}
