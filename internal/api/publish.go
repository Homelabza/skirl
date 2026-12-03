// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/attach"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
)

const (
	maxMessageBytes = 4096
	maxTitleBytes   = 1024
	maxJSONBody     = 32 << 10
	triggered       = "triggered"
	storeTimeout    = 10 * time.Second
)

// publishRequest is a publish after every source has been read.
type publishRequest struct {
	topic      string
	message    string
	title      string
	priority   int // 0 = not set
	tags       []string
	click      string
	icon       string
	actions    []action
	markdown   bool
	sequenceID string
	cache      bool
	// Attachments (M6b, section 1): a file name, a link to a file elsewhere
	// (X-Attach), or a file uploaded with this request.
	filename  string
	attachURL string
	upload    *attach.Upload
	committed bool // the upload's row is stored
	// Scheduled delivery (section 2): the delay as sent, the time zone it
	// is read in, and once resolved the time it comes due.
	delay    string
	timezone string
	due      time.Time
	// Templates (M6c): the template parameter (yes/1: inline; else a
	// name), the priority as sent (a template too), the events a sender
	// chose and what the template answers with.
	template     string
	priorityText string
	events       string
	reply        string
	dropped      string // the event a dropped publish saw
	// named is the named template applied, by its canonical name: the
	// topic's sender (senders.go). template is "" once it has rendered.
	named string
}

// fromParams reads the headers and query string of a publish request.
// Features that arrive in later milestones are refused here.
func fromParams(r *http.Request) (*publishRequest, error) {
	p := newParams(r)
	// ntfy checks these before anything else (even an invalid priority).
	if p.get(pEmail) != "" {
		return nil, errEmailDisabled
	}
	if p.get(pCall) != "" {
		return nil, errCallDisabled
	}
	// With a template the priority is read after rendering, as in ntfy.
	template := p.get(pTemplate)
	priorityText := p.get(pPriority)
	priority := 0
	if template == "" {
		var err error
		if priority, err = parsePriority(priorityText); err != nil {
			return nil, err
		}
	}
	message := p.get(pMessage)
	if !tmpl.IsInline(template) {
		// As ntfy: a "\n" in the Message parameter is a newline, except in an
		// inline template, where it is turned after rendering.
		message = strings.ReplaceAll(message, `\n`, "\n")
	}
	actions, err := parseActions(p.get(pActions))
	if err != nil {
		return nil, err
	}
	pr := &publishRequest{
		// As in ntfy, bad bytes in the Message parameter become U+FFFD.
		message:    strings.ToValidUTF8(message, "\uFFFD"),
		title:      p.get(pTitle),
		priority:   priority,
		tags:       parseTags(p.get(pTags)),
		click:      p.get(pClick),
		icon:       p.get(pIcon),
		actions:    actions,
		markdown:   truthy(p.get(pMarkdown)) || isMarkdown(r.Header.Get("Content-Type")),
		sequenceID: p.get(pSequenceID),
		cache:      true,
		filename:   p.get(pFilename),
		attachURL:  p.get(pAttach),
		delay:      p.get(pDelay),
		timezone:   p.get(pTimezone),
		template:   template,
		events:     p.get(pEvents),
	}
	if template != "" {
		pr.priorityText = priorityText
	}
	if v, ok := parseBool(p.get(pCache)); ok && !v {
		pr.cache = false
	}
	return pr, nil
}

func isMarkdown(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && mt == "text/markdown"
}

func (pr *publishRequest) validate() error {
	if len(pr.title) > maxTitleBytes {
		return errTitleTooLarge
	}
	if !utf8.ValidString(pr.title) {
		return errTitleNotUTF8
	}
	if err := checkTags(pr.tags); err != nil {
		return err
	}
	if err := checkIcon(pr.icon); err != nil {
		return err
	}
	if err := checkSequenceID(pr.sequenceID); err != nil {
		return err
	}
	// A template may be up to 32 KB (the engine's limit); what it renders
	// is held to the message limit after rendering, as in ntfy.
	if len(pr.message) > maxMessageBytes && pr.template == "" {
		return errMessageTooLarge
	}
	if pr.attachURL != "" && !validAttachURL(pr.attachURL) {
		return errAttachmentURLInvalid
	}
	return nil
}

// publishBody handles PUT/POST /{topic}: the body is the message.
func (h *Handler) publishBody(w http.ResponseWriter, r *http.Request) {
	topic := r.PathValue("topic")
	if err := checkTopic(topic); err != nil {
		writeError(w, h.log, r, err)
		return
	}
	// ntfy decides access before it reads any parameter.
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
	// Everything but the body is checked before a file is stored.
	if err := pr.validate(); err != nil {
		writeError(w, h.log, r, err)
		return
	}
	if err := h.resolveDelay(pr); err != nil {
		writeError(w, h.log, r, err)
		return
	}
	// A topic listening for a real message keeps the body (capture.go).
	keep := h.captureBody(r, t, exists)
	err = h.readBodyOrTemplate(r, pr)
	if bodyCut(err) == nil { // a body cut short is not what the sender sent
		keep(pr)
	}
	if err != nil {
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

// readBodyOrTemplate reads the body as the message or a file, or, with a
// template (and neither a file name nor a link to one, as in ntfy), as the
// template's data.
func (h *Handler) readBodyOrTemplate(r *http.Request, pr *publishRequest) error {
	if pr.template != "" && pr.attachURL == "" && pr.filename == "" {
		return h.applyTemplate(r, pr)
	}
	return h.readBody(r, pr)
}

// publishGet handles GET /{topic}/publish, /send and /trigger.
func (h *Handler) publishGet(w http.ResponseWriter, r *http.Request) {
	topic := r.PathValue("topic")
	if err := checkTopic(topic); err != nil {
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
	// A GET has no body: with a template, ntfy answers that it is not JSON.
	if pr.template != "" {
		if err := h.applyTemplate(r, pr); err != nil {
			if errors.Is(err, tmpl.ErrDropped) {
				h.replyDropped(w, r, pr, t, exists)
				return
			}
			writeError(w, h.log, r, err)
			return
		}
	}
	pr.topic = topic
	h.publish(w, r, pr, t, exists)
}

// jsonPublish is the body of PUT/POST / (docs.ntfy.sh/publish/#publish-as-json).
// Email and call are refused, as ntfy does when they are not configured.
type jsonPublish struct {
	Topic      string          `json:"topic"`
	Message    string          `json:"message"`
	Title      string          `json:"title"`
	Tags       []string        `json:"tags"`
	Priority   int             `json:"priority"`
	Actions    json.RawMessage `json:"actions"`
	Click      string          `json:"click"`
	Attach     string          `json:"attach"`
	Markdown   bool            `json:"markdown"`
	Icon       string          `json:"icon"`
	Filename   string          `json:"filename"`
	Delay      string          `json:"delay"`
	Timezone   string          `json:"timezone"`
	SequenceID string          `json:"sequence_id"`
	Email      string          `json:"email"`
	Call       string          `json:"call"`
}

// publishJSON handles PUT/POST /. JSON fields win over headers, which win
// over the query string.
func (h *Handler) publishJSON(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBody+1))
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	if len(raw) > maxJSONBody {
		writeError(w, h.log, r, errJSONBodyTooLarge)
		return
	}
	var in jsonPublish
	if err := json.Unmarshal(raw, &in); err != nil {
		writeError(w, h.log, r, errJSONInvalid)
		return
	}
	if in.Topic == "" {
		writeError(w, h.log, r, errTopicInvalid)
		return
	}
	if err := checkTopic(in.Topic); err != nil {
		writeError(w, h.log, r, err)
		return
	}
	t, exists, err := h.publishTopic(r, in.Topic)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	pr, err := h.fromJSON(r, &in)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	h.publish(w, r, pr, t, exists)
}

// fromJSON reads the fields of a JSON publish whose topic was checked.
func (h *Handler) fromJSON(r *http.Request, in *jsonPublish) (*publishRequest, error) {
	if in.Email != "" {
		return nil, errEmailDisabled
	}
	if in.Call != "" {
		return nil, errCallDisabled
	}
	pr, err := fromParams(r)
	if err != nil {
		return nil, err
	}
	pr.topic = in.Topic
	if m := strings.TrimSpace(in.Message); m != "" {
		pr.message = m
	}
	if in.Title != "" {
		pr.title = in.Title
	}
	if in.Priority != 0 {
		if in.Priority < 1 || in.Priority > 5 {
			return nil, errPriorityInvalid
		}
		pr.priority = in.Priority
	}
	var tags []string
	for _, t := range in.Tags {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	if len(tags) > 0 {
		pr.tags = tags
	}
	if in.Click != "" {
		pr.click = in.Click
	}
	if in.Icon != "" {
		pr.icon = in.Icon
	}
	if in.Markdown {
		pr.markdown = true
	}
	if in.SequenceID != "" {
		pr.sequenceID = in.SequenceID
	}
	if in.Attach != "" {
		pr.attachURL = in.Attach
	}
	if in.Delay != "" {
		pr.delay = in.Delay
	}
	if in.Timezone != "" {
		pr.timezone = in.Timezone
	}
	if in.Filename != "" {
		pr.filename = in.Filename
	}
	if len(in.Actions) > 0 && string(in.Actions) != "null" {
		actions, err := parseActionsJSON(in.Actions)
		if err != nil {
			return nil, err
		}
		pr.actions = actions
	}
	return pr, nil
}

// publish handles a validated-access publish on the ntfy routes and answers
// with the message in ntfy's shape.
func (h *Handler) publish(w http.ResponseWriter, r *http.Request, pr *publishRequest, topic store.Topic, exists bool) {
	m, wire, err := h.accept(r, pr, topic, exists)
	if err != nil {
		writeError(w, h.log, r, err)
		return
	}
	h.noteSender(r, pr, m.TopicID)
	writeReply(w, pr.reply, wire, "")
}

// discard removes a file uploaded with a publish that failed.
func (h *Handler) discard(pr *publishRequest) {
	if pr.upload == nil || h.attach == nil {
		return
	}
	if pr.committed {
		h.attach.Remove(context.Background(), pr.upload)
	} else {
		h.attach.Discard(pr.upload)
	}
	pr.upload = nil
}

// accept validates, creates the topic if the caller may and it does not
// exist, stores, then fans out: a message never reaches a subscriber
// before it is durably stored (unless Cache: no asked for it not to be
// stored at all). Every publish goes through here: the ntfy routes and the
// web app's POST /api/v1/messages.
func (h *Handler) accept(r *http.Request, pr *publishRequest, topic store.Topic, exists bool) (m *store.Message, wire *wireMessage, err error) {
	defer func() {
		if err != nil {
			h.discard(pr)
		}
	}()
	// As ntfy does with every message: no NULs in the text.
	pr.message, pr.title = strings.ReplaceAll(pr.message, "\x00", ""), strings.ReplaceAll(pr.title, "\x00", "")
	if err := pr.validate(); err != nil {
		return nil, nil, err
	}
	if err := h.resolveDelay(pr); err != nil {
		return nil, nil, err
	}
	c := callerOf(r)

	// Finish the write even if the client goes away mid-request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), storeTimeout)
	defer cancel()
	now := h.now().Unix()
	if !exists {
		var err error
		if topic, err = h.createTopic(ctx, c, pr.topic); err != nil {
			return nil, nil, err
		}
		// The creator's inbox gained the topic.
		h.notifyTopics(c.id.UserID())
	}
	m = &store.Message{
		ID:          randomID(messageIDLen),
		WorkspaceID: h.workspaceID,
		TopicID:     topic.ID,
		Topic:       topic.Name,
		Time:        now,
		SequenceID:  pr.sequenceID,
		Title:       pr.title,
		Body:        pr.message,
		Priority:    pr.priority,
		Tags:        pr.tags,
		Click:       pr.click,
		Icon:        pr.icon,
		Markdown:    pr.markdown,
		SenderIP:    c.addr.String(),
		// Repeats are a sender's own (RC7): the person, a narrowed
		// token, or anyone without credentials.
		GroupSender: senderKey(c),
	}
	if !pr.due.IsZero() {
		// As in ntfy, a scheduled message's time is when it comes due.
		m.Time, m.Scheduled = pr.due.Unix(), true
	}
	if pr.cache {
		m.Expires = m.Time + int64(topic.RetentionDays)*24*60*60
	}
	h.attachTo(m, pr, m.Time)
	if m.Body == "" {
		m.Body = triggered
	}
	// m.Priority stays 0 when the publisher set none: it counts as 3 but is
	// not shown, as in ntfy.
	if len(pr.actions) > 0 {
		if m.Actions, err = json.Marshal(pr.actions); err != nil {
			return nil, nil, err
		}
	}
	// A sequence belongs to its sender: another sender's message goes into
	// a sequence of its own (sequence_owner.go).
	if m.SequenceID, err = h.sendSequence(ctx, c, topic, m, pr.cache, now); err != nil {
		return nil, nil, err
	}
	base := h.publicBase(r)
	wire = toWire(m, pr.topic, base)
	m.Size = replaySize(m, wire, pr.actions)
	// The file's row goes first: a file is only served once its message is
	// stored, and an hour-old row without one is swept away.
	if err := h.commitUpload(ctx, c, m, pr); err != nil {
		return nil, nil, err
	}
	// A message naming a sequence replaces a version still waiting for its
	// time, as in ntfy.
	if m.SequenceID != "" {
		if _, err := h.store.DeleteScheduledSequence(ctx, topic.ID, m.SequenceID); err != nil {
			return nil, nil, err
		}
	}
	if pr.cache {
		if err := h.store.InsertMessage(ctx, m); err != nil {
			return nil, nil, err
		}
	}
	// A scheduled message reaches no one until it comes due (scheduler.go);
	// the topic's Scheduled list shows it.
	if !m.Scheduled {
		h.fanOut(m, topic, pr.cache)
	} else {
		h.changed("scheduled", toTopic, 0, topic.Name)
	}
	wire.Expires = m.Expires
	return m, wire, nil
}

// fanOut sends a stored (or Cache: no) message to live subscribers and,
// queued, to devices. Not stored: nothing to open, so no push.
func (h *Handler) fanOut(m *store.Message, topic store.Topic, stored bool) {
	h.hub.Publish(hub.KeyFor(h.workspaceID, topic.Name), m)
	h.changed("messages", toAdmins, 0, "")
	if stored {
		h.push.Notify(m, topic)
	}
}

// resolveDelay reads pr's delay once: when it comes due, or why not. As in
// ntfy, Cache: no is refused before the delay is read, and a time zone is
// read only with a delay.
func (h *Handler) resolveDelay(pr *publishRequest) error {
	if pr.delay == "" || !pr.due.IsZero() {
		return nil
	}
	if !pr.cache {
		return errDelayNoCache
	}
	maxDelay := settings.DefaultMessages().MaxDelay
	if h.settings != nil {
		maxDelay = h.settings.Get().Messages.MaxDelay
	}
	due, err := parseDelay(pr.delay, pr.timezone, h.now(), maxDelay)
	if err != nil {
		return err
	}
	pr.due = due
	return nil
}
