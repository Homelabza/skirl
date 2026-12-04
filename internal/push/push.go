// SPDX-License-Identifier: AGPL-3.0-only

// Package push sends web push notifications (RFC 8030, 8291, 8292) to the
// browsers users register, and keeps the delivery log
// (docs/specs/M4.md). Publishing never waits for it: Notify queues the
// message, a dispatcher writes one delivery row per device, and a bounded
// pool of senders works through them.
package push

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"net/url"
	"sync"
	"time"

	webpush "github.com/ergochat/webpush-go/v2"
	"golang.org/x/time/rate"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

const (
	// MaxDevices is how many devices a user may register.
	MaxDevices = 20
	// restartWindow: queued deliveries younger than this are sent after a
	// restart; older ones are given up.
	restartWindow = time.Hour
	// maxTTL caps how long a push service keeps an undelivered push.
	maxTTL = 3 * 24 * time.Hour
	// testTTL is how long a test notification may wait for its device.
	testTTL = time.Hour
)

// Clock is the time source; tests replace it to drive retries.
type Clock interface {
	Now() time.Time
	After(time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Unsafe replaces the endpoint allow-list and the address check, so tests
// can send to a local fake push service. Nothing outside the code sets it:
// no flag, setting or environment variable reaches it in the production
// binary.
type Unsafe struct {
	CheckEndpoint func(*url.URL) error
	CheckAddr     func(netip.Addr) error
	// ReachAt is where Reach tries a push service host instead: host:port
	// over plain TCP, through the same dialer and checks, or "" for the
	// host itself. The browser tests' stand-in for the push services, so
	// Diagnostics contacts nothing outside (RC1 review, item 12).
	ReachAt func(host string) string
}

// Config wires the service. Store, Auth and Keys are required.
type Config struct {
	Store store.Store
	Auth  *auth.Service
	Keys  *webpush.VAPIDKeys
	// PreviousKeys is the pair before Keys while devices are still on it
	// (LoadPreviousKeys; nil for none).
	PreviousKeys *webpush.VAPIDKeys
	WorkspaceID  int64
	Log          *slog.Logger
	Clock        Clock
	// DevicesChanged is told the user whose device turned failing, so their
	// open tabs can refresh.
	DevicesChanged func(userID int64)
	// DeliveriesChanged is told the user whose deliveries changed: queued,
	// sent, failed or received (docs/specs/T1a.md, section 3).
	DeliveriesChanged func(userID int64)
	// AccessGeneration moves whenever access may have been taken away
	// (hub.Hub.Generation; SEC3, AUTHZ4). A push that waited for a slot
	// after it was planned checks its person may still read the topic
	// when it moved. Nil: only retries and resumed pushes check again.
	AccessGeneration func() int64
	// ImagePath is where a notification's picture (a message's stored
	// image) is served until the given time, without credentials: the
	// browser fetches it itself (SEC3 AUTHZ7, api.Handler.SignedFilePath).
	// nil: the file's own path, which only topics anyone may read serve
	// without a password or token.
	ImagePath func(a *store.Attachment, until time.Time) string
	Unsafe    *Unsafe
	// Workers and PerHost bound concurrent sends: in all, and to one push
	// service host (defaults 8 and 2).
	Workers int
	PerHost int
}

// Service sends pushes. Its methods are safe on a nil *Service (push off).
type Service struct {
	cfg     Config
	log     *slog.Logger
	clock   Clock
	client  httpDoer
	checkEP func(string) (*url.URL, error)
	// checkAddr is what the client's dialer allows; Reach uses it too.
	checkAddr func(netip.Addr) error
	// reachAt: Unsafe.ReachAt, nil in a release build.
	reachAt func(string) string

	// The current key pair and the one before it (rotate.go), and the
	// VAPID tokens signed with them (vapid.go).
	keyMu     sync.RWMutex
	cur, prev *webpush.VAPIDKeys
	vapid     *vapidTokens

	global chan struct{}
	hostMu sync.Mutex
	hosts  map[string]chan struct{}

	mu      sync.Mutex
	pending []job
	wake    chan struct{}

	warnMu  sync.Mutex
	warned  map[int64]time.Time
	testsMu sync.Mutex
	tests   map[int64]*rate.Limiter

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// busy counts messages not yet planned and deliveries whose first
	// attempt has not finished: what Drain waits for.
	busyMu sync.Mutex
	busy   int

	// book is what each device was pushed of the repeats groups lately
	// (groups.go).
	book groupBook
}

func (s *Service) addBusy(n int) {
	s.busyMu.Lock()
	s.busy += n
	s.busyMu.Unlock()
}

func (s *Service) idle() bool {
	s.busyMu.Lock()
	defer s.busyMu.Unlock()
	return s.busy == 0
}

// Drain waits until every message notified so far has its delivery rows
// and each delivery has had its first attempt, or until ctx is done
// (docs/specs/R1.md, section 3: on shutdown, queued pushes get the rest of
// the drain time). A delivery waiting to retry does not hold it up: it is
// stored as queued and resumed at the next start. Stop follows.
func (s *Service) Drain(ctx context.Context) error {
	if s == nil {
		return nil
	}
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	for !s.idle() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

type job struct {
	m     *store.Message
	topic store.Topic
}

// New returns a service; Start begins sending.
func New(cfg Config) *Service {
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.Clock == nil {
		cfg.Clock = realClock{}
	}
	if cfg.Workers <= 0 {
		cfg.Workers = 8
	}
	if cfg.PerHost <= 0 {
		cfg.PerHost = 2
	}
	if cfg.Unsafe == nil {
		cfg.Unsafe = buildUnsafe() // nil except in an e2epush test build
	}
	s := &Service{
		cfg: cfg, log: cfg.Log, clock: cfg.Clock,
		global: make(chan struct{}, cfg.Workers),
		hosts:  map[string]chan struct{}{},
		wake:   make(chan struct{}, 1),
		warned: map[int64]time.Time{},
		cur:    cfg.Keys, prev: cfg.PreviousKeys, vapid: newVAPIDTokens(),
		tests: map[int64]*rate.Limiter{},
	}
	checkAddr := blockedAddr
	s.checkEP = CheckEndpoint
	if u := cfg.Unsafe; u != nil {
		if u.CheckAddr != nil {
			checkAddr = u.CheckAddr
		}
		s.reachAt = u.ReachAt
		if u.CheckEndpoint != nil {
			s.checkEP = func(raw string) (*url.URL, error) {
				ep, err := url.Parse(raw)
				if err != nil {
					return nil, &EndpointError{"push endpoint is not a URL"}
				}
				return ep, u.CheckEndpoint(ep)
			}
		}
	}
	s.client, s.checkAddr = newClient(checkAddr), checkAddr
	s.ctx, s.cancel = context.WithCancel(context.Background())
	return s
}

// PublicKey is the VAPID public key browsers subscribe with (base64url).
func (s *Service) PublicKey() string {
	s.keyMu.RLock()
	defer s.keyMu.RUnlock()
	return s.cur.PublicKeyString()
}

// CheckEndpoint validates a subscription endpoint as this service would
// send to it.
func (s *Service) CheckEndpoint(raw string) error {
	_, err := s.checkEP(raw)
	return err
}

// Start sends what a restart left queued (younger than 10 minutes; older
// rows fail with "server restarted") and begins taking messages.
func (s *Service) Start() error {
	if s == nil {
		return nil
	}
	ctx := s.ctx
	cutoff := s.clock.Now().Add(-restartWindow).Unix()
	if n, err := s.cfg.Store.FailQueuedBefore(ctx, cutoff, ReasonRestarted); err != nil {
		return err
	} else if n > 0 {
		s.log.Info("gave up on pushes queued before the restart", "count", n)
	}
	pending, err := s.cfg.Store.PendingDeliveries(ctx, cutoff)
	if err != nil {
		return err
	}
	// What the open repeats groups were pushed, and owe (groups_trail.go).
	s.restoreGroups(ctx, pending, s.clock.Now())
	for _, p := range pending {
		s.resume(ctx, p)
	}
	s.wg.Go(s.dispatch)
	return nil
}

// Stop ends sending: retries waiting stay queued for the next start.
func (s *Service) Stop() {
	if s == nil {
		return
	}
	s.cancel()
	s.wg.Wait()
}

// Notify queues a stored message for push. It never blocks; messages that
// were not stored (Cache: no) are not pushed, as there would be nothing to
// open.
func (s *Service) Notify(m *store.Message, topic store.Topic) {
	if s == nil || m.Seq == 0 {
		return
	}
	s.addBusy(1)
	s.mu.Lock()
	s.pending = append(s.pending, job{m: m, topic: topic})
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) dispatch() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		}
		for {
			s.mu.Lock()
			if len(s.pending) == 0 {
				s.mu.Unlock()
				break
			}
			j := s.pending[0]
			s.pending = s.pending[1:]
			s.mu.Unlock()
			if err := s.plan(s.ctx, j); err != nil && s.ctx.Err() == nil {
				s.log.Error("could not plan pushes for a message", "message", j.m.ID, "err", err)
			}
			s.addBusy(-1) // its deliveries, if any, are counted by now
		}
	}
}

// plan writes one delivery row per device of every subscriber who may read
// the topic now (queued, or skipped with a reason), then hands the queued
// ones to the senders. A repeat of a group goes to a device already
// alerted for it as a quiet update or not at all (groups.go).
func (s *Service) plan(ctx context.Context, j job) error {
	gen := s.generation() // before access is read: a change meanwhile is seen
	targets, err := s.cfg.Store.PushTargets(ctx, s.cfg.WorkspaceID, j.topic.ID)
	if err != nil {
		return err
	}
	clock := s.clock.Now()
	now := clock.Unix()
	var rows []*store.Delivery
	var due []*dueDevice
	for _, t := range targets {
		if !mayRead(t, j.topic) {
			continue
		}
		for _, d := range t.Devices {
			// Its session ended and the row waits for the pruner: nothing
			// goes to it (DEV1).
			if d.SessionEnded(now) {
				continue
			}
			status, reason := decide(t, d, j.m.Priority, now)
			row := &store.Delivery{MessageSeq: j.m.Seq, DeviceID: d.ID, Status: status, Reason: reason, CreatedAt: now}
			if status == store.DeliveryQueued {
				due = append(due, &dueDevice{row: row, device: d, user: t.User})
			}
			rows = append(rows, row)
		}
	}
	s.planRepeats(ctx, j, due, clock)
	var tasks []*task
	for _, p := range due {
		if p.row.Status != store.DeliveryQueued {
			continue // a repeat on a device already alerted, not pushed now
		}
		tk := &task{device: p.device, user: p.user, message: j.m, topic: &j.topic, token: newToken(), delivery: p.row, gen: gen, group: p.group}
		p.row.ReceiptHash = HashToken(tk.token)
		tasks = append(tasks, tk)
	}
	err = s.cfg.Store.CreateDeliveries(ctx, rows)
	s.storedRepeats(j, due, err)
	if errors.Is(err, store.ErrNotFound) {
		// Deleted before its pushes were planned (a sender that deletes at
		// once): nothing to send, and nothing failed.
		s.log.Debug("no pushes for a message deleted at once", "message", j.m.ID)
		return nil
	} else if err != nil {
		return err
	}
	for _, t := range targets {
		if len(t.Devices) > 0 && mayRead(t, j.topic) {
			s.changed(t.User.ID)
		}
	}
	inboxes := map[int64]inbox{}
	for _, tk := range tasks {
		if tk.delivery.ID == 0 {
			continue // its device was removed meanwhile
		}
		in, ok := inboxes[tk.user.ID]
		if !ok {
			in = s.inbox(ctx, tk.user)
			inboxes[tk.user.ID] = in
		}
		tk.unread, tk.withdrawn = in.unread, in.withdrawn
		s.start(tk)
	}
	return nil
}

// Reach is who a message published to a topic now goes to, as plan
// would choose, without sending (RC1, item 2). Subscribed counts the
// devices subscribed: every device of everyone who has the topic in their
// inbox and may read it, each of which gets a line in the delivery log for
// every message (sent, or skipped with why). Notified[p-1] counts those a
// message of priority p would be pushed to now: a mute, a person's
// minimum priority or quiet hours, a failing device or a disabled person
// leaves a device out.
type Reach struct {
	Subscribed int
	Notified   [5]int
}

// DevicesReached is the topic's Reach now.
func (s *Service) DevicesReached(ctx context.Context, topic store.Topic) (Reach, error) {
	var r Reach
	targets, err := s.cfg.Store.PushTargets(ctx, s.cfg.WorkspaceID, topic.ID)
	if err != nil {
		return r, err
	}
	now := s.clock.Now().Unix()
	for _, t := range targets {
		if !mayRead(t, topic) {
			continue
		}
		for _, d := range t.Devices {
			// As plan: a device whose session ended gets no line at all.
			if d.SessionEnded(now) {
				continue
			}
			r.Subscribed++
			for p := 1; p <= 5; p++ {
				if status, _ := decide(t, d, p, now); status == store.DeliveryQueued {
					r.Notified[p-1]++
				}
			}
		}
	}
	return r, nil
}

// resume sends a delivery a restart left queued, with a new receipt token
// (only its hash was stored). Access may have changed while the server was
// down: recheck has run checks its person may still read the topic before
// the first attempt.
func (s *Service) resume(ctx context.Context, p store.PendingDelivery) {
	if p.Device.SessionEnded(s.clock.Now().Unix()) {
		return // its session ended meanwhile; the device goes with it
	}
	u, err := s.cfg.Store.UserByID(ctx, s.cfg.WorkspaceID, p.Device.UserID)
	if err != nil {
		return
	}
	tk := &task{device: p.Device, user: u, message: p.Message, token: newToken(), delivery: &p.Delivery, group: s.resumedGroup(p)}
	if p.Message != nil {
		t, err := s.cfg.Store.TopicByName(ctx, s.cfg.WorkspaceID, p.Message.Topic)
		if err != nil {
			return
		}
		tk.topic = &t
	}
	if err := s.cfg.Store.SetReceiptHash(ctx, p.ID, HashToken(tk.token)); err != nil {
		s.log.Warn("could not resume a push", "delivery", p.ID, "err", err)
		return
	}
	in := s.inbox(ctx, u)
	tk.unread, tk.withdrawn = in.unread, in.withdrawn
	tk.recheck, tk.gen = true, s.generation()
	s.start(tk)
}

// generation is the access generation now (0 without one).
func (s *Service) generation() int64 {
	if s.cfg.AccessGeneration == nil {
		return 0
	}
	return s.cfg.AccessGeneration()
}

// AllowTest reports whether the user may send another test notification:
// 6 a minute.
func (s *Service) AllowTest(userID int64) (bool, time.Duration) {
	s.testsMu.Lock()
	l := s.tests[userID]
	if l == nil {
		l = rate.NewLimiter(rate.Every(10*time.Second), 6)
		s.tests[userID] = l
	}
	s.testsMu.Unlock()
	now := s.clock.Now()
	r := l.ReserveN(now, 1)
	if d := r.DelayFrom(now); d > 0 {
		r.CancelAt(now)
		return false, d
	}
	return true, 0
}

// Test sends a test notification to one device and returns its delivery
// row once the push service has answered (or the first attempt failed).
func (s *Service) Test(ctx context.Context, u store.User, d store.Device) (store.Delivery, error) {
	d, err := s.cfg.Store.DeviceByID(ctx, s.cfg.WorkspaceID, u.ID, d.ID) // its state now
	if err != nil {
		return store.Delivery{}, err
	}
	now := s.clock.Now().Unix()
	row := &store.Delivery{DeviceID: d.ID, Status: store.DeliveryQueued, CreatedAt: now}
	var tk *task
	if d.State == store.DeviceFailing {
		row.Status, row.Reason = store.DeliverySkipped, ReasonDeviceFailing
	} else {
		tk = &task{device: d, user: u, token: newToken(), delivery: row, first: make(chan struct{})}
		row.ReceiptHash = HashToken(tk.token)
	}
	if err := s.cfg.Store.CreateDeliveries(ctx, []*store.Delivery{row}); err != nil {
		return store.Delivery{}, err
	}
	if row.ID == 0 {
		return store.Delivery{}, store.ErrNotFound // the device was removed meanwhile
	}
	if tk != nil {
		in := s.inbox(ctx, u)
		tk.unread, tk.withdrawn = in.unread, in.withdrawn
		first := tk.first
		s.start(tk)
		select {
		case <-first:
		case <-ctx.Done():
		case <-time.After(sendTimeout + 2*time.Second):
		}
	}
	return s.cfg.Store.DeliveryByID(ctx, row.ID)
}

// Receipt records that a device showed a notification, and the build of
// its service worker if the receipt names one (worker.go; "" or anything
// that is not a build keeps the one recorded). Unknown or malformed tokens
// are ignored, so the answer is the same either way.
func (s *Service) Receipt(ctx context.Context, token, build string) error {
	if s == nil || !validToken(token) {
		return nil
	}
	userID, err := s.cfg.Store.ReceiveDelivery(ctx, HashToken(token), s.clock.Now().Unix(), workerBuild(build))
	if err == nil && userID != 0 {
		s.changed(userID)
	}
	return err
}

// Awaited says whether Skirl still waits to hear on the delivery a receipt
// token was made for: its receipt (report false: the delivery is queued,
// sent or failed, not received), or a first report of a failed step
// (report true: none is kept on it yet). A malformed or unknown token, a
// receipt sent again and a second report are not awaited. It only reads.
func (s *Service) Awaited(ctx context.Context, token string, report bool) bool {
	if s == nil || !validToken(token) {
		return false
	}
	receipt, first, err := s.cfg.Store.AwaitedReceipt(ctx, HashToken(token))
	if err != nil {
		return false
	}
	if report {
		return first
	}
	return receipt
}

// HandlerStep reports a step of the worker's push handler that a report
// may name (HandlerFailed keeps no other).
func HandlerStep(step string) bool { return handlerSteps[step] }

// changed tells the open pages that a user's deliveries (and with them
// their devices' state) changed.
func (s *Service) changed(userID int64) {
	if s.cfg.DeliveriesChanged != nil {
		s.cfg.DeliveriesChanged(userID)
	}
}

// errStopped: the service is shutting down.
var errStopped = errors.New("push: stopped")
