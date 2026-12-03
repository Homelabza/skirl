// SPDX-License-Identifier: AGPL-3.0-only

// Package hub fans published messages out to live subscribers in memory.
//
// Publishers never wait for subscribers: each subscriber has a bounded
// buffer, and one that falls behind is disconnected (its channel closed,
// Dropped reports true) instead of slowing everyone down.
package hub

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/homelabza/skirl/internal/store"
)

// DefaultBuffer is the per-subscriber queue length used by New(0).
const DefaultBuffer = 256

// Key identifies a topic by name, lowercased (topics compare
// case-insensitively), so an admin can wait on a topic that does not exist
// yet and receive its first message.
type Key struct {
	WorkspaceID int64
	Topic       string
}

// KeyFor builds the key of a topic name.
func KeyFor(workspaceID int64, name string) Key {
	return Key{WorkspaceID: workspaceID, Topic: strings.ToLower(name)}
}

// User identifies one user's event streams (the web app's live updates).
type User struct {
	WorkspaceID int64
	UserID      int64
}

// Event is something one user's streams must hear about besides messages:
// a change of read state, or of the topics they can use. Data is encoded
// by the stream; the hub does not look at it.
type Event struct {
	Name string
	Data any
	// Admins: only admins' streams pass it on; NotAdmins: only the streams
	// of people who are not admins (admins hear the same change as admins);
	// Topic: only the streams of users who may read that topic. The stream
	// applies them (it knows its caller); the hub delivers to every
	// matching user's streams.
	Admins    bool
	NotAdmins bool
	Topic     string
}

// Hub routes messages to the subscribers of a topic, and events to the
// streams of a user. The zero value is not usable; call New.
type Hub struct {
	mu   sync.RWMutex
	subs map[Key]map[*Subscriber]struct{}
	// users: the streams that take a user's events (SubscribeUser).
	users map[User]map[*Subscriber]struct{}
	// held: every stream a signed-in person holds, for EndUser.
	held map[User]map[*Subscriber]struct{}
	// sessions: the streams opened with each browser session (by its id
	// hash), for EndSession and EndSessions.
	sessions map[string]map[*Subscriber]struct{}
	// ended: people deleted while this process runs. Ids are never given
	// twice, so a stream opened for one of them later ends at once.
	ended map[User]struct{}
	// all: every open subscriber, for AccessChanged.
	all    map[*Subscriber]struct{}
	buffer int
	// gen is the access generation: it moves each time access may have
	// been taken away from someone (AccessChanged).
	gen atomic.Int64
	// before runs at the start of every Publish (BeforePublish).
	before func()
}

// New returns a hub whose subscribers queue up to buffer messages
// (DefaultBuffer if buffer <= 0), and as many events.
func New(buffer int) *Hub {
	if buffer <= 0 {
		buffer = DefaultBuffer
	}
	return &Hub{
		subs:     make(map[Key]map[*Subscriber]struct{}),
		users:    make(map[User]map[*Subscriber]struct{}),
		held:     make(map[User]map[*Subscriber]struct{}),
		sessions: make(map[string]map[*Subscriber]struct{}),
		ended:    make(map[User]struct{}),
		all:      make(map[*Subscriber]struct{}),
		buffer:   buffer,
	}
}

// Access (SEC3, AUTHZ4). A stream is allowed when it opens; what it relies
// on (a token, a session, a password, a grant, a topic's visibility, a
// role) can be taken away while it is open, here or by another process
// writing the database. Whoever learns of such a change calls
// AccessChanged: the generation moves, and every subscriber is told to
// check its caller again (Recheck) and is Stale until it has. A stream
// checks Stale before it delivers anything, so nothing reaches it after
// the generation has moved; BeforePublish moves the generation before a
// message published after the change is handed to anyone.

// Generation is the access generation now. Read it before checking a
// caller, and give it to Checked once the check passed.
func (h *Hub) Generation() int64 { return h.gen.Load() }

// AccessChanged says that access may have been taken away from someone: the
// generation moves, and every open subscriber receives on Recheck.
func (h *Hub) AccessChanged() {
	h.gen.Add(1)
	h.mu.RLock()
	defer h.mu.RUnlock()
	for s := range h.all {
		select {
		case s.recheck <- struct{}{}:
		default: // told already, not yet checked
		}
	}
}

// BeforePublish sets what Publish, PublishUser and PublishWorkspace run
// first, before they hand anything to anyone: the API brings the
// generation up to date with the database's access epoch
// (internal/api/streams_access.go). Set it before the hub is used.
func (h *Hub) BeforePublish(f func()) { h.before = f }

// Checked records that the subscriber's caller was found allowed as of
// generation g (read with Generation before the check). A subscriber never
// Checked is Stale as soon as the generation has moved at all.
func (s *Subscriber) Checked(g int64) {
	for {
		cur := s.checked.Load()
		if g <= cur || s.checked.CompareAndSwap(cur, g) {
			return
		}
	}
}

// Stale reports whether access may have changed since the subscriber's
// caller was last Checked: check again before delivering anything.
func (s *Subscriber) Stale() bool { return s.checked.Load() < s.hub.gen.Load() }

// Recheck receives when access may have changed (AccessChanged), so that
// a stream nothing is published to also checks its caller at once.
func (s *Subscriber) Recheck() <-chan struct{} { return s.recheck }

// Subscriber receives the messages published to its topics and, when it
// is a user's event stream, that user's events.
type Subscriber struct {
	hub     *Hub
	keys    []Key
	holder  *User  // the signed-in person whose stream it is; nil: anonymous
	session string // the browser session it was opened with, if any
	c       chan *store.Message
	events  chan Event // nil unless it takes the holder's events (SubscribeUser)
	once    sync.Once
	dropped bool // written under hub.mu before c is closed
	// recheck and checked: access (Checked, Stale, Recheck).
	recheck chan struct{}
	checked atomic.Int64
}

// Subscribe registers an anonymous subscriber for every key. Duplicate
// keys are ignored. The caller must call Close when done.
func (h *Hub) Subscribe(keys ...Key) *Subscriber {
	return h.subscribe(nil, false, keys)
}

// SubscribeAs is Subscribe for a stream held by a signed-in person (an
// ntfy-compatible subscription with their token or password), so EndUser
// can end it. A zero UserID is anonymous, as Subscribe.
func (h *Hub) SubscribeAs(holder User, keys ...Key) *Subscriber {
	if holder.UserID == 0 {
		return h.subscribe(nil, false, keys)
	}
	return h.subscribe(&holder, false, keys)
}

// SubscribeUser registers a stream of user u: it receives the messages of
// keys and every event published to u (or to u's workspace).
func (h *Hub) SubscribeUser(u User, keys ...Key) *Subscriber {
	return h.subscribe(&u, true, keys)
}

// SubscribeSession is SubscribeUser for a stream opened with a browser
// session (its id hash), so that ending the session ends the stream.
func (h *Hub) SubscribeSession(u User, session string, keys ...Key) *Subscriber {
	return h.subscribeIn(&u, session, true, keys)
}

func (h *Hub) subscribe(holder *User, events bool, keys []Key) *Subscriber {
	return h.subscribeIn(holder, "", events, keys)
}

func (h *Hub) subscribeIn(holder *User, session string, events bool, keys []Key) *Subscriber {
	s := &Subscriber{hub: h, holder: holder, session: session, c: make(chan *store.Message, h.buffer), recheck: make(chan struct{}, 1)}
	if events {
		s.events = make(chan Event, h.buffer)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if holder != nil {
		if _, gone := h.ended[*holder]; gone {
			s.once.Do(s.closeChannels) // registered nowhere: ended before it began
			return s
		}
		join(h.held, *holder, s)
		if events {
			join(h.users, *holder, s)
		}
		if session != "" {
			join(h.sessions, session, s)
		}
	}
	h.all[s] = struct{}{}
	h.add(s, keys)
	return s
}

func join[K comparable](m map[K]map[*Subscriber]struct{}, k K, s *Subscriber) {
	set := m[k]
	if set == nil {
		set = make(map[*Subscriber]struct{})
		m[k] = set
	}
	set[s] = struct{}{}
}

func leave[K comparable](m map[K]map[*Subscriber]struct{}, k K, s *Subscriber) {
	delete(m[k], s)
	if len(m[k]) == 0 {
		delete(m, k)
	}
}

// add registers s for keys; h.mu must be held.
func (h *Hub) add(s *Subscriber, keys []Key) {
	seen := make(map[Key]bool, len(keys))
	for _, k := range keys {
		if seen[k] {
			continue
		}
		seen[k] = true
		s.keys = append(s.keys, k)
		set := h.subs[k]
		if set == nil {
			set = make(map[*Subscriber]struct{})
			h.subs[k] = set
		}
		set[s] = struct{}{}
	}
}

// C delivers messages. It is closed by Close, or when the subscriber is
// dropped for falling behind.
func (s *Subscriber) C() <-chan *store.Message { return s.c }

// Dropped reports whether the hub disconnected this subscriber because its
// buffer was full. Only meaningful once C is closed.
func (s *Subscriber) Dropped() bool {
	s.hub.mu.RLock()
	defer s.hub.mu.RUnlock()
	return s.dropped
}

// Events delivers the user's events: nil for a subscriber that is not a
// user's stream. It is closed together with C.
func (s *Subscriber) Events() <-chan Event { return s.events }

// Close unsubscribes and closes C. Safe to call more than once.
func (s *Subscriber) Close() { s.hub.remove(s, false) }

// Publish delivers m to every subscriber of k without blocking. Subscribers
// whose buffer is full are disconnected. BeforePublish's function runs
// first.
func (h *Hub) Publish(k Key, m *store.Message) {
	if h.before != nil {
		h.before()
	}
	var slow []*Subscriber
	h.mu.RLock()
	for s := range h.subs[k] {
		select {
		case s.c <- m:
		default:
			slow = append(slow, s)
		}
	}
	h.mu.RUnlock()
	for _, s := range slow {
		h.remove(s, true)
	}
}

// PublishUser delivers e to every stream of u without blocking; a stream
// whose buffer is full is disconnected. BeforePublish's function runs
// first.
func (h *Hub) PublishUser(u User, e Event) {
	h.publishEvent(e, func(v User) bool { return v == u })
}

// PublishWorkspace delivers e to every user stream of the workspace.
func (h *Hub) PublishWorkspace(workspaceID int64, e Event) {
	h.publishEvent(e, func(v User) bool { return v.WorkspaceID == workspaceID })
}

func (h *Hub) publishEvent(e Event, match func(User) bool) {
	if h.before != nil {
		h.before()
	}
	var slow []*Subscriber
	h.mu.RLock()
	for u, set := range h.users {
		if !match(u) {
			continue
		}
		for s := range set {
			select {
			case s.events <- e:
			default:
				slow = append(slow, s)
			}
		}
	}
	h.mu.RUnlock()
	for _, s := range slow {
		h.remove(s, true)
	}
}

// Subscribers reports how many subscribers k has.
func (h *Hub) Subscribers(k Key) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs[k])
}

// EndTopic ends every stream subscribed to k, as Close would (not as
// dropped): a topic was deleted. A user's event stream that listed k ends
// too; the web app reconnects without it.
func (h *Hub) EndTopic(k Key) {
	h.mu.RLock()
	subs := make([]*Subscriber, 0, len(h.subs[k]))
	for s := range h.subs[k] {
		subs = append(subs, s)
	}
	h.mu.RUnlock()
	for _, s := range subs {
		h.remove(s, false)
	}
}

// EndUser ends every stream u holds, as EndTopic does: u was deleted. Their
// ntfy-compatible subscriptions and their event streams end at once, and
// any they open from now on (a request already past its access check)
// ends as it begins. Only for a deleted person: their id is never given
// to anyone again.
func (h *Hub) EndUser(u User) {
	h.mu.Lock()
	h.ended[u] = struct{}{}
	subs := make([]*Subscriber, 0, len(h.held[u]))
	for s := range h.held[u] {
		subs = append(subs, s)
	}
	h.mu.Unlock()
	for _, s := range subs {
		h.remove(s, false)
	}
}

// EndSession ends every stream opened with this browser session (its id
// hash), as EndTopic does: the session was signed out or ended.
func (h *Hub) EndSession(session string) {
	h.mu.RLock()
	subs := make([]*Subscriber, 0, len(h.sessions[session]))
	for s := range h.sessions[session] {
		subs = append(subs, s)
	}
	h.mu.RUnlock()
	for _, s := range subs {
		h.remove(s, false)
	}
}

// EndSessions ends every stream u opened with a browser session other
// than keep ("" ends them all): Sign out everywhere, a password change.
// Streams opened with a token or a password go on (they are checked at
// every keepalive).
func (h *Hub) EndSessions(u User, keep string) {
	h.endWhere(func(s *Subscriber) bool {
		return s.holder != nil && *s.holder == u && s.session != "" && s.session != keep
	})
}

// EndStreams ends every stream u holds now, whatever opened it: u was
// disabled. Unlike EndUser it does not stop u's streams for good.
func (h *Hub) EndStreams(u User) {
	h.endWhere(func(s *Subscriber) bool { return s.holder != nil && *s.holder == u })
}

func (h *Hub) endWhere(match func(*Subscriber) bool) {
	h.mu.RLock()
	var subs []*Subscriber
	for _, set := range h.held {
		for s := range set {
			if match(s) {
				subs = append(subs, s)
			}
		}
	}
	h.mu.RUnlock()
	for _, s := range subs {
		h.remove(s, false)
	}
}

// remove takes the write lock, so no Publish can be sending on s.c while it
// is closed.
func (h *Hub) remove(s *Subscriber, dropped bool) {
	s.once.Do(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.all, s)
		for _, k := range s.keys {
			delete(h.subs[k], s)
			if len(h.subs[k]) == 0 {
				delete(h.subs, k)
			}
		}
		if s.holder != nil {
			leave(h.held, *s.holder, s)
			if s.events != nil {
				leave(h.users, *s.holder, s)
			}
			if s.session != "" {
				leave(h.sessions, s.session, s)
			}
		}
		s.dropped = dropped
		s.closeChannels()
	})
}

// closeChannels closes C and Events; once, under hub.mu or before s is
// registered.
func (s *Subscriber) closeChannels() {
	if s.events != nil {
		close(s.events)
	}
	close(s.c)
}
