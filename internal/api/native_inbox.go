// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/emoji"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
)

// Search limits (docs/specs/M3.md, section 3).
const (
	maxSearchWords = 8
	maxSearchBytes = 200
	defaultPage    = 50
	maxPage        = 100
)

// Events for the web app's stream (GET /api/v1/events).
const (
	eventRead   = "read"
	eventTopics = "topics"
)

// inboxJSON is ntfy's message object plus the inbox's seq and read state,
// the message's sequence (always: its id when it names none), how many
// earlier versions of it there are, its tags that are emoji short codes
// with their emoji (M6b; tags stays complete), and its group of repeats
// (RC7; absent when it is in none). Only the app's routes send it.
type inboxJSON struct {
	*wireMessage
	SequenceID string      `json:"sequence_id"`
	Seq        int64       `json:"seq"`
	Read       bool        `json:"read"`
	Updates    int         `json:"updates"`
	Emoji      []emoji.Tag `json:"emoji"`
	// CanDelete: whether the caller may delete it (one message) or cancel
	// it (the scheduled list); absent elsewhere (sequence_owner.go).
	CanDelete *bool      `json:"can_delete,omitempty"`
	Group     *groupJSON `json:"group,omitempty"`
}

func toInboxJSON(m *store.Message, read bool) inboxJSON {
	// File links are paths: the web app is on this server. A stored file is
	// fetched through /api/v1/files/, with the session (SEC3 AUTHZ7).
	w := toWire(m, m.Topic, "")
	if a := m.Attachment; a != nil && a.FileID != "" && w.Attachment != nil {
		w.Attachment.URL = nativeFilePath(a)
	}
	return inboxJSON{wireMessage: w, SequenceID: m.Sequence(), Seq: m.Seq, Read: read, Emoji: emoji.Tags(m.Tags), Group: toGroupJSON(m.Group)}
}

// sequenceEventJSON is the data of a message_clear or message_delete event.
type sequenceEventJSON struct {
	Topic      string `json:"topic"`
	SequenceID string `json:"sequence_id"`
}

type messagePage struct {
	Messages []inboxJSON `json:"messages"`
	// Next is the cursor for the next (older) page, or empty at the end.
	Next string `json:"next"`
	// CutShort: a search stopped at its bounds (SEC2, INPUT3) before it had
	// looked at every match, so older matches may be missing from this
	// page. Next, if set, goes on from the last one shown.
	CutShort bool `json:"cut_short,omitempty"`
}

// readEvent is the data of a "read" event: one message, a group of
// repeats (its seq), or a mark-all.
type readEvent struct {
	ID      string `json:"id,omitempty"`
	Read    *bool  `json:"read,omitempty"`
	Topic   string `json:"topic,omitempty"`
	Through int64  `json:"through,omitempty"`
	Group   int64  `json:"group,omitempty"`
}

// notifyTopics tells these users' streams that their topics changed.
func (h *Handler) notifyTopics(userIDs ...int64) {
	for _, id := range userIDs {
		if id != 0 {
			h.hub.PublishUser(hub.User{WorkspaceID: h.workspaceID, UserID: id}, hub.Event{Name: eventTopics, Data: struct{}{}})
		}
	}
}

func (h *Handler) notifyRead(userID int64, e readEvent) {
	h.hub.PublishUser(hub.User{WorkspaceID: h.workspaceID, UserID: userID}, hub.Event{Name: eventRead, Data: e})
}

// readableTopic resolves a topic the caller may read. Admins get 404 for a
// topic that does not exist; everyone else the same 403 as for no access.
func (h *Handler) readableTopic(r *http.Request, c caller, name string) (store.Topic, error) {
	if checkTopic(name) != nil {
		return store.Topic{}, h.noTopic(c)
	}
	t, exists, err := h.auth.ReadTopic(r.Context(), c.id, name)
	if err != nil {
		return store.Topic{}, err
	}
	if !exists {
		return store.Topic{}, store.ErrNotFound // only admins get here
	}
	return t, nil
}

func (h *Handler) noTopic(c caller) error {
	if c.id.Admin() {
		return store.ErrNotFound
	}
	return auth.ErrForbidden
}

// subscribe puts a topic the caller can read in their inbox.
func (h *Handler) subscribeTopic(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.readableTopic(r, c, r.PathValue("name"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	created, err := h.store.Subscribe(r.Context(), c.id.UserID(), t.ID, false, h.now().Unix())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if created {
		h.notifyTopics(c.id.UserID())
	}
	h.writeOneTopic(w, r, c, t)
}

// unsubscribe takes a topic out of the caller's inbox.
func (h *Handler) unsubscribeTopic(w http.ResponseWriter, r *http.Request, c caller) {
	t, err := h.readableTopic(r, c, r.PathValue("name"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	removed, err := h.store.Unsubscribe(r.Context(), c.id.UserID(), t.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if removed {
		h.notifyTopics(c.id.UserID())
	}
	h.writeOneTopic(w, r, c, t)
}

// writeOneTopic answers with the topic as GET /topics/{name} shows it.
func (h *Handler) writeOneTopic(w http.ResponseWriter, r *http.Request, c caller, t store.Topic) {
	t, rights, err := h.auth.UsableTopic(r.Context(), c.id, t.Name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.writeTopic(w, r, c, t, rights, http.StatusOK)
}

// inboxQuery reads the list parameters of GET /messages and works out which
// topics the list draws from: the caller's subscribed topics they can read
// now, or the one topic named (which need not be subscribed).
func (h *Handler) inboxQuery(r *http.Request, c caller) (store.InboxQuery, error) {
	v := r.URL.Query()
	q := store.InboxQuery{UserID: c.id.UserID(), Limit: defaultPage, Now: h.now().Unix()}
	q.Unread = truthy(v.Get("unread"))
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxPage {
			return q, errParamInvalid.with("limit must be 1 to 100")
		}
		q.Limit = n
	}
	if s := v.Get("min_priority"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 5 {
			return q, errParamInvalid.with("min_priority must be 1 to 5")
		}
		q.MinPriority = n
	}
	if s := v.Get("before"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 1 {
			return q, errParamInvalid.with("before is not a cursor from this API")
		}
		q.Before = n
	}
	words, err := searchWords(v.Get("q"))
	if err != nil {
		return q, err
	}
	q.Search, q.SearchRows = words, searchRows

	ctx := r.Context()
	subs, err := h.auth.InboxTopics(ctx, c.id)
	if err != nil {
		return q, err
	}
	if name := v.Get("topic"); name != "" {
		t, err := h.readableTopic(r, c, name)
		if err != nil {
			return q, err
		}
		it := store.InboxTopic{ID: t.ID, ReadThrough: store.NotSubscribed}
		for _, s := range subs {
			if s.ID == t.ID {
				it.ReadThrough = s.ReadThroughSeq
			}
		}
		q.Topics = []store.InboxTopic{it}
		return q, nil
	}
	for _, s := range subs {
		q.Topics = append(q.Topics, store.InboxTopic{ID: s.ID, ReadThrough: s.ReadThroughSeq})
	}
	return q, nil
}

// searchWords splits a plain-text search. It is never read as FTS syntax:
// the store quotes every word.
func searchWords(q string) ([]string, error) {
	if len(q) > maxSearchBytes {
		return nil, errSearchTooLong
	}
	words := strings.Fields(q)
	if len(words) > maxSearchWords {
		return nil, errSearchTooLong
	}
	return words, nil
}

// listMessages serves GET /messages: newest first, a page at a time.
func (h *Handler) listMessages(w http.ResponseWriter, r *http.Request, c caller) {
	q, err := h.inboxQuery(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	limit := q.Limit
	q.Limit++ // one more tells whether there is a next page
	if len(q.Search) > 0 {
		leave, err := h.searches.enter(r.Context(), c.id.UserID())
		if err != nil {
			h.fail(w, r, err)
			return
		}
		defer leave()
	}
	page, err := h.store.ListInboxPage(r.Context(), q)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	ms := page.Messages
	out := messagePage{Messages: make([]inboxJSON, 0, min(len(ms), limit)), CutShort: page.CutShort}
	if len(ms) > limit {
		ms = ms[:limit]
		out.Next = strconv.FormatInt(ms[limit-1].Seq, 10)
	} else if page.Resume > 0 {
		// Cut short with older matches not looked at: the next page goes on
		// from where the search stopped.
		out.Next = strconv.FormatInt(page.Resume, 10)
	}
	for _, m := range ms {
		j := toInboxJSON(m.Message, m.Read)
		j.Updates = m.Updates
		out.Messages = append(out.Messages, j)
	}
	writeJSON(w, http.StatusOK, out)
}

// message finds a stored message the caller may read. A message that does
// not exist and one in a topic the caller cannot read are the same 403
// (admins, who can read everything, get 404).
func (h *Handler) message(r *http.Request, c caller) (*store.Message, error) {
	id := r.PathValue("id")
	if !messageIDPattern.MatchString(id) {
		return nil, h.noTopic(c)
	}
	m, err := h.store.MessageByID(r.Context(), h.workspaceID, id, h.now().Unix())
	if errors.Is(err, store.ErrNotFound) {
		return nil, h.noTopic(c)
	}
	if err != nil {
		return nil, err
	}
	if _, _, err := h.auth.ReadTopic(r.Context(), c.id, m.Topic); err != nil {
		return nil, err
	}
	return m, nil
}

func (h *Handler) getMessage(w http.ResponseWriter, r *http.Request, c caller) {
	m, err := h.message(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	read, err := h.store.IsRead(r.Context(), c.id.UserID(), m)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	j := toInboxJSON(m, read)
	_, err = h.mayDelete(r.Context(), c, m)
	if err != nil && !errors.Is(err, errSequenceNotYours) && !errors.Is(err, auth.ErrForbidden) {
		h.fail(w, r, err)
		return
	}
	can := err == nil
	j.CanDelete = &can
	writeJSON(w, http.StatusOK, j)
}

// versions serves GET /messages/{id}/versions: every version of the
// message's sequence, newest first (the row's "updated N times").
func (h *Handler) versions(w http.ResponseWriter, r *http.Request, c caller) {
	m, err := h.message(r, c)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	ms, err := h.store.SequenceVersions(r.Context(), m.TopicID, m.Sequence(), h.now().Unix())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := messagePage{Messages: make([]inboxJSON, 0, len(ms))}
	for _, v := range ms {
		read, err := h.store.IsRead(r.Context(), c.id.UserID(), v)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		out.Messages = append(out.Messages, toInboxJSON(v, read))
	}
	writeJSON(w, http.StatusOK, out)
}

// setRead returns POST /messages/{id}/read or /unread.
func (h *Handler) setRead(read bool) nativeFunc {
	return func(w http.ResponseWriter, r *http.Request, c caller) {
		m, err := h.message(r, c)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if err := h.store.SetRead(r.Context(), c.id.UserID(), m, read); err != nil {
			h.fail(w, r, err)
			return
		}
		h.notifyRead(c.id.UserID(), readEvent{ID: m.ID, Read: &read})
		w.WriteHeader(http.StatusNoContent)
	}
}

type readAllRequest struct {
	Topic   string `json:"topic"`
	Through int64  `json:"through"`
}

// readAll marks everything up to and including through as read, in one
// topic or in every subscribed one. Messages that arrived later stay unread.
func (h *Handler) readAll(w http.ResponseWriter, r *http.Request, c caller) {
	var in readAllRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if in.Through < 1 {
		h.fail(w, r, errParamInvalid.with("through must be the seq of a message"))
		return
	}
	var ids []int64
	if in.Topic != "" {
		t, err := h.readableTopic(r, c, in.Topic)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		ids, in.Topic = []int64{t.ID}, t.Name
	} else {
		subs, err := h.auth.InboxTopics(r.Context(), c.id)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		for _, s := range subs {
			ids = append(ids, s.ID)
		}
	}
	if err := h.store.MarkAllRead(r.Context(), c.id.UserID(), ids, in.Through); err != nil {
		h.fail(w, r, err)
		return
	}
	h.notifyRead(c.id.UserID(), readEvent{Topic: in.Topic, Through: in.Through})
	w.WriteHeader(http.StatusNoContent)
}

// composeRequest is a publish from the web app.
type composeRequest struct {
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Priority int      `json:"priority"`
	Tags     []string `json:"tags"`
	Markdown bool     `json:"markdown"`
	// Filename names the file of a multipart compose (default: the file's own name).
	Filename string `json:"-"`
	// Delay is "Send later": a Unix time, or any form ntfy's X-Delay takes.
	Delay string `json:"delay"`
}

// compose serves POST /messages: the same access decision, validation,
// limits, topic creation, storage and fan-out as the ntfy routes (accept),
// answered in the inbox shape. A multipart/form-data body carries the same
// fields and one file (compose_file.go).
func (h *Handler) compose(w http.ResponseWriter, r *http.Request, c caller) {
	if isMultipart(r) {
		h.composeWithFile(w, r, c)
		return
	}
	var in composeRequest
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	pr, t, exists, err := h.composeRequest(r, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.composed(w, r, c, pr, t, exists)
}

// composeRequest checks a composed message and the right to send it.
func (h *Handler) composeRequest(r *http.Request, in composeRequest) (*publishRequest, store.Topic, bool, error) {
	if in.Topic == "" {
		return nil, store.Topic{}, false, errTopicInvalid
	}
	if err := checkTopic(in.Topic); err != nil {
		return nil, store.Topic{}, false, err
	}
	t, exists, err := h.publishTopic(r, in.Topic)
	if err != nil {
		return nil, store.Topic{}, false, err
	}
	if in.Priority < 0 || in.Priority > 5 {
		return nil, store.Topic{}, false, errPriorityInvalid
	}
	var tags []string
	for _, tag := range in.Tags {
		if tag = strings.TrimSpace(tag); tag != "" {
			tags = append(tags, tag)
		}
	}
	pr := &publishRequest{
		topic: in.Topic, title: in.Title, message: strings.TrimSpace(in.Message), priority: in.Priority,
		tags: tags, markdown: in.Markdown, cache: true, delay: in.Delay,
	}
	return pr, t, exists, nil
}

// composed stores and fans out a composed message and answers with it.
func (h *Handler) composed(w http.ResponseWriter, r *http.Request, c caller, pr *publishRequest, t store.Topic, exists bool) {
	m, _, err := h.accept(r, pr, t, exists)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	read, err := h.store.IsRead(r.Context(), c.id.UserID(), m)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toInboxJSON(m, read))
}
