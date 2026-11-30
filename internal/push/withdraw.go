// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	webpush "github.com/ergochat/webpush-go/v2"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// Taking a notification down when its message is deleted or cleared
// (docs/specs/T4.md, item 2; what each browser does is in
// docs/help/message-features.md#clearing-and-deleting). Two ways:
//
//   - A withdrawal: a push of its own, sent at once, only to the devices
//     that were sent a version and whose browser may get a push that shows
//     nothing (Withdrawable). Its worker closes the notification, or
//     replaces it with one line.
//   - Every later push to anyone who may read the topic names the
//     sequences deleted or cleared lately (Data.Withdrawn), and the worker
//     closes their notifications while it shows the new one. This is what
//     reaches Safari and an iPhone, where every push must show something.
//
// A withdrawal gets no delivery row: it is not a notification, it never
// sends a receipt (so a row would stay "sent" and the device would look as
// if it were waiting for one), and a delete takes the message's rows
// anyway. A push service that answers 404 or 410 still marks the device
// failing (result).

const (
	// withdrawnWindow and maxWithdrawn bound what a later push carries.
	withdrawnWindow = 3 * 24 * time.Hour
	maxWithdrawn    = 8
	// Why a notification is withdrawn: the worker's one line says it.
	WhyDeleted = "deleted"
	WhyCleared = "cleared"
)

// Withdrawn names the notification of a deleted or cleared sequence. A
// notification of a version newer than Time stays.
type Withdrawn struct {
	Tag  string `json:"tag"`
	Time int64  `json:"time"`
	Why  string `json:"why"`
}

// Tag is a sequence's notification tag: by topic id (ids are never used
// twice), so two topics with the same sequence id, or a topic made again
// under the same name, do not replace each other's notifications. The
// worker also matches what follows the colon: the tag notifications had
// before 1.0.0-test.9.
func Tag(topicID int64, sequence string) string {
	return "t" + strconv.FormatInt(topicID, 10) + ":" + sequence
}

// withdrawal is the push itself: Skirl's own JSON, not a declarative one,
// so no browser shows anything for it by itself.
type withdrawal struct {
	Skirl struct {
		V        int         `json:"v"`
		Withdraw []Withdrawn `json:"withdraw"`
	} `json:"skirl"`
}

func withdrawalPayload(w []Withdrawn) ([]byte, error) {
	var p withdrawal
	p.Skirl.V, p.Skirl.Withdraw = 1, w
	b, err := json.Marshal(p)
	if err == nil && len(b) > MaxPlaintext {
		err = ErrTooLarge // a tag is at most 86 bytes: never
	}
	return b, err
}

// Withdrawable reports whether a withdrawal may go to a device: its browser
// is positively Chromium-based or Firefox, and not on an iPhone or iPad,
// where every browser is Safari's engine. Safari and anything unknown get
// none: there every push shows something or counts against the site.
func Withdrawable(d store.Device) bool {
	if d.Kind != store.DeviceWebPush || d.State == store.DeviceFailing || d.Platform == "iOS" || d.Platform == "iPadOS" {
		return false
	}
	ua := d.UserAgent
	for _, ios := range []string{"iPhone", "iPad", "iPod", "CriOS", "FxiOS", "EdgiOS"} {
		if strings.Contains(ua, ios) {
			return false
		}
	}
	return strings.Contains(ua, "Chrome/") || strings.Contains(ua, "Chromium/") || strings.Contains(ua, "Firefox/")
}

// Withdraw sends a withdrawal of the sequence's notification to each of
// the devices that may get one. It never blocks; the devices are those
// that were sent a version (store.SequenceDevices, read before a delete).
func (s *Service) Withdraw(topic store.Topic, sequence, event string, at int64, devices []store.Device) {
	if s == nil {
		return
	}
	w := Withdrawn{Tag: Tag(topic.ID, sequence), Time: at, Why: whyOf(event)}
	for _, d := range devices {
		if Withdrawable(d) {
			// No row: an empty Delivery, which result reads only for its logs.
			s.start(&task{device: d, user: store.User{ID: d.UserID}, withdraw: []Withdrawn{w}, delivery: &store.Delivery{}})
		}
	}
}

func whyOf(event string) string {
	if event == store.EventClear {
		return WhyCleared
	}
	return WhyDeleted
}

// runWithdrawal sends a withdrawal with the retries a delivery gets, and
// records nothing but a device whose push registration is gone. Retries
// waiting when the service stops are dropped: there is no row to resume.
func (s *Service) runWithdrawal(t *task) {
	defer t.settled()
	for n := 0; ; n++ {
		res, wait := s.sendWithdrawal(s.ctx, t)
		if res != retry || n == len(retryDelays) || s.ctx.Err() != nil {
			return
		}
		t.settled() // Drain waits for the first attempt only
		if wait <= 0 {
			wait = retryDelays[n]
		}
		select {
		case <-s.ctx.Done():
			return
		case <-s.clock.After(wait):
		}
	}
}

// sendWithdrawal is attempt for a withdrawal: the same checks, slots and
// answers (result), but no delivery row to look for or write. It is kept
// as long as the notification it follows may still be on its way.
func (s *Service) sendWithdrawal(ctx context.Context, t *task) (outcome, time.Duration) {
	ep, err := s.checkEP(t.device.Endpoint)
	if err != nil {
		return failed, 0
	}
	keys, err := CheckKeys(t.device.P256dh, t.device.Auth)
	if err != nil {
		return failed, 0
	}
	plain, err := withdrawalPayload(t.withdraw)
	if err != nil {
		return failed, 0
	}
	vapid, _ := s.keysFor(t.device)
	if vapid == nil {
		return failed, 0 // its next notification marks it
	}
	release, err := s.acquire(ctx, ep.Host)
	if err != nil {
		return retry, 0
	}
	defer release()
	now := s.clock.Now()
	ans, err := s.post(ctx, t, ep, keys, vapid, plain, int(maxTTL/time.Second), webpush.UrgencyNormal)
	if err != nil {
		s.log.Debug("withdrawal send failed", "device", t.device.ID, "host", ep.Hostname(), "err", errKind(err))
		return retry, 0
	}
	res, wait, _ := s.result(ctx, t, ep, ans, len(plain), now)
	return res, wait
}

// recentWithdrawn is what a push carries about the sequences deleted or
// cleared lately in the topics: the newest first, at most maxWithdrawn.
func (s *Service) recentWithdrawn(ctx context.Context, topicIDs []int64) []Withdrawn {
	since := s.clock.Now().Add(-withdrawnWindow).Unix()
	events, err := s.cfg.Store.RecentSequenceEvents(ctx, topicIDs, since, maxWithdrawn)
	if err != nil || len(events) == 0 {
		return nil
	}
	out := make([]Withdrawn, len(events))
	for i, e := range events {
		out[i] = Withdrawn{Tag: Tag(e.TopicID, e.Sequence), Time: e.Time, Why: whyOf(e.Event)}
	}
	return out
}

// inbox is what every push to a user says about their inbox.
type inbox struct {
	unread    int         // over the topics they may read
	withdrawn []Withdrawn // deleted or cleared lately there (withdraw.go)
}

func (s *Service) inbox(ctx context.Context, u store.User) inbox {
	topics, err := s.cfg.Auth.InboxTopics(ctx, auth.Identity{User: &u})
	if err != nil || len(topics) == 0 {
		return inbox{}
	}
	ids := make([]int64, len(topics))
	for i, t := range topics {
		ids[i] = t.ID
	}
	in := inbox{withdrawn: s.recentWithdrawn(ctx, ids)}
	stats, err := s.cfg.Store.TopicStats(ctx, u.ID, ids, s.clock.Now().Unix())
	if err != nil {
		return in
	}
	for _, st := range stats {
		in.unread += st.Unread
	}
	return in
}
