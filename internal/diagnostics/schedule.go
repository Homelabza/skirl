// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"errors"
	"time"
)

// The checks run by themselves (docs/specs/T1a.md, section 2), so what
// Overview and Diagnostics show is never an old run nobody replaced: once
// shortly after the server starts listening, then every Every, and again
// right after the public address or the proxy settings change.
const (
	// FirstRun is how long after the start the first run waits.
	FirstRun = 5 * time.Second
	// Every is the time between scheduled runs.
	Every = 30 * time.Minute
	// StaleAfter: a page asking for a result older than this starts a run.
	StaleAfter = 5 * time.Minute
	// OldAfter: a result this old is not shown as current. The web app
	// holds the same figure (web/src/api/setup.ts).
	OldAfter = 30 * time.Minute
	// retryAfter: a scheduled run that could not start tries again then.
	retryAfter = 15 * time.Second
)

// Kick asks the schedule for a run now: the public address or the proxy
// settings changed. It never blocks.
func (r *Runner) Kick() {
	select {
	case r.kick <- struct{}{}:
	default: // one is already asked for
	}
}

// Schedule runs the checks on their schedule until ctx ends: first after
// first, then every every, and after each Kick. A run that cannot start
// (another is going, or the limit of six a minute) is logged and tried
// again shortly; nothing here is fatal.
func (r *Runner) Schedule(ctx context.Context, first, every time.Duration) {
	timer := time.NewTimer(first)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-r.kick:
		}
		next := every
		if _, err := r.Run(ctx, Unattended); err != nil {
			if ctx.Err() != nil {
				return
			}
			r.warn("a scheduled run of the server checks did not start; trying again shortly", err)
			next = retryAfter
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(next)
	}
}

// Refresh starts a run in the background when the stored one is older than
// StaleAfter (or there is none), or did not try a push service a device
// uses now, and reports whether a run is going now. It never waits for the
// checks.
func (r *Runner) Refresh(ctx context.Context, last *Run) bool {
	if r.Running() {
		return true
	}
	if last != nil && r.cfg.Now().Sub(time.Unix(last.At, 0)) < StaleAfter && !r.untried(ctx, last) {
		return false
	}
	started := make(chan bool, 1)
	go func() {
		// The request may end before the checks do; the run must not.
		ctx := context.WithoutCancel(ctx)
		_, err := r.run(ctx, Unattended, func() { started <- true })
		if err != nil && !errors.Is(err, ErrRunning) && !errors.Is(err, ErrTooMany) {
			r.warn("the server checks failed", err)
		}
		if err != nil {
			started <- errors.Is(err, ErrRunning)
		}
	}()
	return <-started
}

// untried reports whether a device uses a push service the run did not try
// (RC1): the first iPhone after a run nobody asked for, which tried only
// Google's. Push-reach is the one check Current cannot work out again, as
// it opens connections; the run this starts tries only the services the
// devices use, which Skirl talks to anyway to send them notifications.
func (r *Runner) untried(ctx context.Context, last *Run) bool {
	if r.cfg.Reach == nil {
		return false
	}
	tried := map[string]bool{}
	for _, c := range last.Checks {
		if c.ID != "push-reach" {
			continue
		}
		for _, s := range c.Services {
			tried[s.Host] = !s.NotChecked
		}
	}
	used, err := r.hostsInUse(ctx)
	if err != nil {
		return false
	}
	for _, host := range r.cfg.Hosts {
		if used[host] && !tried[host] {
			return true
		}
	}
	return false
}

func (r *Runner) warn(msg string, err error) {
	if r.cfg.Log != nil {
		r.cfg.Log.Warn(msg, "err", err)
	}
}
