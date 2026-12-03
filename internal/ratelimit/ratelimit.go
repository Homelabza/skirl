// SPDX-License-Identifier: AGPL-3.0-only

// Package ratelimit protects the server from abuse: request and topic
// creation buckets, open-subscription counts and the failed-login limit,
// per visitor. A visitor is the signed-in user, or else the client address
// (IPv4 /32, IPv6 /64). These are generous abuse limits, not product limits.
//
// A signed-in person has two request buckets with the same numbers: one
// for the requests that only read and come with their browser session
// (AllowAppRead: the app's pages and the refetching they do on their
// own), and one for everything else they do (AllowRequest: sending, every
// change, tokens, passwords). So the person's own scripts cannot make the
// app refuse its person, nor the app's reads their scripts (RC6).
package ratelimit

import (
	"hash/maphash"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// IdleAfter is how long an unused visitor's state is kept.
const IdleAfter = time.Hour

// Class holds the limits for one kind of visitor. A zero burst or count
// means no limit.
type Class struct {
	RequestBurst  int
	RequestEvery  time.Duration // one request is added back this often
	Subscriptions int
	TopicBurst    int
	TopicEvery    time.Duration
}

// Config is the whole rate-limit configuration.
type Config struct {
	// Disabled turns off every limit except failed logins (--no-rate-limit).
	Disabled      bool
	Anonymous     Class
	Authenticated Class
	// FailedLogins per FailedLoginWindow: once a count of failed sign-ins
	// reaches it, what it counts is refused for the rest of the window.
	// The counts are in signin.go (ReserveToken, ReservePassword); the
	// per-account one slows rather than refuses.
	FailedLogins      int
	FailedLoginWindow time.Duration
	// Exempt addresses skip every limit except failed logins.
	Exempt []netip.Prefix
}

// DefaultConfig: anonymous visitors get ntfy's documented defaults.
func DefaultConfig() Config {
	return Config{
		Anonymous:         Class{RequestBurst: 60, RequestEvery: 5 * time.Second, Subscriptions: 30},
		Authenticated:     Class{RequestBurst: 600, RequestEvery: 500 * time.Millisecond, Subscriptions: 300, TopicBurst: 100, TopicEvery: time.Minute},
		FailedLogins:      10,
		FailedLoginWindow: 10 * time.Minute,
	}
}

// Visitor identifies who a limit applies to.
type Visitor struct {
	UserID int64      // 0: anonymous
	Addr   netip.Addr // the client address
}

func (v Visitor) key() string {
	if v.UserID != 0 {
		return "u" + strconv.FormatInt(v.UserID, 10)
	}
	return "a" + addrKey(v.Addr).String()
}

// Group is the address as the limits count it: the address itself for
// IPv4, its /64 network for IPv6.
func Group(a netip.Addr) netip.Prefix { return addrKey(a) }

// addrKey groups addresses the way ntfy does: IPv4 /32, IPv6 /64.
func addrKey(a netip.Addr) netip.Prefix {
	a = a.Unmap()
	bits := 32
	if a.Is6() {
		bits = 64
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return netip.Prefix{}
	}
	return p
}

type visitorState struct {
	requests *rate.Limiter
	// reads: a signed-in person's session reads (AllowAppRead); nil for
	// an address.
	reads    *rate.Limiter
	topics   *rate.Limiter
	subs     int
	lastSeen time.Time
}

type loginWindow struct {
	start    time.Time
	failures int
}

// nameKey is one user name at one address, for wrong passwords.
type nameKey struct {
	addr netip.Prefix
	name string
}

// SprayFactor: an address with this many times FailedLogins failures in a
// window, across any user names, has its passwords refused too, so it
// cannot try a few passwords on every name there is.
const SprayFactor = 10

// Limiter enforces Config. It is safe for concurrent use.
type Limiter struct {
	mu       sync.Mutex
	cfg      Config
	now      func() time.Time
	visitors map[string]*visitorState
	// Failed sign-ins: every failure per address, wrong passwords per
	// address and user name, and per account (signin.go).
	addrs    map[netip.Prefix]*loginWindow
	names    map[nameKey]*loginWindow
	accounts map[uint32]*account // by accountSlot
	seed     maphash.Seed
	// heard: the stand-ins (standin.go) that presented a right credential.
	heard map[heardKey]time.Time
}

// New returns a Limiter; now defaults to time.Now.
func New(cfg Config, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{cfg: cfg, now: now, visitors: make(map[string]*visitorState),
		addrs: make(map[netip.Prefix]*loginWindow), names: make(map[nameKey]*loginWindow), accounts: make(map[uint32]*account),
		seed: maphash.MakeSeed(), heard: make(map[heardKey]time.Time)}
}

// Config is the limits in force.
func (l *Limiter) Config() Config {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

// SetConfig changes the limits at once (Disabled is kept: it comes from
// --no-rate-limit). Every visitor's request and topic buckets start full
// under the new limits; open subscriptions still count, and failed sign-ins
// still count against the new limit.
func (l *Limiter) SetConfig(cfg Config) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg.Disabled = l.cfg.Disabled
	l.cfg = cfg
	for k, s := range l.visitors {
		c := cfg.Anonymous
		signedIn := strings.HasPrefix(k, "u") // Visitor.key: u<id> signed in, a<prefix> anonymous
		if signedIn {
			c = cfg.Authenticated
		}
		s.requests, s.topics = bucket(c.RequestBurst, c.RequestEvery), bucket(c.TopicBurst, c.TopicEvery)
		if signedIn {
			s.reads = bucket(c.RequestBurst, c.RequestEvery)
		}
	}
}

// ClassOf is the limits that apply to v (anonymous or signed in).
func (l *Limiter) ClassOf(v Visitor) Class { return l.class(v) }

func (l *Limiter) class(v Visitor) Class {
	if v.UserID != 0 {
		return l.cfg.Authenticated
	}
	return l.cfg.Anonymous
}

func (l *Limiter) exempt(v Visitor) bool {
	if l.cfg.Disabled {
		return true
	}
	a := v.Addr.Unmap()
	for _, p := range l.cfg.Exempt {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func bucket(burst int, every time.Duration) *rate.Limiter {
	if burst <= 0 {
		return nil
	}
	limit := rate.Inf
	if every > 0 {
		limit = rate.Every(every)
	}
	return rate.NewLimiter(limit, burst)
}

// state returns the visitor's state; l.mu must be held.
func (l *Limiter) state(v Visitor, now time.Time) *visitorState {
	k := v.key()
	s := l.visitors[k]
	if s == nil {
		c := l.class(v)
		s = &visitorState{requests: bucket(c.RequestBurst, c.RequestEvery), topics: bucket(c.TopicBurst, c.TopicEvery)}
		if v.UserID != 0 {
			s.reads = bucket(c.RequestBurst, c.RequestEvery)
		}
		l.visitors[k] = s
	}
	s.lastSeen = now
	return s
}

// take takes one token from b, or says how long until one is there.
func take(b *rate.Limiter, now time.Time) (bool, time.Duration) {
	if b == nil {
		return true, 0
	}
	r := b.ReserveN(now, 1)
	if !r.OK() {
		return false, time.Minute
	}
	if d := r.DelayFrom(now); d > 0 {
		r.CancelAt(now)
		return false, d
	}
	return true, 0
}

// AllowRequest takes one request from the visitor's bucket.
func (l *Limiter) AllowRequest(v Visitor) (ok bool, retryAfter time.Duration) {
	if l.exempt(v) {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	return take(l.state(v, now).requests, now)
}

// AllowAppRead takes one request from a signed-in person's reads: a
// request that only reads (GET or HEAD) made with their browser session.
// It is a bucket of its own with the signed-in numbers, one per person
// however many browsers, tabs and sessions they have; AllowRequest's
// bucket is not touched. The caller decides what counts (api.native): a
// token or a password never does. Signed out there is no such bucket:
// it is AllowRequest.
func (l *Limiter) AllowAppRead(v Visitor) (ok bool, retryAfter time.Duration) {
	if v.UserID == 0 {
		return l.AllowRequest(v)
	}
	if l.exempt(v) {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	return take(l.state(v, now).reads, now)
}

// AllowTopicCreation takes one topic creation from the visitor's bucket.
func (l *Limiter) AllowTopicCreation(v Visitor) (ok bool, retryAfter time.Duration) {
	if l.exempt(v) {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	return take(l.state(v, now).topics, now)
}

// AcquireSubscription takes one of the visitor's subscription slots. The
// returned release must be called when the subscription ends.
func (l *Limiter) AcquireSubscription(v Visitor) (release func(), ok bool) {
	if l.exempt(v) {
		return func() {}, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	s := l.state(v, now)
	if max := l.class(v).Subscriptions; max > 0 && s.subs >= max {
		return nil, false
	}
	s.subs++
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			s.subs--
			s.lastSeen = l.now()
		})
	}, true
}

// Sweep forgets visitors idle for IdleAfter (with no open subscription),
// failed sign-in windows that have ended, and accounts with nothing left
// to remember.
func (l *Limiter) Sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, s := range l.visitors {
		if s.subs == 0 && now.Sub(s.lastSeen) >= IdleAfter {
			delete(l.visitors, k)
		}
	}
	sweepWindows(l.addrs, now, l.cfg.FailedLoginWindow)
	sweepWindows(l.names, now, l.cfg.FailedLoginWindow)
	l.sweepAccounts(now)
	l.sweepHeard(now)
}

// Len reports how many visitors, and failed sign-in windows and account
// counts, are held (for tests).
func (l *Limiter) Len() (visitors, logins int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.visitors), len(l.addrs) + len(l.names) + len(l.accounts)
}
