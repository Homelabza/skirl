// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"sync"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// Searches (SEC2, INPUT3). The store bounds one search by rows and time
// (store.DefaultSearchRows, store.DefaultSearchTime); this bounds how many
// run at once. A person runs one search at a time, and the server at most
// searchSlots, half of the store's read connections, so searches never
// stall the reads everyone else needs (the inbox, streams, sign-in).
const searchSlots = 2

// searchWait is how long a search waits for the person's previous one, or
// for a slot, before it is refused with errSearchBusy: as long as one
// search may run.
var searchWait = store.DefaultSearchTime

// searchRows is what the API asks of the store for one search (0: the
// store's DefaultSearchRows). Tests make it small.
var searchRows = 0

type searchGate struct {
	slots  chan struct{}
	mu     sync.Mutex
	people map[int64]*searcher
}

// searcher is one person's turn: a channel of one, and how many of their
// searches hold or wait for it.
type searcher struct {
	turn chan struct{}
	n    int
}

func newSearchGate(slots int) *searchGate {
	return &searchGate{slots: make(chan struct{}, slots), people: map[int64]*searcher{}}
}

// enter waits for the person's turn and a free slot, at most searchWait.
// leave gives both back.
func (g *searchGate) enter(ctx context.Context, userID int64) (leave func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err // a select would pick among what is ready at random
	}
	g.mu.Lock()
	p := g.people[userID]
	if p == nil {
		p = &searcher{turn: make(chan struct{}, 1)}
		g.people[userID] = p
	}
	p.n++
	g.mu.Unlock()
	done := func() {
		g.mu.Lock()
		if p.n--; p.n == 0 {
			delete(g.people, userID)
		}
		g.mu.Unlock()
	}
	wait := time.NewTimer(searchWait)
	defer wait.Stop()
	select {
	case p.turn <- struct{}{}:
	case <-ctx.Done():
		done()
		return nil, ctx.Err()
	case <-wait.C:
		done()
		return nil, tooMany(errSearchBusy, time.Second)
	}
	select {
	case g.slots <- struct{}{}:
	case <-ctx.Done():
		<-p.turn
		done()
		return nil, ctx.Err()
	case <-wait.C:
		<-p.turn
		done()
		return nil, tooMany(errSearchBusy, time.Second)
	}
	return func() {
		<-g.slots
		<-p.turn
		done()
	}, nil
}
