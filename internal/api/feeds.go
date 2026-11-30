// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"sync"

	"github.com/homelabza/skirl/internal/diagnostics"
)

// feedRefusals counts, per topic and admin, the publishes refused because
// a member runs the topic (auth.FeedsOther, error 40375), for Diagnostics'
// admin-sends check. In memory: since the server started.
type feedRefusals struct {
	mu sync.Mutex
	m  map[[2]string]*diagnostics.Refusal
}

// maxRefusals bounds what is kept: a script hammering many names makes no
// more than this many entries.
const maxRefusals = 100

func (f *feedRefusals) add(topic, admin string, at int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := [2]string{topic, admin}
	if r := f.m[k]; r != nil {
		r.Count, r.Last = r.Count+1, at
		return
	}
	if len(f.m) >= maxRefusals {
		return
	}
	f.m[k] = &diagnostics.Refusal{Topic: topic, Admin: admin, Count: 1, Last: at}
}

// FeedRefusals is what admin-sends reports.
func (h *Handler) FeedRefusals() []diagnostics.Refusal {
	h.refusals.mu.Lock()
	defer h.refusals.mu.Unlock()
	out := make([]diagnostics.Refusal, 0, len(h.refusals.m))
	for _, r := range h.refusals.m {
		out = append(out, *r)
	}
	return out
}
