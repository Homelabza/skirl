// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// Repeat groups in the app's API (RC7, docs/specs/RC7.md): a topic's
// grouping, the admin's default for new topics, and what grouping saved.
// None of it ever reaches the ntfy routes.

// groupingJSON is a topic's grouping of repeats: on or off, and how long
// a group stays open after its last message.
type groupingJSON struct {
	Repeats      bool `json:"repeats"`
	QuietMinutes int  `json:"quiet_minutes"`
}

func toGroupingJSON(g store.Grouping) groupingJSON {
	return groupingJSON{Repeats: g.Repeats, QuietMinutes: g.QuietMinutes}
}

// groupingPatchJSON changes a grouping; a field left out stays as it is.
type groupingPatchJSON struct {
	Repeats      *bool `json:"repeats"`
	QuietMinutes *int  `json:"quiet_minutes"`
}

// apply returns g changed by p (nil: unchanged), or 400 for a quiet time
// outside 5 to 60 minutes.
func (p *groupingPatchJSON) apply(g store.Grouping) (store.Grouping, error) {
	if p == nil {
		return g, nil
	}
	if p.Repeats != nil {
		g.Repeats = *p.Repeats
	}
	if p.QuietMinutes != nil {
		g.QuietMinutes = *p.QuietMinutes
	}
	if settings.CheckGrouping(g) != nil {
		return g, errParamInvalid.with(settings.ErrGroupQuiet.Error())
	}
	return g, nil
}

// groupJSON is a message's group of repeats: its name (the seq of its
// first message), how many of its messages are still stored, and the
// times of the oldest and the newest of them.
type groupJSON struct {
	Seq   int64 `json:"seq"`
	Count int   `json:"count"`
	First int64 `json:"first"`
	Last  int64 `json:"last"`
}

func toGroupJSON(g *store.Group) *groupJSON {
	if g == nil {
		return nil
	}
	return &groupJSON{Seq: g.Seq, Count: g.Count, First: g.First, Last: g.Last}
}

// groupPage reads before and limit as GET /messages does.
func groupPage(r *http.Request) (before int64, limit int, err error) {
	v := r.URL.Query()
	limit = defaultPage
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxPage {
			return 0, 0, errParamInvalid.with("limit must be 1 to 100")
		}
		limit = n
	}
	if s := v.Get("before"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 1 {
			return 0, 0, errParamInvalid.with("before is not a cursor from this API")
		}
		before = n
	}
	return before, limit, nil
}

// groupMessages serves GET /messages/{id}/group: every message still in
// the message's group, newest first, a page at a time, each with its read
// state and its group; a message in no group is a page of itself. The
// same access, and the same 403, as GET /messages/{id}.
func (h *Handler) groupMessages(w http.ResponseWriter, r *http.Request, c caller) {
	m, err := h.message(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	before, limit, err := groupPage(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := messagePage{Messages: []inboxJSON{}}
	if m.Group == nil {
		if before == 0 || m.Seq < before {
			read, err := h.store.IsRead(r.Context(), c.id.UserID(), m)
			if err != nil {
				h.fail(w, r, err)
				return
			}
			out.Messages = append(out.Messages, toInboxJSON(m, read))
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	it := store.InboxTopic{ID: m.TopicID, ReadThrough: store.NotSubscribed}
	subs, err := h.auth.InboxTopics(r.Context(), c.id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	for _, s := range subs {
		if s.ID == m.TopicID {
			it.ReadThrough = s.ReadThroughSeq
		}
	}
	// One more tells whether there is a next page.
	page, err := h.store.ListInboxPage(r.Context(), store.InboxQuery{UserID: c.id.UserID(), Topics: []store.InboxTopic{it},
		Group: m.Group.Seq, Before: before, Limit: limit + 1, Now: h.now().Unix()})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	ms := page.Messages
	if len(ms) > limit {
		ms = ms[:limit]
		out.Next = strconv.FormatInt(ms[limit-1].Seq, 10)
	}
	for _, g := range ms {
		j := toInboxJSON(g.Message, g.Read)
		j.Updates = g.Updates
		out.Messages = append(out.Messages, j)
	}
	writeJSON(w, http.StatusOK, out)
}

// setGroupRead returns POST /messages/{id}/group/read or /group/unread:
// every message still in the message's group, for the caller (the app
// marks a group read when it is opened). The caller's streams hear it as
// one "read" event naming the group; a message in no group is marked as
// /read and /unread mark one.
func (h *Handler) setGroupRead(read bool) nativeFunc {
	return func(w http.ResponseWriter, r *http.Request, c caller) {
		m, err := h.message(r, c)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if m.Group == nil {
			if err := h.store.SetRead(r.Context(), c.id.UserID(), m, read); err != nil {
				h.fail(w, r, err)
				return
			}
			h.notifyRead(c.id.UserID(), readEvent{ID: m.ID, Read: &read})
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err := h.store.SetGroupRead(r.Context(), c.id.UserID(), m.TopicID, m.Group.Seq, read, h.now().Unix()); err != nil {
			h.fail(w, r, err)
			return
		}
		h.notifyRead(c.id.UserID(), readEvent{Group: m.Group.Seq, Read: &read})
		w.WriteHeader(http.StatusNoContent)
	}
}

// groupingSavedJSON is what grouping did in the last 24 hours: messages
// that joined a group (repeats), and alerts devices did not make for them
// (saved).
type groupingSavedJSON struct {
	Repeats int `json:"repeats"`
	Saved   int `json:"saved"`
}

// groupingSaved counts what grouping saved in the last 24 hours, in the
// workspace or one topic (topicID), on every device or only userID's.
func (h *Handler) groupingSaved(ctx context.Context, topicID, userID int64) (*groupingSavedJSON, error) {
	s, err := h.store.GroupingSaved(ctx, store.GroupingQuery{WorkspaceID: h.workspaceID, TopicID: topicID, UserID: userID,
		Since: h.now().Add(-24 * time.Hour).Unix()})
	if err != nil {
		return nil, err
	}
	return &groupingSavedJSON{Repeats: s.Repeats, Saved: s.Saved}, nil
}
