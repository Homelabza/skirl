// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// A topic's scheduled messages, for those who may send to it
// (docs/specs/M6b.md, section 2: the Messages tab's "Scheduled" filter).
// Their text is for those who may read the topic: a caller who may only
// send sees what it scheduled itself, nothing else (SEC2, AUTHZ1). Each
// says whether the caller may cancel it (sequence_owner.go).

type scheduledPage struct {
	Messages []inboxJSON `json:"messages"`
}

// sendableTopic is the topic in the path, if the caller may send to it.
func (h *Handler) sendableTopic(r *http.Request) (store.Topic, error) {
	t, exists, err := h.publishTopic(r, r.PathValue("name"))
	if err != nil {
		return store.Topic{}, err
	}
	if !exists {
		return store.Topic{}, errForbidden
	}
	return t, nil
}

// scheduledFor is t's scheduled messages c may see, soonest first, each
// with whether c may cancel it.
func (h *Handler) scheduledFor(r *http.Request, c caller, t store.Topic) ([]*store.Message, []bool, error) {
	ctx := r.Context()
	_, _, err := h.auth.ReadTopic(ctx, c.id, t.Name)
	if err != nil && !errors.Is(err, auth.ErrForbidden) {
		return nil, nil, err
	}
	reads := err == nil
	ms, err := h.store.ScheduledInTopic(ctx, h.workspaceID, t.ID)
	if err != nil {
		return nil, nil, err
	}
	now := h.now().Unix()
	shown, cancels := ms[:0], make([]bool, 0, len(ms))
	for _, m := range ms {
		o, err := h.sequenceOwner(ctx, m, now)
		if err != nil {
			return nil, nil, err
		}
		if reads || sentBy(c, o) {
			shown, cancels = append(shown, m), append(cancels, mayAct(c, o, t))
		}
	}
	return shown, cancels, nil
}

// listScheduled serves GET /api/v1/topics/{name}/scheduled, soonest first.
func (h *Handler) listScheduled(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.sendableTopic(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	ms, cancels, err := h.scheduledFor(r, c, t)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := scheduledPage{Messages: make([]inboxJSON, 0, len(ms))}
	for i, m := range ms {
		j := toInboxJSON(m, false)
		j.CanDelete = &cancels[i]
		out.Messages = append(out.Messages, j)
	}
	writeJSON(w, http.StatusOK, out)
}

// cancelScheduled serves DELETE /api/v1/topics/{name}/scheduled/{id}: one
// the caller sees in the list (else 404, as for an id not waiting there)
// and may act on (else 403 40371).
func (h *Handler) cancelScheduled(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.sendableTopic(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	ms, cancels, err := h.scheduledFor(r, c, t)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	id := r.PathValue("id")
	err = errNoSuchThing
	for i, m := range ms {
		if m.ID == id {
			err = nil
			if !cancels[i] {
				err = errSequenceNotYours
			}
			break
		}
	}
	if err == nil {
		err = h.store.CancelScheduled(r.Context(), h.workspaceID, t.ID, id)
		if errors.Is(err, store.ErrNotFound) {
			err = errNoSuchThing
		}
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("scheduled message cancelled", "topic", t.Name, "message", id, "by", c.id.UserID())
	w.WriteHeader(http.StatusNoContent)
}
