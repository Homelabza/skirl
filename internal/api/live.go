// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
)

// Every page updates by itself (docs/specs/T1a.md, section 3). After a
// change the server tells the event streams of the pages that show it
// what changed, never the data: "changed" with {"what": "tokens"}, and
// the page fetches its lists again. The streams are the ones the tabs
// already hold (GET /api/v1/events). Admin-only changes go only to
// admins' streams, a topic's only to streams that may read the topic.
//
// What changed (web/src/api/live.ts maps each to the lists it refetches):
//
//	people       an account (Admin → People, a topic's Access tab)
//	tokens       a token (Settings, a topic's Send tab, Admin → Tokens)
//	devices      a device or a browser's report (Settings, Diagnostics)
//	deliveries   a delivery's state (the delivery lines, Delivery log)
//	topics       a topic's settings or its counts (Admin → Topics, the lists)
//	access       who may use a topic (its Access tab)
//	scheduled    a scheduled message (a topic's Scheduled list)
//	messages     a message was published (Overview, Admin → Topics)
//	templates    a template (the template list, the Send tab's choice)
//	settings     the server's settings (Admin → Settings, the address, the proxy)
//	quiet        quiet hours (Settings)
//	diagnostics  a run of the server checks ended (Overview, Diagnostics)
//	capture      a topic caught a webhook body, or started or stopped listening (its Send tab, Connect)
//	sessions     a session was signed out, ended or unlocked, or a "Lock after" changed (Settings, a person in Admin → People)
const eventChanged = "changed"

type changedJSON struct {
	What  string `json:"what"`
	Topic string `json:"topic,omitempty"`
}

// audience is who hears about a change.
type audience uint8

const (
	toCaller   audience = 1 << iota // the caller's own streams (their other tabs)
	toAdmins                        // every admin's streams
	toEveryone                      // every signed-in stream
	toTopic                         // streams that may read the route's {name} topic
)

// liveWindow: the same change is announced at once, then at most once more
// per window however often it happens (a busy topic publishes many
// messages a second; the pages need one refetch).
//
// RC6 measured it with a burst (burst_test.go): four devices of one admin
// that confirm every push, one topic. Per minute, each of the admin's
// streams heard 36 "deliveries" at the incident's 9 messages a minute (90
// when the phones confirm over 5 seconds, as phones do) and 120 at 10 a
// second, half of them twice: once as the person, once as an admin. Now
// an admin hears a change once, as an admin (notAdmins): at most one
// "deliveries" and one "messages" a second, whatever the rate. The window
// stays one second: the first of a quiet spell still goes at once, the
// app spaces its own refetching (web/src/api/live.ts), and "message"
// events, one per message, are not coalesced (the inbox and RC7's
// counters are built from them).
const liveWindow = time.Second

type liveKey struct {
	user   int64 // 0: the workspace's streams
	admins bool
	// notAdmins: an admin's streams skip it, for a change that is also
	// announced to the admins (toCaller|toAdmins): they hear that one.
	notAdmins bool
	topic     string
	what      string
}

type liveNotifier struct {
	mu      sync.Mutex
	pending map[liveKey]bool // in its window; true: changed again since
	deliver func(liveKey)
	// after runs f once d has passed: time.AfterFunc, which a test
	// replaces to drive the windows by its own clock.
	after func(d time.Duration, f func())
}

func afterFunc(d time.Duration, f func()) { time.AfterFunc(d, f) }

func (n *liveNotifier) notify(k liveKey) {
	n.mu.Lock()
	if _, waiting := n.pending[k]; waiting {
		n.pending[k] = true
		n.mu.Unlock()
		return
	}
	n.pending[k] = false
	n.mu.Unlock()
	n.deliver(k)
	n.after(liveWindow, func() {
		n.mu.Lock()
		again := n.pending[k]
		delete(n.pending, k)
		n.mu.Unlock()
		if again {
			n.notify(k)
		}
	})
}

func (h *Handler) deliverChange(k liveKey) {
	e := hub.Event{Name: eventChanged, Data: changedJSON{What: k.what, Topic: k.topic}, Admins: k.admins, NotAdmins: k.notAdmins, Topic: k.topic}
	if k.user != 0 {
		h.hub.PublishUser(hub.User{WorkspaceID: h.workspaceID, UserID: k.user}, e)
		return
	}
	h.hub.PublishWorkspace(h.workspaceID, e)
}

// changed announces what changed to an audience: user is the caller (for
// toCaller), topic the topic (for toTopic). A change for the caller and
// the admins reaches an admin's streams once, as an admin's.
func (h *Handler) changed(what string, to audience, user int64, topic string) {
	if to&toCaller != 0 && user != 0 {
		h.live.notify(liveKey{user: user, what: what, notAdmins: to&toAdmins != 0})
	}
	if to&toAdmins != 0 {
		h.live.notify(liveKey{admins: true, what: what})
	}
	if to&toEveryone != 0 {
		h.live.notify(liveKey{what: what})
	}
	if to&toTopic != 0 && topic != "" {
		h.live.notify(liveKey{topic: strings.ToLower(topic), what: what})
	}
}

// statusWriter remembers the status a handler answered with.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(p []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(p)
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// announce wraps a route that changes something: after a success it tells
// the audience what changed.
func (h *Handler) announce(what string, to audience, fn nativeFunc) nativeFunc {
	return func(w http.ResponseWriter, r *http.Request, c caller) {
		sw := &statusWriter{ResponseWriter: w}
		fn(sw, r, c)
		if sw.status == 0 || sw.status < 300 {
			h.changed(what, to, c.id.UserID(), r.PathValue("name"))
		}
	}
}

// passes says whether a stream of id may hear e.
func (h *Handler) passes(ctx context.Context, id auth.Identity, names []string, e hub.Event) bool {
	if (e.Admins && !id.Admin()) || (e.NotAdmins && id.Admin()) {
		return false
	}
	if e.Topic == "" || slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, e.Topic) }) {
		return true
	}
	_, exists, err := h.auth.ReadTopic(ctx, id, e.Topic)
	return err == nil && exists
}

// DevicesChanged tells a user's pages, and the admins', that one of their
// devices changed (the push service found it failing).
func (h *Handler) DevicesChanged(userID int64) {
	h.notifyTopics(userID)
	h.changed("devices", toCaller|toAdmins, userID, "")
}

// DeliveriesChanged tells a user's pages, and the admins', that their
// deliveries changed.
func (h *Handler) DeliveriesChanged(userID int64) {
	h.changed("deliveries", toCaller|toAdmins, userID, "")
}

// DiagnosticsDone tells the admins' pages that a run of the server checks
// ended.
func (h *Handler) DiagnosticsDone() { h.changed("diagnostics", toAdmins, 0, "") }
