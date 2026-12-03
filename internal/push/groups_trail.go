// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Trailing updates (groups.go): a repeat skipped as grouped because the
// device had a push of the group in the last updatesEvery is not lost. Once
// that time is up (and nothing of the group is on its way to the device),
// the newest such repeat is turned from skipped into queued and pushed as
// an update, with the count as it is then. A restart loses none: Start
// reads back the open groups and arms what they are owed.

// trail is a group's timer firing: each device owed an update whose time
// has come gets it; the others are armed again for theirs.
func (s *Service) trail(seq int64, at time.Time) {
	now := s.clock.Now()
	s.book.mu.Lock()
	lg := s.book.groups[seq]
	if lg == nil {
		s.book.mu.Unlock()
		return
	}
	if lg.due.Equal(at) {
		lg.due = time.Time{}
	}
	var ready []int64
	var next time.Time
	for id, dg := range lg.devices {
		if !dg.owed() || dg.sending > 0 {
			continue // one on its way arms this again when it is over
		}
		if when := dg.last.Add(dg.every); when.After(now) {
			if next.IsZero() || when.Before(next) {
				next = when
			}
			continue
		}
		dg.sending++ // held for the update while it is decided
		ready = append(ready, id)
	}
	if !next.IsZero() {
		s.arm(lg, next)
	}
	topic := lg.topic
	if len(ready) > 0 {
		s.addBusy(1) // Drain waits for the updates being decided (start counts each)
	}
	s.book.mu.Unlock()
	if len(ready) > 0 {
		defer s.addBusy(-1)
		s.trailing(s.ctx, seq, topic, ready, now)
	}
}

// trailing sends the devices' trailing updates. Each is decided again as
// any push is (a mute or quiet hours since, a device failing, access taken
// away): the row stays skipped as grouped when it would not be pushed now.
func (s *Service) trailing(ctx context.Context, seq int64, topic store.Topic, ready []int64, now time.Time) {
	release := func(id int64, drop bool) {
		s.book.mu.Lock()
		defer s.book.mu.Unlock()
		if lg := s.book.groups[seq]; lg != nil {
			if dg := lg.devices[id]; dg != nil {
				dg.sending = max(0, dg.sending-1)
				if drop {
					dg.waiting, dg.waitSeq = 0, 0
				}
			}
		}
	}
	gen := s.generation()
	targets, err := s.cfg.Store.PushTargets(ctx, s.cfg.WorkspaceID, topic.ID)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("could not plan a group's update", "group", seq, "err", err)
		}
		for _, id := range ready {
			release(id, true)
		}
		return
	}
	type target struct {
		t store.PushTarget
		d store.Device
	}
	found := map[int64]target{}
	for _, t := range targets {
		if !mayRead(t, topic) {
			continue
		}
		for _, d := range t.Devices {
			found[d.ID] = target{t, d}
		}
	}
	messages := map[int64]*store.Message{}
	inboxes := map[int64]inbox{}
	for _, id := range ready {
		tg, ok := found[id]
		s.book.mu.Lock()
		var waiting, waitSeq int64
		var tag string
		if lg := s.book.groups[seq]; lg != nil && lg.devices[id] != nil {
			dg := lg.devices[id]
			waiting, waitSeq, tag = dg.waiting, dg.waitSeq, dg.tag
		}
		s.book.mu.Unlock()
		if !ok || waiting == 0 || tg.d.SessionEnded(now.Unix()) || updatesEvery(tg.d) == 0 {
			release(id, true)
			continue
		}
		m, ok := messages[waitSeq]
		if !ok {
			var err error
			if m, err = s.cfg.Store.MessageWithGroup(ctx, waitSeq, now.Unix()); err != nil {
				m = nil
			}
			messages[waitSeq] = m
		}
		if m == nil || m.Group == nil || m.Group.Seq != seq {
			release(id, true) // deleted meanwhile: a later repeat owes the next one
			continue
		}
		if status, _ := decide(tg.t, tg.d, m.Priority, now.Unix()); status != store.DeliveryQueued {
			release(id, true)
			continue
		}
		token := newToken()
		if ok, err := s.cfg.Store.QueueGrouped(ctx, waiting, HashToken(token)); err != nil || !ok {
			release(id, true)
			continue
		}
		if tag == "" {
			tag = Tag(m.TopicID, m.Sequence())
		}
		s.book.mu.Lock()
		if lg := s.book.groups[seq]; lg != nil && lg.devices[id] != nil {
			dg := lg.devices[id]
			dg.last, dg.pushed, dg.waiting, dg.waitSeq, dg.every = now, waitSeq, 0, 0, updatesEvery(tg.d)
		}
		s.book.mu.Unlock()
		row := &store.Delivery{ID: waiting, MessageSeq: waitSeq, DeviceID: id, Status: store.DeliveryQueued,
			ReceiptHash: HashToken(token), CreatedAt: now.Unix(), Grouped: true}
		tp := topic
		tk := &task{device: tg.d, user: tg.t.User, message: m, topic: &tp, token: token, delivery: row, gen: gen,
			group: &groupPush{seq: seq, count: m.Group.Count, update: true, tag: tag}}
		in, ok := inboxes[tg.t.User.ID]
		if !ok {
			in = s.inbox(ctx, tg.t.User)
			inboxes[tg.t.User.ID] = in
		}
		tk.unread, tk.withdrawn = in.unread, in.withdrawn
		s.changed(tg.t.User.ID)
		s.start(tk) // its sending hold is now the task's, released when it settles
	}
}

// restoreGroups reads back, at Start, the groups of the deliveries a
// restart left queued and the groups still open, so that a resumed push of
// a group carries what it is (an update replaces the device's alert), and
// a device owed a trailing update gets it.
func (s *Service) restoreGroups(ctx context.Context, pending []store.PendingDelivery, now time.Time) {
	names := map[int64]string{}
	for i := range pending {
		p := &pending[i]
		if p.Message == nil {
			continue
		}
		m, err := s.cfg.Store.MessageWithGroup(ctx, p.MessageSeq, now.Unix())
		if err != nil || m.Group == nil {
			continue
		}
		p.Message.Group = m.Group
		names[m.Group.Seq] = p.Message.Topic
	}
	open, err := s.cfg.Store.OpenGroups(ctx, s.cfg.WorkspaceID, now.Unix())
	if err != nil {
		s.log.Warn("could not read the open groups after a restart", "err", err)
	}
	for _, g := range open {
		names[g.Seq] = g.Topic
	}
	for seq, name := range names {
		topic, err := s.cfg.Store.TopicByName(ctx, s.cfg.WorkspaceID, name)
		if err != nil {
			continue
		}
		rows, err := s.cfg.Store.GroupDeliveries(ctx, seq, nil)
		if err != nil {
			s.log.Warn("could not read a group's deliveries after a restart", "group", seq, "err", err)
			continue
		}
		byDevice := map[int64][]store.GroupDelivery{}
		for _, r := range rows {
			byDevice[r.DeviceID] = append(byDevice[r.DeviceID], r)
		}
		s.book.mu.Lock()
		lg := s.book.group(seq, topic, now)
		for id, rs := range byDevice {
			dg := lg.device(id)
			dg.load(rs, topic.ID)
			if dg.sending == 0 && dg.owed() {
				s.arm(lg, dg.last.Add(dg.every))
			}
		}
		s.book.mu.Unlock()
	}
}

// resumedGroup is what a delivery a restart left queued says of its group:
// an update replaces the device's alert (its tag, as the book read it back).
func (s *Service) resumedGroup(p store.PendingDelivery) *groupPush {
	if p.Message == nil || p.Message.Group == nil {
		return nil
	}
	g := p.Message.Group
	gp := &groupPush{seq: g.Seq, count: g.Count, update: p.Grouped}
	if gp.update {
		s.book.mu.Lock()
		if lg := s.book.groups[g.Seq]; lg != nil && lg.devices[p.DeviceID] != nil {
			gp.tag = lg.devices[p.DeviceID].tag
		}
		s.book.mu.Unlock()
		if gp.tag == "" {
			gp.tag = Tag(p.Message.TopicID, p.Message.Sequence())
		}
	}
	return gp
}
