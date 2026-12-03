// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
)

// listTopics lists the topics the caller can use; admins see all of them.
// A narrowed token sees only what it can use.
func (h *Handler) listTopics(w http.ResponseWriter, r *http.Request, c caller) {
	ctx := r.Context()
	var topics []store.Topic
	var grants []store.Grant
	var err error
	if c.id.User.Role == store.RoleAdmin {
		topics, err = h.store.ListTopics(ctx, h.workspaceID)
		grants = make([]store.Grant, len(topics)) // admins need no grant
	} else {
		topics, grants, err = h.store.ListTopicsForUser(ctx, h.workspaceID, c.id.UserID())
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	a := c.id.Actor()
	var usable []store.Topic
	var rights []store.Grant
	ids := make([]int64, 0, len(topics))
	for i, t := range topics {
		f := auth.TopicFacts{Exists: true, ID: t.ID, Visibility: t.Visibility, Grant: grants[i]}
		g := store.Grant{CanRead: a.May(auth.Read, f), CanPublish: a.May(auth.Publish, f)}
		if g.CanRead || g.CanPublish {
			usable, rights, ids = append(usable, t), append(rights, g), append(ids, t.ID)
		}
	}
	stats, err := h.store.TopicStats(ctx, c.id.UserID(), ids, h.now().Unix())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var known []int64
	for i, t := range usable {
		if mayKnowSenders(c, rights[i]) {
			known = append(known, t.ID)
		}
	}
	senders, err := h.store.TopicSenders(ctx, known)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]topicJSON, 0, len(usable))
	for i, t := range usable {
		j := toTopicJSON(t, rights[i], inboxStats(stats[t.ID], rights[i]))
		if s := senders[t.ID]; len(s) > 0 {
			j.Senders = toSendersJSON(s)
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, out)
}

// inboxStats hides the counts of a topic the caller can no longer read,
// whatever the subscription table says.
func inboxStats(st store.TopicStats, rights store.Grant) store.TopicStats {
	if !rights.CanRead {
		return store.TopicStats{LastMessageTime: st.LastMessageTime, MinPriority: 1}
	}
	return st
}

// getTopic returns one topic the caller can use. For everyone but admins a
// topic that does not exist is the same 403 as one they may not use.
func (h *Handler) getTopic(w http.ResponseWriter, r *http.Request, c caller) {
	t, rights, err := h.auth.UsableTopic(r.Context(), c.id, r.PathValue("name"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.writeTopic(w, r, c, t, rights, http.StatusOK)
}

func (h *Handler) writeTopic(w http.ResponseWriter, r *http.Request, c caller, t store.Topic, rights store.Grant, status int) {
	stats, err := h.store.TopicStats(r.Context(), c.id.UserID(), []int64{t.ID}, h.now().Unix())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := toTopicJSON(t, rights, inboxStats(stats[t.ID], rights))
	out.CanManage = mayManage(c, t)
	if out.CanManage && out.Grouping == nil {
		g := toGroupingJSON(t.Grouping)
		out.Grouping = &g
	}
	if out.Grouping != nil {
		// Only those who run it learn about other people's devices.
		var mine int64
		if !out.CanManage {
			mine = c.id.UserID()
		}
		if out.Grouping24h, err = h.groupingSaved(r.Context(), t.ID, mine); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	if c.id.Admin() && t.RunBy != 0 && !t.RunByAdmin {
		out.RunBy = t.CreatedByName
	}
	if mayKnowSenders(c, rights) {
		senders, err := h.store.TopicSenders(r.Context(), []int64{t.ID})
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if s := senders[t.ID]; len(s) > 0 {
			out.Senders = toSendersJSON(s)
		}
	}
	if h.push != nil {
		reach, err := h.push.DevicesReached(r.Context(), t)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out.Devices, out.Notified = &reach.Subscribed, &reach.Notified
	}
	if out.CanManage {
		grants, err := h.store.ListGrants(r.Context(), t.ID)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		for _, g := range grants {
			out.Access = append(out.Access, grantJSON{Username: g.Username, CanRead: g.CanRead, CanPublish: g.CanPublish})
		}
		n, err := h.store.CountMessages(r.Context(), t.ID)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out.Messages = &n
	}
	writeJSON(w, status, out)
}

type updateTopicRequest struct {
	DisplayName   *string `json:"display_name"`
	Visibility    *string `json:"visibility"`
	RetentionDays *int    `json:"retention_days"`
	// Grouping: either field may be left out (RC7).
	Grouping *groupingPatchJSON `json:"grouping"`
}

// updateTopic sets visibility, retention, display name and the grouping of
// repeats (admins and the topic's creator). A new retention or grouping
// applies to messages published from then on.
func (h *Handler) updateTopic(w http.ResponseWriter, r *http.Request, c caller) {
	ctx := r.Context()
	t, err := h.managedTopic(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in updateTopicRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	change := store.TopicChange{DisplayName: in.DisplayName, Visibility: in.Visibility, RetentionDays: in.RetentionDays}
	if err := auth.CheckTopicChange(change); err != nil {
		h.fail(w, r, err)
		return
	}
	if in.Grouping != nil {
		g, err := in.Grouping.apply(t.Grouping)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		change.Grouping = &g
	}
	if t, err = h.store.UpdateTopic(ctx, h.workspaceID, t.ID, change); err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("topic changed", "topic", t.Name, "display_name", in.DisplayName != nil, "visibility", t.Visibility,
		"retention_days", t.RetentionDays, "group_repeats", t.Grouping.Repeats, "group_quiet_minutes", t.Grouping.QuietMinutes,
		"by", c.id.User.Username)
	// Visibility decides who may read: everyone's topic list may change.
	h.hub.PublishWorkspace(h.workspaceID, hub.Event{Name: eventTopics, Data: struct{}{}})
	h.writeTopic(w, r, c, t, store.Grant{CanRead: true, CanPublish: true}, http.StatusOK)
}

func (h *Handler) topicAndUser(r *http.Request, c caller) (store.Topic, store.User, error) {
	t, err := h.managedTopic(r, c)
	if err != nil {
		return store.Topic{}, store.User{}, err
	}
	u, err := h.grantUser(r)
	return t, u, err
}

type grantRequest struct {
	CanRead    bool `json:"can_read"`
	CanPublish bool `json:"can_publish"`
}

// grantAccess sets a user's rights on a topic (at least one of them). A
// member who runs the topic tries a bounded number of names that do not
// exist (access_names.go, SEC3 AUTHZ8).
func (h *Handler) grantAccess(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.managedTopic(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	done := func(bool) {}
	if !c.id.Admin() {
		var wait time.Duration
		var ok bool
		if done, wait, ok = h.nameLookups.reserve(c.id.UserID(), h.now()); !ok {
			h.fail(w, r, tooMany(errTooManyRequests, wait))
			return
		}
	}
	u, err := h.grantUser(r)
	done(err == nil)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in grantRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if !in.CanRead && !in.CanPublish {
		h.fail(w, r, auth.ErrRightsInvalid)
		return
	}
	if err := h.store.SetGrant(r.Context(), t.ID, u.ID, store.Grant(in)); err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("topic access granted", "topic", t.Name, "user", u.Username, "read", in.CanRead, "publish", in.CanPublish, "by", c.id.User.Username)
	h.notifyTopics(u.ID)
	h.writeTopic(w, r, c, t, store.Grant{CanRead: true, CanPublish: true}, http.StatusOK)
}

// revokeAccess removes a user's grant on a topic. An admin removing the
// person who runs it (its creator) also takes the topic from them (SEC3,
// AUTHZ5): from then on only admins run it, and what "Listen for a real
// message" caught for them is forgotten. That works even when they had
// no grant left, which a creator can give up and still run the topic.
func (h *Handler) revokeAccess(w http.ResponseWriter, r *http.Request, c caller) {
	t, u, err := h.topicAndUser(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	takeOver := c.id.Admin() && t.RunBy != 0 && t.RunBy == u.ID && u.ID != c.id.UserID()
	if takeOver {
		if err := h.takeTopic(r.Context(), t, c.id.UserID()); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	err = h.store.DeleteGrant(r.Context(), t.ID, u.ID)
	if err != nil && (!takeOver || !errors.Is(err, store.ErrNotFound)) {
		h.fail(w, r, err)
		return
	}
	h.log.Info("topic access revoked", "topic", t.Name, "user", u.Username, "took_over", takeOver, "by", c.id.User.Username)
	h.notifyTopics(u.ID)
	w.WriteHeader(http.StatusNoContent)
}

// takeTopic stops t's creator running it, and forgets what capture caught.
func (h *Handler) takeTopic(ctx context.Context, t store.Topic, by int64) error {
	if err := h.store.TakeTopic(ctx, t.ID, by, h.now().Unix()); err != nil {
		return err
	}
	if err := h.store.ForgetCapture(ctx, t.ID); err != nil {
		return err
	}
	h.setListening(t.ID, 0)
	h.changed("capture", toTopic, 0, t.Name)
	return nil
}
