// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"

	"github.com/homelabza/skirl/internal/store"
)

// Event names, as in ntfy.
const (
	eventOpen      = "open"
	eventKeepalive = "keepalive"
	eventMessage   = "message"
)

// defaultPriority is what a message without a priority counts as.
const defaultPriority = 3

// wireMessage is ntfy's JSON message format. Field order follows what ntfy
// v2.38.2 sends; optional fields are omitted when unset.
type wireMessage struct {
	ID          string          `json:"id"`
	SequenceID  string          `json:"sequence_id,omitempty"`
	Time        int64           `json:"time"`
	Expires     int64           `json:"expires,omitempty"`
	Event       string          `json:"event"`
	Topic       string          `json:"topic"`
	Title       string          `json:"title,omitempty"`
	Message     string          `json:"message,omitempty"`
	Priority    int             `json:"priority,omitempty"`
	Tags        []string        `json:"tags,omitempty"`
	Click       string          `json:"click,omitempty"`
	Icon        string          `json:"icon,omitempty"`
	Actions     json.RawMessage `json:"actions,omitempty"`
	Attachment  *wireAttachment `json:"attachment,omitempty"`
	ContentType string          `json:"content_type,omitempty"`
}

// wireAttachment is ntfy's attachment object: name, type, size, expires and
// url for a file of the server's; name and url only for a link elsewhere.
type wireAttachment struct {
	Name    string `json:"name"`
	Type    string `json:"type,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Expires int64  `json:"expires,omitempty"`
	URL     string `json:"url"`
}

// fileURL is where a stored file is served, under base ("" for a path on
// this server): /file/<link>.<ext>. The database holds only the file's key;
// the store or the publish gives the link (store.Attachment.Path).
func fileURL(base string, a *store.Attachment) string {
	return base + a.Path()
}

func toWireAttachment(a *store.Attachment, base string) *wireAttachment {
	if a == nil {
		return nil
	}
	if a.FileID == "" {
		return &wireAttachment{Name: a.Name, URL: a.URL}
	}
	return &wireAttachment{Name: a.Name, Type: a.Type, Size: a.Size, Expires: a.Expires, URL: fileURL(base, a)}
}

// toWire renders a stored message. topic is the name to show, which is the
// spelling the client used (topics match case-insensitively, but ntfy
// clients look subscriptions up by the exact topic string). base is the
// address file links are made with ("" for paths on this server).
func toWire(m *store.Message, topic, base string) *wireMessage {
	w := &wireMessage{
		ID:      m.ID,
		Time:    m.Time,
		Expires: m.Expires,
		Event:   m.EventName(),
		Topic:   topic,
		Title:   m.Title,
		Message: m.Body,
		// Omitted when the publisher set none (0); an explicit 3 is shown, as in ntfy.
		Priority:   m.Priority,
		Tags:       m.Tags,
		Click:      m.Click,
		Icon:       m.Icon,
		Actions:    m.Actions,
		Attachment: toWireAttachment(m.Attachment, base),
	}
	// ntfy includes sequence_id only when it differs from the message id.
	if m.SequenceID != m.ID {
		w.SequenceID = m.SequenceID
	}
	if m.Markdown {
		w.ContentType = "text/markdown"
	}
	return w
}

// replaySize is what a message counts against the replay limit. It is
// ntfy's Message.Size (v2.38.2, model/model.go): the variable-length fields
// as ntfy holds them, where the sequence id defaults to the message id, so
// both servers cut a replay at the same message.
func replaySize(m *store.Message, w *wireMessage, actions []action) int64 {
	seq := m.SequenceID
	if seq == "" {
		seq = m.ID
	}
	n := len(m.ID) + len(seq) + len(w.Event) + len(m.Topic) + len(m.Title) + len(m.Body) +
		len(m.Click) + len(m.Icon) + len(w.ContentType)
	if a := w.Attachment; a != nil {
		n += len(a.Name) + len(a.Type) + len(a.URL)
	}
	for _, t := range m.Tags {
		n += len(t)
	}
	for _, a := range actions {
		n += len(a.ID) + len(a.Action) + len(a.Label) + len(a.URL) + len(a.Method) + len(a.Body) + len(a.Intent) + len(a.Value)
		for k, v := range a.Headers {
			n += len(k) + len(v)
		}
		for k, v := range a.Extras {
			n += len(k) + len(v)
		}
	}
	return int64(n)
}

// controlEvent builds an open or keepalive event.
func controlEvent(event, topics string, now int64) *wireMessage {
	return &wireMessage{ID: randomID(messageIDLen), Time: now, Event: event, Topic: topics}
}
