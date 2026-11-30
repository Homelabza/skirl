// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"time"
)

// Watcher follows the daemon's events and hands what the rules make to the
// sender. At start it says nothing about containers already stopped or
// already unhealthy: it learns what runs, then follows events from now.
// When the stream ends (the daemon restarts, a proxy drops it) it connects
// again and asks for the events since the newest one it saw.
type Watcher struct {
	Docker   *Client
	Settings Settings
	Sender   *Sender
	Log      *slog.Logger
	// Self is the companion's own container ID, if it runs in one.
	Self string

	rules  *Rules
	newest time.Time // the newest event's time: since, after a reconnect
	seen   map[string]bool
	order  []string // seen's keys, oldest first
	ctx    context.Context
}

// seenKeep is how many events are remembered, to skip the ones the daemon
// sends again after a reconnect.
const seenKeep = 1024

// Run until ctx ends. It returns an error only when it cannot start.
func (w *Watcher) Run(ctx context.Context, host string) error {
	w.ctx = ctx
	w.rules = NewRules(host, w.Settings.Events, inspector{w})
	if err := w.baseline(ctx); err != nil {
		return err
	}
	since := time.Now()
	wait := time.Second
	// Stopping: the stops still waiting for a start are sent as they are.
	defer func() { w.queue(w.rules.Release()) }()
	for ctx.Err() == nil {
		err := w.follow(ctx, since)
		if ctx.Err() != nil {
			return nil
		}
		w.Log.Warn("the Docker event stream ended; connecting again", "reason", errText(err))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		if wait *= 2; wait > 30*time.Second {
			wait = 30 * time.Second
		}
		if _, err := w.Docker.Negotiate(ctx); err != nil {
			continue
		}
		wait = time.Second
		_ = w.baseline(ctx) // what runs now: containers that came back while it was away
		if !w.newest.IsZero() {
			since = w.newest
		}
	}
	return nil
}

func errText(err error) string {
	if err == nil {
		return "closed"
	}
	return err.Error()
}

// baseline learns the running containers without saying anything.
func (w *Watcher) baseline(ctx context.Context) error {
	list, err := w.Docker.Running(ctx)
	if err != nil {
		return err
	}
	for _, s := range list {
		if w.watches(s.ID, s.Name, s.Notify) {
			if _, known := w.rules.byID[s.ID]; !known {
				w.rules.Running(s.ID, s.Name, s.Image, s.ImageID, s.HasHealth)
			}
		}
	}
	return nil
}

// follow reads one connection's events, ticking the rules each second.
func (w *Watcher) follow(ctx context.Context, since time.Time) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	body, err := w.Docker.Events(ctx, since)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	events := make(chan Event, 64)
	done := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(body)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for sc.Scan() {
			if len(strings.TrimSpace(sc.Text())) == 0 {
				continue
			}
			e, err := ParseEvent(sc.Bytes())
			if err != nil {
				continue
			}
			select {
			case events <- e:
			case <-ctx.Done():
				return
			}
		}
		done <- sc.Err()
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-done:
			// Drain what was read before the end.
			for {
				select {
				case e := <-events:
					w.handle(e)
				default:
					if err == nil {
						err = io.EOF
					}
					return err
				}
			}
		case e := <-events:
			w.handle(e)
		case now := <-tick.C:
			w.queue(w.rules.Tick(now))
		}
	}
}

func (w *Watcher) handle(e Event) {
	// After reconnecting with since, the daemon sends again what it sent at
	// that time and after: skip what was handled. Never skip an event for
	// being older than one before it: the daemon's stream is not strictly in
	// time order (removing three containers at once, the kill of one came
	// after the die of another, 1 ms older), and a lost kill makes a stop a
	// crash.
	key := fmt.Sprintf("%d %s %s", e.TimeNano, e.Actor.ID, e.Action)
	if w.seen[key] {
		return
	}
	if w.seen == nil {
		w.seen = map[string]bool{}
	}
	w.seen[key] = true
	w.order = append(w.order, key)
	if len(w.order) > seenKeep {
		delete(w.seen, w.order[0])
		w.order = w.order[1:]
	}
	if e.When().After(w.newest) {
		w.newest = e.When()
	}
	if !w.watches(e.Actor.ID, e.Name(), e.Notify()) {
		return
	}
	w.queue(w.rules.Handle(e))
}

func (w *Watcher) queue(ns []Notice) {
	for _, n := range ns {
		w.Log.Info("message", "event", n.Event, "container", n.Container)
		w.Sender.Add(n)
	}
}

// watches: never itself; then the skirl.notify label; then INCLUDE and EXCLUDE.
func (w *Watcher) watches(id, name, notify string) bool {
	if w.Self != "" && (id == w.Self || strings.HasPrefix(w.Self, id) || strings.HasPrefix(id, w.Self)) {
		return false
	}
	switch notify {
	case "false":
		return false
	case "true":
		return true
	}
	return w.Settings.Watches(name)
}

type inspector struct{ w *Watcher }

func (in inspector) Inspect(id string) (Info, bool) {
	ctx, cancel := context.WithTimeout(in.w.ctx, 10*time.Second)
	defer cancel()
	info, ok, err := in.w.Docker.InspectInfo(ctx, id)
	if err != nil {
		in.w.Log.Warn("could not read a container", "id", short(id), "reason", err.Error())
	}
	return info, ok
}

// SelfID is the companion's container ID when it runs in one: Docker
// mounts /etc/hostname and the others from /var/lib/docker/containers/<id>/.
func SelfID() string {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return ""
	}
	if m := containerMount.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

var containerMount = regexp.MustCompile(`/containers/([0-9a-f]{64})/(?:hostname|hosts|resolv\.conf)`)
