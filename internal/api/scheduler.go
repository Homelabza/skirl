// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// The scheduler delivers scheduled messages when they come due
// (docs/specs/M6b.md, section 2): fan-out to streams, push, inbox and
// unread counts all happen then. It looks every second, so a message is
// delivered within a second of its time, and at start anything that came
// due while the server was down goes out at once.

const (
	scheduleEvery = time.Second
	scheduleBatch = 100
)

// RunScheduler delivers due messages until ctx ends.
func (h *Handler) RunScheduler(ctx context.Context) {
	t := time.NewTicker(scheduleEvery)
	defer t.Stop()
	for {
		h.DeliverDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// DeliverDue delivers what is due now and reports how many went.
func (h *Handler) DeliverDue(ctx context.Context) int {
	n := 0
	for ctx.Err() == nil {
		due, err := h.store.DueMessages(ctx, h.now().Unix(), scheduleBatch)
		if err != nil {
			if ctx.Err() == nil {
				h.log.Warn("could not read scheduled messages", "err", err)
			}
			return n
		}
		topics := map[int64]store.Topic{}
		for _, m := range due {
			// Stored again with a new seq, in one transaction: delivered once.
			if err := h.store.DeliverScheduled(ctx, m); errors.Is(err, store.ErrNotFound) {
				continue // cancelled or replaced meanwhile
			} else if err != nil {
				h.log.Warn("could not deliver a scheduled message", "message", m.ID, "err", err)
				return n
			}
			t, ok := topics[m.TopicID]
			if !ok {
				if t, err = h.store.TopicByName(ctx, h.workspaceID, m.Topic); err != nil {
					h.log.Warn("could not read a scheduled message's topic", "message", m.ID, "err", err)
					continue
				}
				topics[m.TopicID] = t
			}
			h.fanOut(m, t, true)
			h.changed("scheduled", toTopic, 0, t.Name) // it leaves the topic's Scheduled list
			n++
		}
		if len(due) < scheduleBatch {
			return n
		}
	}
	return n
}
