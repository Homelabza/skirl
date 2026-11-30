// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
)

// writeTimeout bounds each write to a subscriber, so a client that stops
// reading cannot pin a goroutine forever.
const writeTimeout = 30 * time.Second

// errTooSlow ends a subscriber the hub dropped for falling behind.
var errTooSlow = errors.New("subscriber dropped: too slow to keep up")

type subscribeOptions struct {
	poll      bool
	since     store.Since
	filter    filter
	scheduled bool // include messages not yet due (scheduled=1)
}

var messageIDPattern = regexp.MustCompile(`^[A-Za-z0-9]{12}$`)

func parseSubscribeOptions(r *http.Request, now time.Time) (subscribeOptions, error) {
	p := newParams(r)
	o := subscribeOptions{poll: truthy(p.get(pPoll))}
	since, err := parseSince(p.get(pSince), now)
	if err != nil {
		return o, err
	}
	if since.Kind == store.SinceNone && o.poll && p.get(pSince) == "" {
		since.Kind = store.SinceAll // poll defaults to since=all; since=none stays none
	}
	o.since = since
	o.scheduled = truthy(p.get(pScheduled))

	priorities, err := parsePriorityList(p.get(pPriority))
	if err != nil {
		return o, err
	}
	o.filter = filter{
		id:         p.get(pFilterID),
		message:    p.get(pMessage),
		title:      p.get(pTitle),
		priorities: priorities,
		tags:       parseTags(p.get(pTags)),
	}
	return o, nil
}

// parseSince accepts all, latest, none, a Unix timestamp, a duration
// ("10m", "30s", as Go's time.ParseDuration reads them) or a message id.
// none is what ntfy's Android app sends before it has seen any message
// (JsonConnection.kt, WsConnection.kt): nothing old, only new ones.
func parseSince(s string, now time.Time) (store.Since, error) {
	switch s {
	case "", "none":
		return store.Since{Kind: store.SinceNone}, nil
	case "all":
		return store.Since{Kind: store.SinceAll}, nil
	case "latest":
		return store.Since{Kind: store.SinceLatest}, nil
	}
	if ts, err := strconv.ParseInt(s, 10, 64); err == nil && ts >= 0 {
		return store.Since{Kind: store.SinceTime, Time: ts}, nil
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return store.Since{Kind: store.SinceTime, Time: now.Add(-d).Unix()}, nil
	}
	if messageIDPattern.MatchString(s) {
		return store.Since{Kind: store.SinceID, ID: s}, nil
	}
	return store.Since{}, errSinceInvalid
}

// filter narrows which messages a subscription receives. Values match
// exactly (case-sensitive), as in ntfy. A priority filter matches the
// effective priority: 3 when the publisher set none.
type filter struct {
	id, message, title string
	priorities         []int
	tags               []string
}

func (f filter) match(m *store.Message) bool {
	if f.id != "" && m.ID != f.id {
		return false
	}
	if f.message != "" && m.Body != f.message {
		return false
	}
	if f.title != "" && m.Title != f.title {
		return false
	}
	if len(f.priorities) > 0 && !slices.Contains(f.priorities, effectivePriority(m.Priority)) {
		return false
	}
	for _, want := range f.tags {
		if !slices.Contains(m.Tags, want) {
			return false
		}
	}
	return true
}

func effectivePriority(p int) int {
	if p == 0 {
		return defaultPriority
	}
	return p
}

// subscription is a prepared subscribe request, ready to stream.
type subscription struct {
	requested string            // the topic list as the client wrote it
	display   map[string]string // lowercased topic name -> the spelling the client used
	opts      subscribeOptions
	plan      *store.ReplayPlan
	live      *hub.Subscriber // nil when polling
	release   func()          // frees the subscription slot
	// caller and names are checked again when access may have changed
	// (streams_access.go), when a token runs out, and at every keepalive.
	caller caller
	names  []string
	base   string // where file links point
}

// name is the topic name to show for m: the client's own spelling.
func (s *subscription) name(m *store.Message) string {
	if n, ok := s.display[strings.ToLower(m.Topic)]; ok {
		return n
	}
	return m.Topic
}

// subscribe returns the handler for GET /{topics}/{format}.
func (h *Handler) subscribe(format string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, err := h.prepare(r, format)
		if err != nil {
			writeError(w, h.log, r, err)
			return
		}
		defer s.release()
		if s.live != nil {
			defer s.live.Close()
		}
		if format == "ws" {
			h.serveWebSocket(w, r, s)
			return
		}
		h.serveStream(w, r, s, encoders[format])
	}
}

func (h *Handler) prepare(r *http.Request, format string) (*subscription, error) {
	raw := r.PathValue("topics")
	names, err := parseTopicList(raw)
	if err != nil {
		return nil, err
	}

	// As in ntfy, access comes before the protocol check and the options,
	// and every listed topic must be allowed. A topic that does not exist
	// is refused like one the caller may not read (admins excepted: they
	// may wait for it). Subscribing never creates a topic.
	ctx := r.Context()
	c := callerOf(r)
	// Read before the checks: access taken away during them leaves the
	// stream Stale, and it checks again before it delivers anything.
	gen := h.hub.Generation()
	s := &subscription{requested: raw, display: make(map[string]string, len(names)), caller: c, names: names, base: h.publicBase(r)}
	keys := make([]hub.Key, 0, len(names))
	ids := make([]int64, 0, len(names))
	for _, name := range names {
		t, exists, err := h.auth.ReadTopic(ctx, c.id, name)
		if err != nil {
			return nil, accessError(err)
		}
		s.display[strings.ToLower(name)] = name // parseTopicList dropped case-insensitive duplicates
		keys = append(keys, hub.KeyFor(h.workspaceID, name))
		if exists {
			ids = append(ids, t.ID)
		}
	}

	if format == "ws" && !isWebSocketUpgrade(r) {
		return nil, errWebSocketMissing
	}
	if s.opts, err = parseSubscribeOptions(r, h.now()); err != nil {
		return nil, err
	}
	release, ok := h.limits.AcquireSubscription(c.visitor())
	if !ok {
		return nil, errTooManySubscriptions
	}

	// Register for live messages before planning the replay, so nothing
	// published in between is missed; run() drops the overlap. A signed-in
	// caller holds the stream: deleting them ends it (hub.EndUser).
	if !s.opts.poll {
		s.live = h.hub.SubscribeAs(hub.User{WorkspaceID: h.workspaceID, UserID: c.id.UserID()}, keys...)
		s.live.Checked(gen)
	}
	s.plan, err = h.store.PlanReplay(ctx, store.MessageQuery{TopicIDs: ids, Since: s.opts.since, Now: h.now().Unix(), Scheduled: s.opts.scheduled})
	if err != nil {
		if s.live != nil {
			s.live.Close()
		}
		release()
		return nil, err
	}
	s.release = release
	return s, nil
}

// run streams a subscription through send until the client leaves, the
// server shuts down, the caller's access ends, or the hub drops a
// subscriber that fell behind.
//
// Access can change while a stream is open: the token revoked, rotated or
// run out, the person disabled or deleted, the password changed, a grant
// removed, a topic made private or deleted, an admin made a member. The
// stream checks its caller again (recheck) whenever access may have
// changed (the hub says so, streams_access.go), before it delivers
// anything once it may have, when its token runs out, and before every
// keepalive, and ends if the caller may no longer read every topic.
func (h *Handler) run(ctx context.Context, s *subscription, send func(*wireMessage) error) error {
	// expires fires when the stream's token runs out.
	var expires <-chan time.Time
	var expiry *time.Timer
	arm := func() {
		if expiry != nil {
			expiry.Stop()
		}
		expires = nil
		if t := s.caller.id.Token; t != nil && t.ExpiresAt > 0 {
			expiry = time.NewTimer(max(time.Unix(t.ExpiresAt, 0).Sub(h.auth.Now()), 0) + 100*time.Millisecond)
			expires = expiry.C
		}
	}
	defer func() {
		if expiry != nil {
			expiry.Stop()
		}
	}()
	recheck := func() error {
		gen := h.hub.Generation()
		id, err := h.auth.Recheck(ctx, s.caller.id, s.names)
		if err != nil {
			if !errors.Is(err, auth.ErrAccessEnded) && ctx.Err() == nil {
				h.log.Warn("could not re-check a subscription; ending it", "err", err)
			}
			return fmt.Errorf("subscription ended: %w", err)
		}
		s.caller.id = id
		if s.live != nil {
			s.live.Checked(gen)
		}
		arm()
		return nil
	}
	// fresh checks again first if access may have changed since the last
	// check: nothing is delivered on access that was taken away.
	fresh := func() error {
		if s.live != nil && s.live.Stale() {
			return recheck()
		}
		return nil
	}
	if err := fresh(); err != nil {
		return err
	}
	if !s.opts.poll {
		arm()
		if err := send(controlEvent(eventOpen, s.requested, h.now().Unix())); err != nil {
			return err
		}
	}
	err := h.store.Replay(ctx, s.plan, func(m *store.Message) error {
		if !s.opts.filter.match(m) {
			return nil
		}
		if err := fresh(); err != nil {
			return err
		}
		return send(toWire(m, s.name(m), s.base))
	})
	if err != nil || s.opts.poll {
		return err
	}

	keepalive := time.NewTicker(h.keepalive)
	defer keepalive.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-h.streamsDone:
			return nil
		case m, ok := <-s.live.C():
			if !ok {
				if s.live.Dropped() {
					return errTooSlow
				}
				// Ended by the hub: its person deleted or disabled, its
				// topic deleted. A WebSocket says so (1008 "access ended").
				return fmt.Errorf("subscription ended: %w", auth.ErrAccessEnded)
			}
			// Stored before the plan was made: the replay covered it (or
			// deliberately left it out). Cache: no messages have no Seq.
			if m.Seq != 0 && m.Seq <= s.plan.HighWater {
				continue
			}
			if !s.opts.filter.match(m) {
				continue
			}
			if err := fresh(); err != nil {
				return err
			}
			if err := send(toWire(m, s.name(m), s.base)); err != nil {
				return err
			}
		case <-s.live.Recheck():
			if err := fresh(); err != nil {
				return err
			}
		case <-expires:
			if err := recheck(); err != nil {
				return err
			}
		case <-keepalive.C:
			if err := recheck(); err != nil {
				return err
			}
			if err := send(controlEvent(eventKeepalive, s.requested, h.now().Unix())); err != nil {
				return err
			}
		}
	}
}

// encoder frames one event for an HTTP stream format.
type encoder struct {
	contentType string
	encode      func(*wireMessage) []byte
}

// Framing as ntfy v2.38.2 sends it (see the golden run in docs/ntfy-compat.md).
var encoders = map[string]encoder{
	"json": {"application/x-ndjson; charset=utf-8", func(m *wireMessage) []byte {
		return append(mustJSON(m), '\n')
	}},
	"sse": {"text/event-stream; charset=utf-8", func(m *wireMessage) []byte {
		// A clear or a delete is unnamed too, as in ntfy, so a browser's
		// onmessage sees it.
		if m.Event == eventMessage || m.Event == store.EventClear || m.Event == store.EventDelete {
			return fmt.Appendf(nil, "data: %s\n\n", mustJSON(m))
		}
		return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", m.Event, mustJSON(m))
	}},
	"raw": {"text/plain; charset=utf-8", func(m *wireMessage) []byte {
		if m.Event != eventMessage {
			return []byte("\n")
		}
		return []byte(strings.ReplaceAll(m.Message, "\n", " ") + "\n")
	}},
}

func (h *Handler) serveStream(w http.ResponseWriter, r *http.Request, s *subscription, enc encoder) {
	w.Header().Set("Content-Type", enc.contentType)
	w.Header().Set("X-Accel-Buffering", "no") // nginx: do not buffer the stream
	setTruncated(w, s.plan)
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	send := func(m *wireMessage) error {
		_ = rc.SetWriteDeadline(time.Now().Add(writeTimeout)) // unsupported in tests; fine
		if _, err := w.Write(enc.encode(m)); err != nil {
			return err
		}
		return rc.Flush()
	}
	if err := h.run(r.Context(), s, send); err != nil {
		h.log.Debug("subscription ended", "path", logPath(r), "err", err)
	}
}

// setTruncated announces, before the first byte, that the replay left older
// messages out (docs.ntfy.sh/subscribe/api/#replay-limits).
func setTruncated(w http.ResponseWriter, p *store.ReplayPlan) {
	if p.Truncated {
		w.Header().Set("X-Messages-Truncated", "1")
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // wireMessage always marshals
	}
	return b
}

func isWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}
