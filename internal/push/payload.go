// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	webpush "github.com/ergochat/webpush-go/v2"
)

// MaxPlaintext is the largest payload that fits one 4096-byte record as the
// push library builds it: the record holds the aes128gcm header (16-byte
// salt, 4-byte record size, 1-byte key id length, 65-byte key), then the
// plaintext, a padding delimiter and the 16-byte tag.
const MaxPlaintext = int(webpush.MaxRecordSize) - (16 + 4 + 1 + 65) - 1 - 16

// maxActions is how many view or http actions a push carries.
const maxActions = 2

// ErrTooLarge: even with the body, the actions and the title cut down, the
// payload does not fit. Never sent.
var ErrTooLarge = errors.New("push payload does not fit one record")

const ellipsis = "…"

// Payload is one JSON document in both forms (docs/SPEC.md, section 9.3).
// It is a Declarative Web Push message (Push API, section 3.3). A browser
// that parses those runs the service worker only when the message is
// mutable, and then hands it the Notification it made, not the JSON
// (section 10.3). So what the worker needs rides in notification.data,
// which reaches it either way; browsers without Declarative Web Push hand
// the worker the whole document.
//
// Mutable is sent twice: at the top level, where the spec's parser reads
// it, and inside notification, in case a browser reads it there. Each
// parser ignores the copy it does not know. The iPhone row of
// docs/testing/devices.md settles which one Safari honours.
type Payload struct {
	WebPush      int          `json:"web_push"`
	Mutable      bool         `json:"mutable"`
	Notification Notification `json:"notification"`
	// keep is how many characters at the start of the title Fit never
	// cuts: a group's counter (withGroup).
	keep int
}

// Notification is the declarative part. Navigate is required by it.
type Notification struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Navigate string `json:"navigate"`
	Tag      string `json:"tag"`
	// Image is an attached picture on this server, for browsers that show
	// one in a notification.
	Image   string           `json:"image,omitempty"`
	Silent  bool             `json:"silent"`
	Mutable bool             `json:"mutable"`
	Data    NotificationData `json:"data"`
}

// NotificationData is notification.data: Skirl's part, under its own key.
type NotificationData struct {
	Skirl Data `json:"skirl"`
}

// newPayload puts n and d together as a mutable declarative message.
func newPayload(n Notification, d Data) Payload {
	n.Mutable = true
	n.Data = NotificationData{Skirl: d}
	return Payload{WebPush: 8030, Mutable: true, Notification: n}
}

// Data is what the service worker reads. ID and Topic are empty for a test
// notification.
type Data struct {
	V        int      `json:"v"`
	ID       string   `json:"id"`
	Topic    string   `json:"topic"`
	Priority int      `json:"priority"`
	Time     int64    `json:"time"`
	Receipt  string   `json:"receipt"`
	Unread   int      `json:"unread"`
	Actions  []Action `json:"actions,omitempty"`
	// Withdrawn names the sequences deleted or cleared lately in the
	// reader's topics: the worker closes their notifications (withdraw.go).
	Withdrawn []Withdrawn `json:"withdrawn,omitempty"`
	// Move: the server's push key was replaced and this device's
	// subscription is on the old one; the worker asks the server for the
	// new key with this push's receipt token and subscribes again
	// (rotate.go). It carries no key: a push forged with the old one could
	// not hand the worker a key of its own.
	Move bool `json:"move,omitempty"`
	// Group is the repeats group of the message (RC7; groups.go), absent
	// for a message in none.
	Group *GroupData `json:"group,omitempty"`
}

// GroupData is data.skirl.group: the group's name (the seq of its first
// message), how many of its messages are stored, and whether this push is
// a quiet update of the device's notification of it rather than an alert.
type GroupData struct {
	Seq    int64 `json:"seq"`
	Count  int   `json:"count"`
	Update bool  `json:"update"`
}

// Counter is what a group's title starts with from its second message on:
// "×12 ". At the start, because every platform cuts a long title at its
// end (and Fit does too), and before a tag's emoji, so it is in the same
// place on every notification and is where the eye lands: it is the one
// part that changes from one update to the next.
func Counter(count int) string {
	if count < 2 {
		return ""
	}
	return "×" + strconv.Itoa(count) + " "
}

// withGroup makes p the push of a message in a group: data.skirl.group,
// the counter in front of the title, and for an update the tag of the
// device's alert, which it replaces, and no sound.
func withGroup(p *Payload, g *groupPush) {
	p.Notification.Data.Skirl.Group = &GroupData{Seq: g.seq, Count: g.count, Update: g.update}
	if c := Counter(g.count); c != "" {
		p.Notification.Title = c + p.Notification.Title
		p.keep = utf8.RuneCountInString(c)
	}
	if g.update {
		p.Notification.Tag = g.tag
		p.Notification.Silent = true
	}
}

// Action is a notification button: a view action's label and URL to open,
// or an http action's label and id. The worker runs an http action as the
// server stores it, read by that id (its headers may hold secrets, which
// stay out of the push), from the reader's browser (docs/specs/M6b.md,
// section 5).
type Action struct {
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
	Run   string `json:"run,omitempty"`
}

// encode writes p as compact JSON without HTML escaping (which would turn
// every < into six bytes).
func encode(p *Payload) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		panic(err) // strings and numbers only
	}
	return bytes.TrimRight(b.Bytes(), "\n")
}

// Fit encodes p, shortening it until it fits MaxPlaintext: first without
// the withdrawn sequences, the oldest first; then the body (on a character
// boundary, ending with …); if that is not enough, without the actions
// (and as much body as then fits); then the title, from its end, never into
// a group's counter at its start. It changes p to what is sent.
func Fit(p *Payload) ([]byte, error) {
	w := &p.Notification.Data.Skirl.Withdrawn
	for {
		if b := encode(p); len(b) <= MaxPlaintext {
			return b, nil
		}
		if len(*w) == 0 {
			break
		}
		*w = (*w)[:len(*w)-1]
	}
	body := p.Notification.Body
	if shorten(p, &p.Notification.Body, 0) {
		return encode(p), nil
	}
	p.Notification.Data.Skirl.Actions = nil
	p.Notification.Body = body
	if b := encode(p); len(b) <= MaxPlaintext {
		return b, nil
	}
	if shorten(p, &p.Notification.Body, 0) {
		return encode(p), nil
	}
	if shorten(p, &p.Notification.Title, p.keep) {
		return encode(p), nil
	}
	return nil, ErrTooLarge
}

// shorten cuts *field to the most characters (then …) with which the
// payload fits, never fewer than keep, and reports whether any length
// does. If none does, the field is left as its first keep characters for
// the next step.
func shorten(p *Payload, field *string, keep int) bool {
	runes := []rune(*field)
	keep = min(keep, len(runes))
	set := func(n int) {
		*field = string(runes[:n])
		if n > keep {
			*field += ellipsis // the counter alone, or nothing, needs none
		}
	}
	fits := func(n int) bool {
		set(n)
		return len(encode(p)) <= MaxPlaintext
	}
	if len(runes) == 0 || !fits(keep) {
		set(keep)
		return false
	}
	// The full length did not fit; find the longest prefix that does.
	lo, hi := keep, len(runes)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fits(mid) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	set(lo)
	return true
}

// pushActions picks, in order, up to two view actions with a URL the web
// app would also turn into a link (http, https, mailto, tel, geo) and http
// actions with an http or https URL. copy and broadcast are not offered on
// notifications.
func pushActions(raw json.RawMessage) []Action {
	if len(raw) == 0 {
		return nil
	}
	var all []struct {
		ID     string `json:"id"`
		Action string `json:"action"`
		Label  string `json:"label"`
		URL    string `json:"url"`
	}
	if json.Unmarshal(raw, &all) != nil {
		return nil
	}
	var out []Action
	for _, a := range all {
		if !utf8.ValidString(a.Label) {
			continue
		}
		switch {
		case a.Action == "view" && allowedURL(a.URL):
			out = append(out, Action{Label: a.Label, URL: a.URL})
		case a.Action == "http" && a.ID != "" && webURL(a.URL):
			out = append(out, Action{Label: a.Label, Run: a.ID})
		default:
			continue
		}
		if len(out) == maxActions {
			break
		}
	}
	return out
}

// webURL: an absolute http or https URL.
func webURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && u.Host != ""
}

// allowedURL is the web app's link allow-list (web/src/lib/links.ts).
func allowedURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto", "tel", "geo":
		return true
	}
	return false
}
