// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"sync"
	"time"
)

// The Access tab and user names (SEC3, AUTHZ8). Someone who runs a topic
// adds people by typing their user name, and must be told when no one has
// it ("No one has that user name."); the people listed show their display
// names. So whoever runs a topic can find out whether a name exists: Help
// says so (people.md). What this bounds is how fast: a member (admins see
// everyone anyway) may try at most nameMissLimit names that do not exist
// in any nameMissWindow, after which every name they add waits (429), so
// the wait itself tells nothing either. A try is taken before the name is
// looked up and given back when the name existed, so tries sent at once
// cannot get more than the limit past.

const (
	nameMissLimit  = 10
	nameMissWindow = 10 * time.Minute
)

type nameLookups struct {
	mu   sync.Mutex
	miss map[int64][]time.Time // per person, the tries still in the window
}

func newNameLookups() *nameLookups { return &nameLookups{miss: map[int64][]time.Time{}} }

// reserve takes a try for userID at now. ok false: none is left, and wait
// is how long until one is. done says whether the name existed; one that
// did gives its try back.
func (n *nameLookups) reserve(userID int64, now time.Time) (done func(found bool), wait time.Duration, ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	kept := n.miss[userID][:0]
	for _, at := range n.miss[userID] {
		if now.Sub(at) < nameMissWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) >= nameMissLimit {
		n.miss[userID] = kept
		return nil, kept[0].Add(nameMissWindow).Sub(now), false
	}
	n.miss[userID] = append(kept, now)
	return func(found bool) {
		if !found {
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		tries := n.miss[userID]
		for i := len(tries) - 1; i >= 0; i-- {
			if tries[i].Equal(now) {
				n.miss[userID] = append(tries[:i], tries[i+1:]...)
				break
			}
		}
		if len(n.miss[userID]) == 0 {
			delete(n.miss, userID)
		}
	}, 0, true
}
