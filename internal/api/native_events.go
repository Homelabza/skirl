// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
)

const eventHello = "hello"

// reconnectAfter is the SSE retry hint: how long a browser waits before
// reconnecting a stream that ended.
const reconnectAfter = 2 * time.Second

// events serves GET /api/v1/events: one Server-Sent Events stream per
// signed-in browser tab, carrying new messages in the caller's subscribed
// topics and their own read-state and topic changes.
//
// The topic set is fixed when the stream opens; a "topics" event tells the
// client to refetch and reconnect. There is no replay: the client refetches
// its lists after every hello but the first. The caller and every topic
// are checked again (as on the ntfy streams) whenever access may have
// changed, by this server or another process (streams_access.go), before
// anything is delivered once it may have, and at every keepalive; the
// stream ends, after a last "topics" event, when the session or a topic's
// access does. It ends at once when its session is signed out or ended
// (hub.EndSession), and when the session locks or reaches its end it is
// checked again that moment (SEC2): an open stream does not keep a locked
// session reading, and does not count as use. A locked session's stream
// ends rather than waits: a lock is for a screen left alone, and new
// messages must not arrive in it; the app asks for the password and
// opens a new stream once it is entered.
func (h *Handler) events(w http.ResponseWriter, r *http.Request, c caller) {
	ctx := r.Context()
	// Read before the checks: access taken away meanwhile leaves the
	// stream Stale, and it checks again before it delivers anything.
	gen := h.hub.Generation()
	topics, err := h.auth.InboxTopics(ctx, c.id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	release, ok := h.limits.AcquireSubscription(c.visitor())
	if !ok {
		writeError(w, h.log, r, errTooManySubscriptions)
		return
	}
	defer release()
	keys := make([]hub.Key, 0, len(topics))
	names := make([]string, 0, len(topics))
	for _, t := range topics {
		keys = append(keys, hub.KeyFor(h.workspaceID, t.Name))
		names = append(names, t.Name)
	}
	sub := h.hub.SubscribeSession(hub.User{WorkspaceID: h.workspaceID, UserID: c.id.UserID()}, c.id.SessionHash, keys...)
	defer sub.Close()
	sub.Checked(gen)

	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
	hdr.Set("Cache-Control", "no-store")
	hdr.Set("X-Accel-Buffering", "no") // nginx: do not buffer the stream
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	write := func(b []byte) error {
		_ = rc.SetWriteDeadline(time.Now().Add(writeTimeout)) // unsupported in tests; fine
		if _, err := w.Write(b); err != nil {
			return err
		}
		return rc.Flush()
	}
	if err := h.runEvents(ctx, sub, c.id, names, write); err != nil && !errors.Is(err, auth.ErrAccessEnded) {
		h.log.Debug("event stream ended", "err", err)
	}
}

func sseEvent(name string, data any) []byte {
	b, err := json.Marshal(data)
	if err != nil {
		panic(err) // every event payload marshals
	}
	return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", name, b)
}

func (h *Handler) runEvents(ctx context.Context, sub *hub.Subscriber, id auth.Identity, names []string, write func([]byte) error) error {
	if err := write(fmt.Appendf(sseEvent(eventHello, struct{}{}), "retry: %d\n\n", reconnectAfter.Milliseconds())); err != nil {
		return err
	}
	keepalive := time.NewTicker(h.keepalive)
	defer keepalive.Stop()
	// due fires when the session would lock or end; it is set again after
	// every check, since use (in another tab) moves the lock.
	var due <-chan time.Time
	var timer *time.Timer
	arm := func() {
		if timer != nil {
			timer.Stop()
		}
		due = nil
		if at := h.sessionDeadline(ctx, id); !at.IsZero() {
			timer = time.NewTimer(max(at.Sub(h.auth.Now()), 0) + 100*time.Millisecond)
			due = timer.C
		}
	}
	arm()
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	recheck := func() error {
		gen := h.hub.Generation()
		fresh, err := h.auth.Recheck(ctx, id, names)
		if err != nil {
			if !errors.Is(err, auth.ErrAccessEnded) && ctx.Err() == nil {
				h.log.Warn("could not re-check an event stream; ending it", "err", err)
			}
			// Say so before ending: the client refetches at once (and
			// finds out whether the session is gone or locked) instead of
			// waiting for its reconnect.
			_ = write(sseEvent(eventTopics, struct{}{}))
			return err
		}
		id = fresh
		sub.Checked(gen)
		arm()
		return nil
	}
	// fresh checks again first if access may have changed since the last
	// check: nothing is delivered on access that was taken away.
	fresh := func() error {
		if sub.Stale() {
			return recheck()
		}
		return nil
	}
	if err := fresh(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-h.streamsDone:
			return nil
		case m, ok := <-sub.C():
			if !ok {
				if sub.Dropped() {
					return errTooSlow
				}
				// Ended by the hub: a topic deleted, the session signed
				// out or ended. The client refetches at once.
				_ = write(sseEvent(eventTopics, struct{}{}))
				return nil
			}
			// A message published with Cache: no is not stored, so it has
			// no read state and no place in the inbox lists.
			if m.Seq == 0 {
				continue
			}
			if err := fresh(); err != nil {
				return err
			}
			// A clear or a delete of a sequence (M6b): the tab marks or
			// drops its messages.
			if ev := m.EventName(); ev != store.EventMessage {
				if err := write(sseEvent(ev, sequenceEventJSON{Topic: m.Topic, SequenceID: m.SequenceID})); err != nil {
					return err
				}
				continue
			}
			if err := write(sseEvent(eventMessage, toInboxJSON(m, false))); err != nil {
				return err
			}
		case e, ok := <-sub.Events():
			if !ok {
				if sub.Dropped() {
					return errTooSlow
				}
				_ = write(sseEvent(eventTopics, struct{}{}))
				return nil // ended: its topic, its person or its session
			}
			if err := fresh(); err != nil {
				return err
			}
			if !h.passes(ctx, id, names, e) {
				continue
			}
			if err := write(sseEvent(e.Name, e.Data)); err != nil {
				return err
			}
		case <-sub.Recheck():
			if err := fresh(); err != nil {
				return err
			}
		case <-due:
			if err := recheck(); err != nil {
				return err
			}
		case <-keepalive.C:
			if err := recheck(); err != nil {
				return err
			}
			if err := write([]byte(": keepalive\n\n")); err != nil {
				return err
			}
		}
	}
}
