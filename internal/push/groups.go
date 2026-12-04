// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"sync"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Repeats (docs/specs/RC7.md, section 1; the store groups them as it
// stores them, store.Message.Group). The first message of a group is
// pushed as any message is. A repeat goes to each device that would get a
// push as one of three things:
//
//   - an alert, as a first message would be, when the device has none in
//     the group (its first was skipped by a mute, quiet hours or the
//     minimum; it is new; the alert's message was deleted; the alert
//     failed);
//   - a quiet update of the notification already there: the same tag,
//     silent, with the count in the title and the newest text, at most one
//     per group per device every updatesEvery, none to a device whose
//     notification the person closed, and none on WebKit, where every push
//     is a new notification with a banner;
//   - otherwise nothing now: its delivery is skipped as grouped, and the
//     device's trailing update, due updatesEvery after its last push of
//     the group, carries the newest repeat with the count as it is then.
//     So the last repeat always reaches the device.
//
// The database is the truth: every delivery of a message in a group has a
// delivery_groups row (grouped, closed_at), and what a device was last
// pushed of a group, whether it was alerted, closed it or is owed an
// update can all be read back from it (store.GroupDeliveries). The book
// below keeps that per group and device in memory so a burst of repeats
// does not read the whole group's log for each one. It stays true:
//
//   - every write that changes it is this service's own (plan, the
//     senders, the trailing updates, Closed), and each updates the book
//     under its lock as it writes;
//   - a delete takes a message's deliveries with it, so an alert the book
//     holds is checked against the store before a repeat relies on it
//     (store.DeliveriesPushed), and the device's state read again when it
//     is gone; a sender never sends a delivery whose row is gone (attempt);
//   - a device removed is no longer a target, and its rows went with it;
//   - after a restart the book is empty and is read again from the store,
//     at Start for open groups (and the trailing updates they are owed),
//     and at a repeat for any other;
//   - a group untouched for longer than the longest quiet time has ended
//     (the next message of its kind starts another), and leaves the book.

// updateTTL caps how long a push service keeps an update for a device that
// is offline: after the group's longest life its count is old news, and
// the app shows it.
const updateTTL = store.GroupLongestLife

// bookAge is how long a group stays in the book untouched: longer than
// the longest quiet time, after which it has ended for good.
const bookAge = time.Duration(store.MaxGroupQuiet)*time.Minute + time.Minute

// groupPush is what a push of a message in a group says of the group.
type groupPush struct {
	seq    int64
	count  int
	update bool
	// tag is the device's alert's: the notification an update replaces.
	tag string
}

// deviceGroup is what the book knows of one device in one group.
type deviceGroup struct {
	loaded bool
	// alert is the delivery that alerted the device for the group: 0 for
	// none, -1 while its row is being written.
	alert int64
	tag   string
	// closed: the person closed the group's notification on the device.
	closed bool
	// last is when the newest push of the group to it was decided, pushed
	// the seq of that push's message; sending counts those on their way.
	last    time.Time
	pushed  int64
	sending int
	// waiting is the newest repeat skipped as grouped since, and its seq:
	// what its trailing update carries.
	waiting, waitSeq int64
	// every is updatesEvery of the device as last planned.
	every time.Duration
}

// load reads a device's state back from its deliveries in the group.
func (dg *deviceGroup) load(rows []store.GroupDelivery, topicID int64) {
	*dg = deviceGroup{loaded: true, every: UpdateEvery}
	for _, r := range rows {
		pushed := r.Status == store.DeliveryQueued || r.Status == store.DeliverySent || r.Status == store.DeliveryReceived
		if r.ClosedAt > 0 {
			dg.closed = true
		}
		if pushed && !r.Grouped {
			dg.alert, dg.tag = r.ID, Tag(topicID, r.MessageID) // the newest alert: what the device shows
		}
		if pushed && r.MessageSeq >= dg.pushed {
			dg.pushed, dg.last = r.MessageSeq, time.Unix(max(r.CreatedAt, r.SentAt), 0)
		}
		if r.Status == store.DeliveryQueued {
			dg.sending++
		}
		if r.Grouped && r.Status == store.DeliverySkipped && r.MessageSeq > dg.waitSeq {
			dg.waiting, dg.waitSeq = r.ID, r.MessageSeq
		}
	}
	if dg.waitSeq <= dg.pushed {
		dg.waiting, dg.waitSeq = 0, 0
	}
}

// owed reports a trailing update the device is owed.
func (dg *deviceGroup) owed() bool {
	return dg.waiting > 0 && dg.waitSeq > dg.pushed && !dg.closed && dg.every > 0
}

// liveGroup is a group in the book.
type liveGroup struct {
	seq     int64
	topic   store.Topic
	devices map[int64]*deviceGroup
	// due is the earliest trailing update a timer waits for; zero: none.
	due     time.Time
	touched time.Time
}

func (lg *liveGroup) device(id int64) *deviceGroup {
	dg := lg.devices[id]
	if dg == nil {
		dg = &deviceGroup{every: UpdateEvery}
		lg.devices[id] = dg
	}
	return dg
}

// groupBook is the groups the service is pushing (see above).
type groupBook struct {
	mu     sync.Mutex
	groups map[int64]*liveGroup
	swept  time.Time
}

// group returns the group, adding it; mu is held.
func (b *groupBook) group(seq int64, topic store.Topic, now time.Time) *liveGroup {
	if b.groups == nil {
		b.groups = map[int64]*liveGroup{}
	}
	lg := b.groups[seq]
	if lg == nil {
		lg = &liveGroup{seq: seq, devices: map[int64]*deviceGroup{}}
		b.groups[seq] = lg
	}
	if topic.ID != 0 {
		lg.topic = topic
	}
	lg.touched = now
	if now.Sub(b.swept) > bookAge {
		b.swept = now
		for k, g := range b.groups {
			if now.Sub(g.touched) > bookAge && g.due.IsZero() && !g.busy() {
				delete(b.groups, k)
			}
		}
	}
	return lg
}

func (lg *liveGroup) busy() bool {
	for _, dg := range lg.devices {
		if dg.sending > 0 {
			return true
		}
	}
	return false
}

// dueDevice is a device decide would push a message to.
type dueDevice struct {
	row    *store.Delivery
	device store.Device
	user   store.User
	group  *groupPush
	// wait: the row is skipped as grouped and owes the device a trailing
	// update once it is stored.
	wait bool
}

// planRepeats decides, for a message in a group, what each device decide
// would push it to gets: an alert, an update, or nothing now (the row
// turns skipped as grouped). Nothing for a message in no group.
func (s *Service) planRepeats(ctx context.Context, j job, due []*dueDevice, now time.Time) {
	g := j.m.Group
	if g == nil || len(due) == 0 {
		return
	}
	first := g.Seq == j.m.Seq
	if !first {
		ids := make([]int64, len(due))
		for i, p := range due {
			ids[i] = p.device.ID
		}
		s.loadGroup(ctx, g.Seq, j.topic, ids, now)
	}
	tag := Tag(j.m.TopicID, j.m.Sequence())
	s.book.mu.Lock()
	defer s.book.mu.Unlock()
	lg := s.book.group(g.Seq, j.topic, now)
	for _, p := range due {
		dg := lg.device(p.device.ID)
		dg.loaded = true
		dg.every = updatesEvery(p.device)
		switch {
		case dg.alert == 0:
			// The device has nothing of the group: this one alerts it.
			p.group = &groupPush{seq: g.Seq, count: g.Count}
			dg.alert, dg.tag, dg.closed = -1, tag, false
			dg.last, dg.pushed, dg.waiting, dg.waitSeq = now, j.m.Seq, 0, 0
			dg.sending++
			continue
		case dg.closed || dg.every == 0:
			// Closed there, or a device every push would alert again.
		case dg.sending == 0 && !now.Before(dg.last.Add(dg.every)):
			p.row.Grouped = true
			p.group = &groupPush{seq: g.Seq, count: g.Count, update: true, tag: dg.tag}
			dg.last, dg.pushed, dg.waiting, dg.waitSeq = now, j.m.Seq, 0, 0
			dg.sending++
			continue
		default:
			p.wait = true
		}
		p.row.Grouped = true
		p.row.Status, p.row.Reason = store.DeliverySkipped, ReasonGrouped
	}
}

// storedRepeats records in the book what plan's rows became once written
// (err: they were not), and arms the trailing updates they owe.
func (s *Service) storedRepeats(j job, due []*dueDevice, err error) {
	g := j.m.Group
	if g == nil || len(due) == 0 {
		return
	}
	s.book.mu.Lock()
	defer s.book.mu.Unlock()
	lg := s.book.groups[g.Seq]
	if lg == nil {
		return
	}
	for _, p := range due {
		dg := lg.devices[p.device.ID]
		if dg == nil {
			continue
		}
		written := err == nil && p.row.ID != 0
		switch {
		case p.group != nil && !p.group.update:
			if written {
				dg.alert = p.row.ID
			} else {
				dg.alert, dg.tag = 0, ""
				dg.sending = max(0, dg.sending-1)
			}
		case p.group != nil:
			if !written {
				dg.sending = max(0, dg.sending-1)
			}
		case p.wait && written:
			dg.waiting, dg.waitSeq = p.row.ID, j.m.Seq
			if dg.sending == 0 {
				s.arm(lg, dg.last.Add(dg.every))
			}
		}
	}
}

// loadGroup makes sure the book knows the devices' state in the group:
// read from the store for a device it does not know, or whose alert is
// gone from the store (its message was deleted) or no longer pushed.
func (s *Service) loadGroup(ctx context.Context, seq int64, topic store.Topic, ids []int64, now time.Time) {
	s.book.mu.Lock()
	lg := s.book.group(seq, topic, now)
	var need, alerts []int64
	alertOf := map[int64]int64{}
	for _, id := range ids {
		dg := lg.devices[id]
		switch {
		case dg == nil || !dg.loaded:
			need = append(need, id)
		case dg.alert > 0:
			alerts = append(alerts, dg.alert)
			alertOf[dg.alert] = id
		}
	}
	s.book.mu.Unlock()
	if len(alerts) > 0 {
		pushed, err := s.cfg.Store.DeliveriesPushed(ctx, alerts)
		if err != nil {
			s.log.Warn("could not read a group's alerts", "group", seq, "err", err)
		} else {
			for _, a := range alerts {
				if !pushed[a] {
					need = append(need, alertOf[a])
				}
			}
		}
	}
	if len(need) == 0 {
		return
	}
	rows, err := s.cfg.Store.GroupDeliveries(ctx, seq, need)
	if err != nil {
		// Then the device is taken as having nothing of the group: an
		// alert too many, never one missed.
		s.log.Warn("could not read a group's deliveries", "group", seq, "err", err)
		rows = nil
	}
	byDevice := map[int64][]store.GroupDelivery{}
	for _, r := range rows {
		byDevice[r.DeviceID] = append(byDevice[r.DeviceID], r)
	}
	s.book.mu.Lock()
	defer s.book.mu.Unlock()
	for _, id := range need {
		lg.device(id).load(byDevice[id], topic.ID)
	}
}

// groupSettled is called when a push of a group is over: sent, given up,
// or the service stopping. An alert given up leaves the device without
// one, so its next repeat alerts again; a trailing update waiting for this
// one is armed.
func (s *Service) groupSettled(t *task) {
	if t.group == nil || s.ctx.Err() != nil {
		return
	}
	s.book.mu.Lock()
	defer s.book.mu.Unlock()
	lg := s.book.groups[t.group.seq]
	if lg == nil {
		return
	}
	dg := lg.devices[t.device.ID]
	if dg == nil {
		return
	}
	dg.sending = max(0, dg.sending-1)
	if t.gaveUp && t.delivery.ID == dg.alert {
		dg.alert, dg.tag = 0, ""
	}
	if dg.sending == 0 && dg.owed() {
		s.arm(lg, dg.last.Add(dg.every))
	}
}

// arm makes sure a timer fires the group's trailing updates at at, or
// earlier; mu is held.
func (s *Service) arm(lg *liveGroup, at time.Time) {
	if s.ctx.Err() != nil || (!lg.due.IsZero() && !at.Before(lg.due)) {
		return
	}
	lg.due = at
	// The wait starts now, not when the goroutine first runs.
	fire := s.clock.After(max(0, at.Sub(s.clock.Now())))
	seq := lg.seq
	s.wg.Go(func() {
		select {
		case <-s.ctx.Done():
			return
		case <-fire:
		}
		s.trail(seq, at)
	})
}

// Closed records that the person closed a notification of a group on
// their device (the worker reports it with the receipt token of the push
// it showed): nothing more of that group is pushed to it. Unknown or
// malformed tokens, and a report sent again, are ignored, so the answer is
// the same either way.
func (s *Service) Closed(ctx context.Context, token string) error {
	if s == nil || !validToken(token) {
		return nil
	}
	c, err := s.cfg.Store.CloseDelivery(ctx, HashToken(token), s.clock.Now().Unix())
	if err != nil || c.GroupSeq == 0 {
		return err
	}
	s.book.mu.Lock()
	if lg := s.book.groups[c.GroupSeq]; lg != nil {
		if dg := lg.devices[c.DeviceID]; dg != nil {
			dg.closed, dg.waiting, dg.waitSeq = true, 0, 0
		}
	}
	s.book.mu.Unlock()
	s.changed(c.UserID)
	return nil
}

// AwaitedClose says whether a close report with this token would be kept:
// its delivery is of a message in a group and not closed yet. A malformed
// or unknown token and a report sent again are not awaited. It only reads.
func (s *Service) AwaitedClose(ctx context.Context, token string) bool {
	if s == nil || !validToken(token) {
		return false
	}
	ok, err := s.cfg.Store.AwaitedClose(ctx, HashToken(token))
	return err == nil && ok
}
