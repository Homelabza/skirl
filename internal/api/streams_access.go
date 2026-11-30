// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/homelabza/skirl/internal/hub"
)

// Streams end when access ends (SEC3, AUTHZ4). An open stream relies on
// what let it open: its token, session or password, its person's role and
// state, its topics' grants and visibility. Any of them can be taken away
// while it is open: by this server's API, or by the skirl commands, which
// write the database from another process (skirl user delete, skirl token
// revoke). The database says so itself: migration 0034's triggers raise
// its access epoch in the same transaction as any change that may take
// access away, whoever makes it. The server
//
//   - reads the epoch before it hands out any message or event
//     (hub.BeforePublish), so nothing published after the change reaches
//     a stream that relied on what changed: the stream finds itself Stale
//     and checks its caller first;
//   - asks SQLite four times a second whether anything was committed
//     (PRAGMA data_version), and reads the epoch when something was, so a
//     stream nothing is published to ends within a quarter of a second
//     too, whoever made the change.
//
// When the epoch has moved, every open stream checks its caller again
// (auth.Recheck: the person, the token or session or password, every
// topic) and ends if it may no longer read them all. A new way to take
// access away needs nothing here: it writes one of the tables the
// triggers watch. A new table or column that gives access needs a trigger
// in a migration (TestAccessEpochCoversEveryTable says which).

// accessPoll is how often the database is asked whether anything was
// committed.
const accessPoll = 250 * time.Millisecond

// accessReadTimeout bounds one read of the epoch; one that fails counts as
// a change (every stream checks again), never as none.
const accessReadTimeout = 2 * time.Second

// AccessSource is the database's view of access: store.SQLite is one.
type AccessSource interface {
	// AccessEpoch is a number that moves whenever access may have been
	// taken away, in whichever process.
	AccessEpoch(ctx context.Context) (int64, error)
	// DataVersion changes whenever another connection committed.
	DataVersion(ctx context.Context) (int64, error)
}

// accessWatch keeps the hub's generation in step with the database's
// access epoch.
type accessWatch struct {
	src AccessSource
	hub *hub.Hub
	// epoch is the newest epoch seen; it only grows, as the triggers only
	// add to it, so a slower read of an older value changes nothing.
	epoch atomic.Int64
}

func newAccessWatch(src AccessSource, h *hub.Hub) *accessWatch {
	a := &accessWatch{src: src, hub: h}
	ctx, cancel := context.WithTimeout(context.Background(), accessReadTimeout)
	defer cancel()
	if e, err := src.AccessEpoch(ctx); err == nil {
		a.epoch.Store(e)
	} else {
		a.epoch.Store(-1) // unknown: the first read counts as a change
	}
	h.BeforePublish(func() { a.sync(context.Background()) })
	return a
}

// sync reads the epoch and, when it moved (or could not be read), tells
// the hub. It reports whether it did.
func (a *accessWatch) sync(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, accessReadTimeout)
	defer cancel()
	e, err := a.src.AccessEpoch(ctx)
	if err != nil {
		a.hub.AccessChanged()
		return true
	}
	for {
		seen := a.epoch.Load()
		if e <= seen {
			return false
		}
		if a.epoch.CompareAndSwap(seen, e) {
			a.hub.AccessChanged()
			return true
		}
	}
}

// RunAccessWatch asks the database whether anything was committed every
// accessPoll, and brings the streams up to date when the access epoch
// moved, until ctx ends. Without an access source it returns at once:
// streams are then checked at every keepalive, and before a message when
// one is published.
func (h *Handler) RunAccessWatch(ctx context.Context) {
	if h.access == nil {
		return
	}
	t := time.NewTicker(accessPoll)
	defer t.Stop()
	var last int64
	known := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.streamsDone:
			return
		case <-t.C:
		}
		v, err := h.access.src.DataVersion(ctx)
		switch {
		case err != nil:
			if ctx.Err() == nil {
				h.log.Debug("could not ask the database for changes", "err", err)
			}
			known = false
		case !known || v != last:
			last, known = v, true
			h.access.sync(ctx)
		}
	}
}
