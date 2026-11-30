// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
)

// Update, clear and delete by sequence id (docs/specs/M6b.md, section 3),
// on ntfy's routes, as the golden ntfy v2.38.2 answers them:
//
//	POST or PUT /<topic>/<sid>                  an update: a message of that sequence
//	PUT or GET  /<topic>/<sid>/clear (or /read) a message_clear event
//	DELETE /<topic>/<sid>, GET /<topic>/<sid>/delete  a message_delete event
//
// All three need the right to publish. A clear or delete answers with the
// event, which has its own id and is stored, so polls and replays carry it
// to ntfy clients, as ntfy does; it is answered for any sequence id, used
// or not. An update replaces a message of the sequence still waiting for
// its time, and a delete cancels it; a clear leaves it (all as in ntfy).
//
// Unlike ntfy, a sequence belongs to its sender (sequence_owner.go): from
// anyone else who may not act on it, all three go to a sequence of the
// caller's own, named in the answer, and leave the owner's alone.
//
// What Skirl's own readers see: an update makes the inbox show the newest
// version only; a clear marks every subscriber's copies read; a delete
// removes the sequence's messages for everyone, files and deliveries with
// them (ntfy keeps them in its cache and lets the clients drop them).

// pathSequence is the sid in the path, or 404 as ntfy answers a path that
// is no route.
func pathSequence(r *http.Request) (string, error) {
	sid := r.PathValue("sid")
	if !sequenceIDPattern.MatchString(sid) {
		return "", errNotFound
	}
	return sid, nil
}

// publishUpdate handles POST and PUT /{topic}/{sid}.
func (h *Handler) publishUpdate(w http.ResponseWriter, r *http.Request) {
	topic := r.PathValue("topic")
	if err := checkTopic(topic); err != nil {
		writeError(w, h.log, r, err) // e.g. POST /api/v1: a reserved name, not an update
		return
	}
	sid, err := pathSequence(r)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	t, exists, err := h.publishTopic(r, topic)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	pr, err := fromParams(r)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	pr.sequenceID = sid // the path wins over X-Sequence-ID
	if err := pr.validate(); err != nil {
		writeError(w, h.log, r, err)
		return
	}
	if err := h.resolveDelay(pr); err != nil {
		writeError(w, h.log, r, err)
		return
	}
	if err := h.readBodyOrTemplate(r, pr); err != nil {
		if errors.Is(err, tmpl.ErrDropped) {
			h.replyDropped(w, r, pr, t, exists)
			return
		}
		writeError(w, h.log, r, err)
		return
	}
	pr.topic = topic
	h.publish(w, r, pr, t, exists)
}

// sequenceEvent returns the handler of a clear or a delete.
func (h *Handler) sequenceEvent(event string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("topic")
		if err := checkTopic(name); err != nil {
			writeError(w, h.log, r, err)
			return
		}
		sid, err := pathSequence(r)
		if err != nil {
			writeError(w, h.log, r, err)
			return
		}
		t, exists, err := h.publishTopic(r, name)
		if err != nil {
			writeError(w, h.log, r, err)
			return
		}
		c := callerOf(r)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), storeTimeout)
		defer cancel()
		if !exists {
			if t, err = h.createTopic(ctx, c, name); err != nil {
				writeError(w, h.log, r, err)
				return
			}
			h.notifyTopics(c.id.UserID())
		}
		// The caller's own sequence if sid is someone else's.
		now := h.now().Unix()
		if sid, err = h.eventSequence(ctx, c, t, sid, now, now+retention(t)); err != nil {
			writeError(w, h.log, r, err)
			return
		}
		m, err := h.applySequenceEvent(ctx, t, sid, event)
		if err != nil {
			writeError(w, h.log, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toWire(m, name, h.publicBase(r)))
	}
}

// deleteMessage serves DELETE /api/v1/messages/{id}, the web app's Delete:
// ntfy's DELETE /{topic}/{sid} for the message's sequence, with its rule
// (the right to publish to the topic, and to act on the sequence:
// sequence_owner.go) and its effect (applySequenceEvent). The caller must
// also be able to read the message, or it is not found. It names this
// message, so one the caller may not act on is refused (403 40371), not
// turned into a sequence of their own.
func (h *Handler) deleteMessage(w http.ResponseWriter, r *http.Request, c caller) {
	m, err := h.message(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	t, err := h.mayDelete(r.Context(), c, m)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), storeTimeout)
	defer cancel()
	if _, err := h.applySequenceEvent(ctx, t, m.Sequence(), store.EventDelete); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// mayDelete decides whether c, who may read m, may delete it: send to its
// topic and act on its sequence (else errSequenceNotYours). It returns
// the topic.
func (h *Handler) mayDelete(ctx context.Context, c caller, m *store.Message) (store.Topic, error) {
	t, exists, err := h.auth.PublishTarget(ctx, c.id, m.Topic)
	if err == nil && !exists {
		err = auth.ErrForbidden // the topic went between the two reads
	}
	if err != nil {
		return store.Topic{}, err
	}
	o, err := h.sequenceOwner(ctx, m, h.now().Unix())
	if err != nil {
		return store.Topic{}, err
	}
	if !mayAct(c, o, t) {
		return store.Topic{}, errSequenceNotYours
	}
	return t, nil
}

// maxExisting is how many ids one existingMessages call takes: more than a
// device shows notifications of.
const maxExisting = 100

// existingMessages serves POST /api/v1/messages/existing {"ids": [...]}:
// which of them are still there for the caller (stored, unexpired, in a
// topic they may read), in the order given. When it opens or comes back
// into view, the app asks it about the notifications its device shows and
// closes those of the messages that went (docs/specs/T4.md, item 2).
func (h *Handler) existingMessages(w http.ResponseWriter, r *http.Request, c caller) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if len(in.IDs) > maxExisting {
		h.fail(w, r, errParamInvalid.with("at most 100 ids"))
		return
	}
	now := h.now().Unix()
	readable := map[string]bool{}
	out := []string{}
	for _, id := range in.IDs {
		if !messageIDPattern.MatchString(id) || slices.Contains(out, id) {
			continue
		}
		m, err := h.store.MessageByID(r.Context(), h.workspaceID, id, now)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			h.fail(w, r, err)
			return
		}
		ok, known := readable[m.Topic]
		if !known {
			_, _, err := h.auth.ReadTopic(r.Context(), c.id, m.Topic)
			if err != nil && !errors.Is(err, auth.ErrForbidden) {
				h.fail(w, r, err)
				return
			}
			ok = err == nil
			readable[m.Topic] = ok
		}
		if ok {
			out = append(out, id)
		}
	}
	writeJSON(w, http.StatusOK, map[string][]string{"ids": out})
}

// applySequenceEvent clears or deletes a sequence and stores the event.
func (h *Handler) applySequenceEvent(ctx context.Context, t store.Topic, sid, event string) (*store.Message, error) {
	now := h.now().Unix()
	// Who was sent a version: read first, as a delete takes the delivery rows.
	var sent []store.Device
	if h.push != nil {
		var err error
		if sent, err = h.store.SequenceDevices(ctx, t.ID, sid); err != nil {
			return nil, err
		}
	}
	switch event {
	case store.EventClear:
		if err := h.clearSequence(ctx, t, sid, now); err != nil {
			return nil, err
		}
	case store.EventDelete: // scheduled ones too
		if _, err := h.store.DeleteSequence(ctx, t.ID, sid, now); err != nil {
			return nil, err
		}
	}
	m := &store.Message{ID: randomID(messageIDLen), WorkspaceID: h.workspaceID, TopicID: t.ID, Topic: t.Name, Time: now,
		Expires: now + retention(t), SequenceID: sid, Event: event}
	m.Size = replaySize(m, toWire(m, t.Name, ""), nil)
	if err := h.store.InsertMessage(ctx, m); err != nil {
		return nil, err
	}
	// ntfy's streams get the event; Skirl's web app drops or marks the
	// sequence (native_events.go); the devices that were sent it get a
	// withdrawal of its notification where a push may show nothing, and
	// every later push names it (internal/push/withdraw.go).
	h.hub.Publish(hub.KeyFor(h.workspaceID, t.Name), m)
	h.push.Withdraw(t, sid, event, now, sent)
	h.changed("messages", toAdmins, 0, "")
	h.changed("scheduled", toTopic, 0, t.Name) // a delete takes scheduled ones too
	h.log.Debug("sequence "+event, "topic", t.Name, "sequence", sid)
	return m, nil
}

// clearSequence marks a sequence's messages read for every subscriber and
// tells their open tabs.
func (h *Handler) clearSequence(ctx context.Context, t store.Topic, sid string, now int64) error {
	versions, err := h.store.SequenceVersions(ctx, t.ID, sid, now)
	if err != nil || len(versions) == 0 {
		return err
	}
	users, err := h.store.SubscriberIDs(ctx, t.ID)
	if err != nil {
		return err
	}
	read := true
	for _, u := range users {
		for _, m := range versions {
			if err := h.store.SetRead(ctx, u, m, true); err != nil {
				return err
			}
			h.notifyRead(u, readEvent{ID: m.ID, Read: &read})
		}
	}
	return nil
}

// retention is how long t keeps a message, in seconds.
func retention(t store.Topic) int64 { return int64(t.RetentionDays) * 24 * 60 * 60 }
