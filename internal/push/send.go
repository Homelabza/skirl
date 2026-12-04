// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	webpush "github.com/ergochat/webpush-go/v2"

	"github.com/homelabza/skirl/internal/attach"
	"github.com/homelabza/skirl/internal/emoji"
	"github.com/homelabza/skirl/internal/store"
)

// retryDelays: after a 429, a 5xx, Microsoft's 406 or a network error, try
// again after these (or the push service's Retry-After, up to
// maxRetryAfter), then give up.
// The push service would keep the push for hours, so a notification is not
// given up after a few minutes of an outage (a home server's connection
// going down for five minutes, a push service's bad quarter of an hour):
// about 43 minutes in all, inside restartWindow (SEC3 E3).
var retryDelays = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute}

const (
	maxRetryAfter = 5 * time.Minute
	warnEvery     = time.Hour
)

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// task is one delivery on its way to a push service.
type task struct {
	delivery  *store.Delivery
	device    store.Device
	user      store.User
	message   *store.Message // nil for a test notification and a withdrawal
	topic     *store.Topic   // nil for a test notification and a withdrawal
	token     string
	unread    int
	recheck   bool          // check access before the first attempt (a resumed delivery)
	gen       int64         // the access generation when access was last decided (Config.AccessGeneration)
	first     chan struct{} // closed after the first attempt, for Test
	firstOnce sync.Once
	settled   func() // the first attempt is over (Drain); set by start
	// withdrawn is what the push names as deleted or cleared lately. A task
	// with withdraw set is a withdrawal: a push that shows nothing, with no
	// delivery row, sent by runWithdrawal (withdraw.go).
	withdrawn []Withdrawn
	withdraw  []Withdrawn
	// move: the device is on the previous push key, and the push asks it
	// to move to the current one (rotate.go).
	move bool
	// answer is what the push service said when it last refused this push
	// (AnswerText), kept with the delivery when it fails (T6).
	answer string
	// group: the push is of a message in a repeats group (groups.go), an
	// alert or an update. gaveUp: it ended failed.
	group  *groupPush
	gaveUp bool
}

// outcome of one attempt.
type outcome int

const (
	done   outcome = iota // the row says what happened
	retry                 // try again later
	failed                // give up, reason set
)

func (s *Service) start(t *task) {
	s.addBusy(1) // until the first attempt is over
	var once sync.Once
	t.settled = func() { once.Do(func() { s.addBusy(-1) }) }
	if t.withdraw != nil {
		s.wg.Go(func() { s.runWithdrawal(t) })
		return
	}
	s.wg.Go(func() { s.run(t) })
}

func (s *Service) firstDone(t *task) {
	if t.first != nil {
		t.firstOnce.Do(func() { close(t.first) })
	}
}

// run sends one delivery, with retries, until it is settled or the service
// stops (a waiting retry then stays queued for the next start).
//
// The first attempt is over (firstDone for Test, settled for Drain) only
// once its outcome is in the store: Test returns the row it then reads, so
// a push the service refused must already say "failed" there, not "queued".
// Every return below signals through the defers, after its write; a retry
// signals before it waits.
func (s *Service) run(t *task) {
	defer s.firstDone(t)
	defer t.settled()
	defer s.changed(t.user.ID) // after the outcome's write: the pages read it
	defer s.groupSettled(t)
	ctx := s.ctx
	for {
		if (t.recheck || t.delivery.Attempts > 0) && t.topic != nil && !s.stillAllowed(ctx, t) {
			t.gaveUp = true
			if err := s.cfg.Store.DeliveryFailed(ctx, t.delivery.ID, t.delivery.Attempts, ReasonNoAccess); err != nil && ctx.Err() == nil {
				s.log.Warn("could not record a push", "delivery", t.delivery.ID, "err", err)
			}
			return
		}
		res, wait, reason := s.attempt(ctx, t)
		if ctx.Err() != nil {
			return // stopping: a delivery still queued is resumed at the next start
		}
		switch res {
		case done:
			return
		case failed:
			s.failed(ctx, t, t.delivery.Attempts, reason)
			return
		}
		// retry
		n := t.delivery.Attempts
		if n > len(retryDelays) {
			s.failed(ctx, t, n, reason)
			return
		}
		if err := s.cfg.Store.DeliveryAttempted(ctx, t.delivery.ID, n); err != nil && ctx.Err() == nil {
			s.log.Warn("could not record a push attempt", "delivery", t.delivery.ID, "err", err)
		}
		s.firstDone(t)
		t.settled()
		s.changed(t.user.ID)
		if wait <= 0 {
			wait = retryDelays[n-1]
		}
		select {
		case <-ctx.Done():
			return
		case <-s.clock.After(wait):
		}
	}
}

// failed records a delivery Skirl gave up on, and on the device's history
// a failure that says something about the device (CountsAgainstDevice), so
// that it asks for a fresh confirmation until its next one. The line is
// written last: what it stands on is in place once it says failed.
func (s *Service) failed(ctx context.Context, t *task, attempts int, reason string) {
	t.gaveUp = true
	// What the push service said, before the line says failed: a page that
	// reads it then shows why (T6).
	if t.answer != "" {
		if err := s.cfg.Store.DeliveryAnswer(ctx, t.delivery.ID, t.answer); err != nil && ctx.Err() == nil {
			s.log.Warn("could not record a push service's answer", "delivery", t.delivery.ID, "err", err)
		}
	}
	// And the device's record, so a page that reads the line failed reads
	// the device asking for a test with it (gone wrote its state already).
	if CountsAgainstDevice(reason) {
		if err := s.cfg.Store.DeviceFailed(ctx, t.device.ID, s.clock.Now().Unix(), reason); err != nil && ctx.Err() == nil {
			s.log.Warn("could not record a failure on a device", "device", t.device.ID, "err", err)
		}
	}
	if err := s.cfg.Store.DeliveryFailed(ctx, t.delivery.ID, attempts, reason); err != nil && ctx.Err() == nil {
		s.log.Warn("could not record a push", "delivery", t.delivery.ID, "err", err)
	}
}

// stillAllowed checks, before a retry or a resumed delivery, that the user
// may still read the topic: removing a grant stops pushes at once. A first
// attempt does not need it (plan checked a moment before); a deleted
// person, device, message or topic stops every attempt (see attempt).
func (s *Service) stillAllowed(ctx context.Context, t *task) bool {
	u, err := s.cfg.Store.UserByID(ctx, s.cfg.WorkspaceID, t.user.ID)
	if err != nil || !u.Active() {
		return false
	}
	topic, grant, err := s.cfg.Store.TopicForUser(ctx, s.cfg.WorkspaceID, t.topic.Name, u.ID)
	if err != nil {
		return false
	}
	return mayRead(store.PushTarget{User: u, Grant: grant}, topic)
}

// accessMoved reports whether the access generation moved since t's access
// was last decided, and records the new one (read before the check that
// follows, so a change during it is not missed).
func (s *Service) accessMoved(t *task) bool {
	g := s.generation()
	if g == t.gen {
		return false
	}
	t.gen = g
	return true
}

// acquire takes a slot for the host, then one of the global ones, so a
// delivery waiting for a busy host never holds a slot others could use.
func (s *Service) acquire(ctx context.Context, host string) (func(), error) {
	s.hostMu.Lock()
	sem := s.hosts[host]
	if sem == nil {
		sem = make(chan struct{}, s.cfg.PerHost)
		s.hosts[host] = sem
	}
	s.hostMu.Unlock()
	select {
	case sem <- struct{}{}:
	case <-ctx.Done():
		return nil, errStopped
	}
	select {
	case s.global <- struct{}{}:
	case <-ctx.Done():
		<-sem
		return nil, errStopped
	}
	return func() { <-s.global; <-sem }, nil
}

// attempt sends once and records what happened. For a retry it returns how
// long the push service asked to wait (0: use the schedule).
func (s *Service) attempt(ctx context.Context, t *task) (outcome, time.Duration, string) {
	ep, err := s.checkEP(t.device.Endpoint)
	if err != nil {
		return failed, 0, ReasonEndpointNotAllowed
	}
	keys, err := CheckKeys(t.device.P256dh, t.device.Auth)
	if err != nil {
		return failed, 0, ReasonKeysInvalid
	}
	// Signed with the key its subscription was made with; a device still
	// on the previous one is asked to move (rotate.go).
	vapid, move := s.keysFor(t.device)
	if vapid == nil {
		s.gone(ctx, t, ReasonOldKey)
		return failed, 0, ReasonOldKey
	}
	t.move = move
	plain, err := s.payload(t)
	if err != nil {
		return failed, 0, ReasonTooLarge
	}
	release, err := s.acquire(ctx, ep.Host)
	if err != nil {
		return retry, 0, ReasonNetwork
	}
	defer release()
	// The delivery row goes with its device (and so with its person), its
	// message and its topic. Once it is gone nothing is sent: not a retry,
	// not a first attempt that waited for a slot. Delivery ids are never
	// given twice, so a gone row is never mistaken for another.
	if _, err := s.cfg.Store.DeliveryByID(ctx, t.delivery.ID); errors.Is(err, store.ErrNotFound) {
		s.log.Debug("push not sent: its device, message or topic was deleted", "delivery", t.delivery.ID)
		return done, 0, ""
	}
	// Access may have been taken away while this waited for a slot, by
	// this server or another process (SEC3, AUTHZ4): when anything changed
	// since it was decided, check again before sending.
	if t.topic != nil && t.withdraw == nil && s.accessMoved(t) && !s.stillAllowed(ctx, t) {
		return failed, 0, ReasonNoAccess
	}
	t.delivery.Attempts++
	now := s.clock.Now()
	ans, err := s.post(ctx, t, ep, keys, vapid, plain, s.ttl(t, now), urgency(t))
	if err != nil {
		if ctx.Err() != nil {
			return retry, 0, ReasonNetwork
		}
		// The error text can carry the endpoint; log only its kind.
		s.log.Debug("push send failed", "delivery", t.delivery.ID, "host", ep.Hostname(), "err", errKind(err))
		return retry, 0, ReasonNetwork
	}
	t.answer = ""
	if ans.code >= 300 {
		t.answer = AnswerText(ans.body, ep.String())
	}
	return s.result(ctx, t, ep, ans, len(plain), now)
}

// pushAnswer is a push service's answer: its status, its headers and the
// head of its body (the body itself is read and closed by post).
type pushAnswer struct {
	code   int
	header http.Header
	body   []byte
}

// post sends one push and reads the head of the answer, which says why a
// push was refused; it is never logged (it can name the subscription). A
// 400 that names the Urgency header is sent again at once, once, without
// one, which every push service reads as normal (RFC 8030, 5.3): a value
// a service refuses never costs the notification (T6: FCM refuses
// "very-low", which RFC 8030 and Apple allow).
func (s *Service) post(ctx context.Context, t *task, ep *url.URL, keys webpush.Keys, vapid *webpush.VAPIDKeys, plain []byte, ttl int, u webpush.Urgency) (pushAnswer, error) {
	topic := ""
	if t.group != nil && t.group.update {
		topic = updateTopic(t.device, t.group.seq)
	}
	for {
		resp, err := s.send(ctx, ep, keys, vapid, t.device.Origin, plain, ttl, u, topic)
		if err != nil {
			return pushAnswer{}, err
		}
		head, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		ans := pushAnswer{code: resp.StatusCode, header: resp.Header, body: head}
		if ans.code != http.StatusBadRequest || u == "" || !namesUrgency(head) {
			return ans, nil
		}
		if s.shouldWarn(t.device.ID, s.clock.Now()) {
			s.log.Warn("the push service refused the Urgency header; the push was sent again without it",
				"urgency", string(u), "device", t.device.ID, "host", ep.Hostname())
		}
		u = ""
	}
}

// result handles the push service's answer (docs/specs/M4.md, section 4).
func (s *Service) result(ctx context.Context, t *task, ep *url.URL, ans pushAnswer, size int, now time.Time) (outcome, time.Duration, string) {
	code, body := ans.code, ans.body
	refused := ReasonRefused + ": " + strconv.Itoa(code)
	if (code == http.StatusBadRequest || code == http.StatusUnauthorized || code == http.StatusForbidden) && keyMismatch(body) {
		// The subscription was made with another push key than the one
		// this push was signed with: no push signed by this server will
		// ever be taken for it, so it is skipped from now on instead of
		// failing with every message (SEC3 E3), until the browser makes a
		// new subscription (opening Skirl there does).
		s.gone(ctx, t, ReasonOldKey)
		return failed, 0, ReasonOldKey
	}
	switch {
	case code == http.StatusOK || code == http.StatusCreated || code == http.StatusAccepted || code == http.StatusNoContent:
		if t.withdraw != nil {
			return done, 0, "" // no row, and no receipt to wait for
		}
		if err := s.cfg.Store.DeliverySent(ctx, t.delivery, now.Unix()); err != nil && !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
			s.log.Warn("could not record a push", "delivery", t.delivery.ID, "err", err)
		}
		return done, 0, ""
	case code == http.StatusNotFound || code == http.StatusGone:
		s.gone(ctx, t, ReasonGone)
		return failed, 0, refused
	case code == http.StatusRequestEntityTooLarge:
		// Fit keeps every payload in one record, so this is a bug here.
		s.log.Error("push service says the push is too large", "delivery", t.delivery.ID, "host", ep.Hostname(),
			"plaintext_bytes", size, "record_bytes", webpush.MaxRecordSize)
		return failed, 0, refused
	case busy(code):
		return retry, retryAfter(ans.header.Get("Retry-After"), now), refused
	case code == http.StatusBadRequest || code == http.StatusUnauthorized || code == http.StatusForbidden:
		// Usually the VAPID key or subject (an iPhone checks the subject).
		if s.shouldWarn(t.device.ID, now) {
			s.log.Warn("push service refused a push", "status", code, "device", t.device.ID, "host", ep.Hostname(), "origin", t.device.Origin)
		}
		return failed, 0, refused
	}
	return failed, 0, refused
}

// busy reports an answer that means "not now": 429 Too Many Requests and
// every 5xx (RFC 8030, 8.4), and 406 Not Acceptable, which Microsoft's push
// service (WNS: Edge on a computer) answers, with Retry-After, to a sender
// over its throttle limit ("The cloud service exceeded its throttle
// limit. Please send your request after the Retry-After header value",
// https://learn.microsoft.com/en-us/windows/apps/develop/notifications/push-notifications/push-request-response-headers).
//
// 406 is busy from every push service, not only from *.notify.windows.com:
// a failed delivery keeps only the answer's number ("push service refused:
// 406"), and FailureKind, which tells Diagnostics and the delivery log
// where it failed, reads that alone, so a rule by host would retry a 406
// and then call it refused, or the other way round. RFC 8030 does not
// define 406, and Google's, Mozilla's and Apple's services document none
// (Skirl's requests send no Accept header for one to be about), so the
// only meaning a push service gives it is Microsoft's. Were another to
// answer it for good, the cost is the retries a 5xx costs: five more
// tries over about 45 minutes.
func busy(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusNotAcceptable || code >= 500
}

// gone marks the device a push was sent to failing, with why: its
// registration is gone, or was made with a key this server does not have.
// A device that has a new subscription since (it moved while this push
// was on its way) is not marked: the store checks it in the same
// statement, so a move a moment before is never overwritten. Nothing about
// the refused subscription undoes it (store.DeviceGone).
func (s *Service) gone(ctx context.Context, t *task, reason string) {
	marked, err := s.cfg.Store.DeviceGone(ctx, t.device.ID, t.device.Endpoint, reason)
	if err != nil && ctx.Err() == nil {
		s.log.Warn("could not mark a device failing", "device", t.device.ID, "err", err)
	}
	if marked && s.cfg.DevicesChanged != nil {
		s.cfg.DevicesChanged(t.user.ID)
	}
}

// keyMismatch reports a push service's refusal because the subscription
// was made with another push key: FCM's "the key in the authorization
// header does not correspond to the sender ID used to subscribe this
// user", Apple's VapidPkHashMismatch, Mozilla's errno 109.
func keyMismatch(body []byte) bool {
	b := strings.ToLower(string(body))
	return strings.Contains(b, "does not correspond to the sender") || strings.Contains(b, "vapidpkhashmismatch") ||
		strings.Contains(strings.ReplaceAll(b, " ", ""), `"errno":109`)
}

// shouldWarn: at most one warning per device per hour.
func (s *Service) shouldWarn(deviceID int64, now time.Time) bool {
	s.warnMu.Lock()
	defer s.warnMu.Unlock()
	if last, ok := s.warned[deviceID]; ok && now.Sub(last) < warnEvery {
		return false
	}
	s.warned[deviceID] = now
	return true
}

// retryAfter reads Retry-After (seconds or an HTTP date), capped.
func retryAfter(v string, now time.Time) time.Duration {
	if v == "" {
		return 0
	}
	var d time.Duration
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		d = time.Duration(n) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(now)
	}
	if d <= 0 {
		return 0
	}
	return min(d, maxRetryAfter)
}

// ttl: seconds until the message expires, at most three days, and at
// least one: Apple refuses a TTL that is not a positive number ("BadTtl",
// T6), and a push that may wait not at all is lost on a device asleep.
func (s *Service) ttl(t *task, now time.Time) int {
	if t.message == nil {
		return int(testTTL / time.Second)
	}
	left := time.Duration(t.message.Expires-now.Unix()) * time.Second
	if t.group != nil && t.group.update {
		left = min(left, updateTTL) // a group's count is old news after its longest life
	}
	return int(max(time.Second, min(left, maxTTL)) / time.Second)
}

// urgency from the priority: 5 and 4 high, 3 normal, 2 and 1 low.
//
// Never "very-low" (T6): RFC 8030 (5.3) and Apple allow it, but Chrome's
// push service (FCM) refuses it with 400 "invalid urgency header defined.
// Valid options are: high, normal and low." (the owner's server on
// 1.0.0-test.13; https://zenn.dev/tomokisato/articles/f82dcf5a4850a1),
// Mozilla's reads no Urgency at all (autopush-rs), and Microsoft's (Edge)
// documents none. "low" is the one value below normal every service takes;
// a service that refuses even that is sent the push again without one
// (post).
//
// An update of a group's notification is low whatever the priority: it
// alerts nobody, and a device saving its battery may take it later (the
// group's alert went with the priority's urgency).
func urgency(t *task) webpush.Urgency {
	if t.group != nil && t.group.update {
		return webpush.UrgencyLow
	}
	p := 3
	if t.message != nil {
		p = effectivePriority(t.message.Priority)
	}
	switch p {
	case 5, 4:
		return webpush.UrgencyHigh
	case 2, 1:
		return webpush.UrgencyLow
	}
	return webpush.UrgencyNormal
}

// payload builds the JSON for a task, fitted to one record.
func (s *Service) payload(t *task) ([]byte, error) {
	var p Payload
	if t.message == nil {
		p = TestPayload(t.device.Origin, t.token, t.unread, s.clock.Now().Unix())
	} else {
		p = MessagePayload(t.message, t.device.Origin, t.token, t.unread)
		if t.group != nil {
			withGroup(&p, t.group)
		}
		if p.Notification.Image != "" && s.cfg.ImagePath != nil {
			// As long as the push may wait for the device, and a little.
			now := s.clock.Now()
			until := now.Add(time.Duration(s.ttl(t, now))*time.Second + 10*time.Minute)
			p.Notification.Image = t.device.Origin + s.cfg.ImagePath(t.message.Attachment, until)
		}
	}
	p.Notification.Data.Skirl.Withdrawn = t.withdrawn
	p.Notification.Data.Skirl.Move = t.move
	return Fit(&p)
}

// MessagePayload is the push for a stored message.
func MessagePayload(m *store.Message, origin, token string, unread int) Payload {
	title := m.Title
	if title == "" {
		title = m.Topic
	}
	// Tags that are emoji short codes go in front, as ntfy's clients show them.
	title = emoji.Prefix(m.Tags, title)
	// The tag is the topic and the sequence (the id when it names none), so
	// an update replaces the notification of the version before instead of
	// stacking, and a withdrawal finds it (withdraw.go).
	n := Notification{Title: title, Body: m.Body, Navigate: origin + "/m/" + m.ID, Tag: Tag(m.TopicID, m.Sequence())}
	if a := m.Attachment; a != nil && a.FileID != "" && attach.IsImage(a.Type) {
		n.Image = origin + a.Path()
	}
	return newPayload(
		n,
		Data{
			V: 1, ID: m.ID, Topic: m.Topic, Priority: effectivePriority(m.Priority), Time: m.Time,
			Receipt: token, Unread: unread, Actions: pushActions(m.Actions),
		},
	)
}

// TestPayload is the push "Send a test" sends; it opens Settings.
func TestPayload(origin, token string, unread int, now int64) Payload {
	return newPayload(
		Notification{
			Title: "Test notification", Body: "This device is receiving notifications from Skirl.",
			Navigate: origin + "/settings", Tag: "test-" + strconv.FormatInt(now, 10),
		},
		Data{V: 1, Priority: 3, Time: now, Receipt: token, Unread: unread},
	)
}

// errKind names an error without its text (which can hold the endpoint).
func errKind(err error) string {
	var ue *url.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &ue) && ue.Timeout():
		return "timeout"
	case errors.Is(err, webpush.ErrRecordSizeTooSmall):
		return "record too small"
	}
	return "connection failed"
}
