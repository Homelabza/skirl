// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"slices"
	"strings"
	"time"
)

// The rules (docs/specs/T1c.md, section 2), settled against real daemons
// (Docker 29.7 and 29.10, API 1.55 and 1.57, in the T1c round; the
// recordings are in testdata/events):
//
//   - On purpose: every stop someone asked for is a kill event before the
//     die: docker stop (the stop signal, then 9 at the timeout), docker
//     kill, docker restart, docker rm -f, compose down and compose's
//     recreate, and the daemon stopping its containers when it shuts down
//     (15, then 9). So a die after a kill of the same container since it
//     last started (and at most stopKeeps ago) was on purpose.
//   - A crash is any other die with an exit code other than 0. An exit 0
//     with no kill is a container that finished by itself (stopped).
//   - An out-of-memory kill is an oom event before its die (exit 137): one
//     message, oom, not a crash as well.
//   - Health: health_status: unhealthy, then healthy. One that comes while
//     the container is being stopped is ignored (compose down sends one).
//   - Recovered: an unhealthy container healthy again; a crashed one that
//     runs again: healthy again if it has a health check, else still
//     running after stableAfter (Docker's own rule for a restart that
//     worked). It replaces the problem's message (one sequence id).
//   - Restart loop: loopCrashes crashes within loopWindow is one message,
//     replacing the crash's; nothing more until it has run loopQuiet
//     without crashing, then recovered.
//   - Updated: a container whose name another had a moment ago (compose and
//     Watchtower recreate under the same name), with a different image ID.
//     Docker cannot say whether the image is newer, only that it changed.
//   - Restarted (docs/specs/T2.md, section 4): a stop on purpose and a start
//     of the same name within restartWindow is one restarted, not a stopped
//     and a started. While restarted is on, the stop's own message waits
//     that long for the start; with restarted off nothing waits.
const (
	stopKeeps   = 10 * time.Minute
	stableAfter = 10 * time.Second
	loopCrashes = 3
	loopWindow  = 5 * time.Minute
	loopQuiet   = 10 * time.Minute
	goneKeeps   = 10 * time.Minute
	// restartWindow: docker restart and docker compose restart start the
	// container again 50 to 100 ms after its die, a compose recreate 90 ms
	// after the old one's, a stop and a start typed by hand were 3 s apart,
	// and the daemon restarting started its containers 3 to 13 s after they
	// died (testdata/events: restart-api1.55, cases-api1.55, compose-api1.55,
	// daemon-restart-api1.57). 30 s takes all of them in with room, and
	// holds a stop's own message back at most that long.
	restartWindow = 30 * time.Second
)

// Info is what the companion reads of a container with GET
// /containers/{id}/json when a rule needs it.
type Info struct {
	ImageID      string
	HasHealth    bool
	MemoryLimit  int64
	HealthOutput string
}

// Inspector reads a container; false when it is gone.
type Inspector interface {
	Inspect(id string) (Info, bool)
}

type container struct {
	id, name, image string
	imageID         string
	running         bool
	startedAt       time.Time
	stopping        time.Time // the last kill since it started
	oom             bool      // an oom since it started
	hasHealth       bool
	crashes         []time.Time
	open            string // the problem whose message shows: crash, oom, unhealthy, restart_loop
	recoverAt       time.Time
	waitHealthy     bool
	loopQuietAt     time.Time
}

// gone is what is kept of a removed container for the one that takes its
// name: its image ID (updated) and its open problem (still to recover).
type gone struct {
	imageID string
	open    string
	at      time.Time
}

// held is a stop on purpose waiting, while restarted is on, for a start of
// the same name: a restart if one comes by until, else sent as it is.
type held struct {
	n     Notice
	until time.Time
}

// Rules turns events into notices. Not safe for concurrent use: the
// watcher feeds it from one goroutine.
type Rules struct {
	Host    string
	Enabled map[string]bool
	Inspect Inspector
	byID    map[string]*container
	gone    map[string]gone
	held    map[string]held // by container name: a recreate keeps the name, not the ID
}

// NewRules with the kinds that are on.
func NewRules(host string, enabled []string, in Inspector) *Rules {
	on := map[string]bool{}
	for _, k := range enabled {
		on[k] = true
	}
	return &Rules{Host: host, Enabled: on, Inspect: in, byID: map[string]*container{}, gone: map[string]gone{}, held: map[string]held{}}
}

// Running is a container that was running when the companion started (or
// connected again): it is known, so nothing is said about how it got there,
// not even a stop of it still waiting for its start.
func (r *Rules) Running(id, name, image, imageID string, hasHealth bool) {
	delete(r.held, name)
	r.byID[id] = &container{id: id, name: name, image: image, imageID: imageID, running: true, hasHealth: hasHealth}
}

func (r *Rules) get(e Event) *container {
	c := r.byID[e.Actor.ID]
	if c == nil {
		c = &container{id: e.Actor.ID}
		r.byID[e.Actor.ID] = c
	}
	if n := e.Name(); n != "" {
		c.name = n
	}
	if im := e.Image(); im != "" {
		c.image = im
	}
	return c
}

// Handle is one event; it returns the notices it makes.
func (r *Rules) Handle(e Event) []Notice {
	if e.Type != "container" || e.Actor.ID == "" {
		return nil
	}
	t := e.When()
	c := r.get(e)
	switch e.Kind() {
	case "start":
		return r.start(c, t)
	case "kill":
		c.stopping = t
	case "oom":
		c.oom = true
	case "die":
		return r.die(c, e, t)
	case "health_status":
		return r.health(c, e.Health(), t)
	case "destroy":
		r.gone[c.name] = gone{imageID: c.imageID, open: c.open, at: t}
		delete(r.byID, c.id)
	}
	return nil
}

func (r *Rules) start(c *container, t time.Time) []Notice {
	c.running, c.startedAt, c.stopping, c.oom = true, t, time.Time{}, false
	c.crashes = within(c.crashes, t)
	info, ok := r.inspect(c.id)
	if ok {
		c.hasHealth = info.HasHealth
	}
	var out []Notice
	h, waiting := r.held[c.name]
	delete(r.held, c.name)
	restarted := waiting && !t.After(h.until)
	if waiting && !restarted {
		out = r.add(out, h.n) // too late for a restart: the stop as it was
	}
	if g, seen := r.gone[c.name]; seen && t.Sub(g.at) <= goneKeeps && c.imageID == "" {
		delete(r.gone, c.name)
		if c.open == "" {
			c.open = g.open // a recreated container carries its predecessor's problem
		}
		if ok && g.imageID != "" && info.ImageID != "" && g.imageID != info.ImageID {
			n := r.notice(Updated, c, t)
			n.OldImageID, n.NewImageID = shortImage(g.imageID), shortImage(info.ImageID)
			out = r.add(out, n)
			restarted = false // updated says it stopped and started
		}
	}
	if ok {
		c.imageID = info.ImageID
	}
	switch {
	case c.open == RestartLoop:
		c.loopQuietAt = t.Add(loopQuiet)
	case c.open == Crash || c.open == OOM:
		if c.hasHealth {
			c.waitHealthy = true
		} else {
			c.recoverAt = t.Add(stableAfter)
		}
	case restarted:
		n := r.notice(Restarted, c, t)
		n.RanFor, n.RanSeconds = h.n.RanFor, h.n.RanSeconds
		out = r.add(out, n)
	case len(c.crashes) == 0 && !updatedIn(out): // updated says it started
		out = r.add(out, r.notice(Started, c, t))
	}
	return out
}

func updatedIn(out []Notice) bool {
	for _, n := range out {
		if n.Event == Updated {
			return true
		}
	}
	return false
}

func (r *Rules) die(c *container, e Event, t time.Time) []Notice {
	ran := e.Ran()
	if ran == 0 && !c.startedAt.IsZero() {
		ran = t.Sub(c.startedAt)
	}
	c.running, c.recoverAt, c.waitHealthy = false, time.Time{}, false
	code := e.ExitCode()
	if c.beingStopped(t) {
		n := r.notice(Stopped, c, t)
		n.ExitCode, n.OnPurpose = &code, ptr(true)
		ranFor(&n, ran)
		if r.Enabled[Restarted] && c.name != "" {
			r.held[c.name] = held{n: n, until: t.Add(restartWindow)}
			return nil
		}
		return r.add(nil, n)
	}
	if code == 0 && !c.oom {
		n := r.notice(Stopped, c, t)
		n.ExitCode, n.OnPurpose = &code, ptr(false)
		ranFor(&n, ran)
		return r.add(nil, n)
	}
	kind := Crash
	if c.oom {
		kind = OOM
	}
	c.crashes = append(within(c.crashes, t), t)
	switch {
	case c.open == RestartLoop:
		return nil
	case len(c.crashes) >= loopCrashes && r.Enabled[RestartLoop]:
		c.open = RestartLoop
		n := r.notice(RestartLoop, c, t)
		n.Restarts, n.Window, n.ExitCode = len(c.crashes), Duration(loopWindow), &code
		return []Notice{n}
	case c.open == Crash || c.open == OOM:
		return nil // the same problem, still showing
	}
	n := r.notice(kind, c, t)
	n.ExitCode = &code
	ranFor(&n, ran)
	if kind == OOM {
		if info, ok := r.inspect(c.id); ok && info.MemoryLimit > 0 {
			n.MemoryLimit = Bytes(info.MemoryLimit)
		}
	}
	if !r.Enabled[kind] {
		return nil
	}
	c.open = kind
	return []Notice{n}
}

func (r *Rules) health(c *container, state string, t time.Time) []Notice {
	c.hasHealth = true
	if !c.running || c.beingStopped(t) {
		return nil // stopping: compose down sends an unhealthy on the way out
	}
	switch state {
	case "unhealthy":
		if c.open != "" || !r.Enabled[Unhealthy] {
			return nil
		}
		n := r.notice(Unhealthy, c, t)
		if info, ok := r.inspect(c.id); ok {
			n.HealthOutput = cut(strings.TrimSpace(info.HealthOutput), healthOutputMax)
		}
		c.open = Unhealthy
		return []Notice{n}
	case "healthy":
		if c.open == RestartLoop || c.open == "" || (c.open != Unhealthy && !c.waitHealthy) {
			return nil
		}
		c.waitHealthy = false
		return r.recovered(c, t, "healthy again")
	}
	return nil
}

// Tick is the passing of time: a crashed container still running after
// stableAfter has recovered; one in a restart loop that ran loopQuiet
// without crashing is out of it.
func (r *Rules) Tick(now time.Time) []Notice {
	var out []Notice
	for _, c := range r.byID {
		switch {
		case c.running && !c.recoverAt.IsZero() && !now.Before(c.recoverAt):
			c.recoverAt = time.Time{}
			out = append(out, r.recovered(c, now, "running again")...)
		case c.running && c.open == RestartLoop && !c.loopQuietAt.IsZero() && !now.Before(c.loopQuietAt):
			c.loopQuietAt, c.crashes = time.Time{}, nil
			out = append(out, r.recovered(c, now, "running again")...)
		}
	}
	for name, g := range r.gone {
		if now.Sub(g.at) > goneKeeps {
			delete(r.gone, name)
		}
	}
	return append(out, r.release(func(h held) bool { return now.After(h.until) })...)
}

// Release is every stop still waiting for its start, as it is: the
// companion is stopping.
func (r *Rules) Release() []Notice {
	return r.release(func(held) bool { return true })
}

// release sends the waiting stops that due says are due, oldest first.
func (r *Rules) release(due func(held) bool) []Notice {
	var ready []held
	for name, h := range r.held {
		if due(h) {
			ready = append(ready, h)
			delete(r.held, name)
		}
	}
	slices.SortFunc(ready, func(a, b held) int { return a.until.Compare(b.until) })
	var out []Notice
	for _, h := range ready {
		out = r.add(out, h.n)
	}
	return out
}

func (r *Rules) recovered(c *container, t time.Time, now string) []Notice {
	was := c.open
	c.open = ""
	if was == "" || !r.Enabled[Recovered] {
		return nil
	}
	n := r.notice(Recovered, c, t)
	n.Was, n.Now = was, now
	return []Notice{n}
}

func (r *Rules) notice(kind string, c *container, t time.Time) Notice {
	return Notice{Event: kind, Host: r.Host, Container: c.name, ContainerID: short(c.id), Image: c.image, Time: t.UTC().Format(time.RFC3339)}
}

// add appends n when its kind is on.
func (r *Rules) add(out []Notice, n Notice) []Notice {
	if r.Enabled[n.Event] {
		return append(out, n)
	}
	return out
}

func (r *Rules) inspect(id string) (Info, bool) {
	if r.Inspect == nil {
		return Info{}, false
	}
	return r.Inspect.Inspect(id)
}

// beingStopped: a kill since it started, at most stopKeeps ago (a kill -HUP
// that reloads it does not count for ever).
func (c *container) beingStopped(t time.Time) bool {
	return !c.stopping.IsZero() && t.Sub(c.stopping) <= stopKeeps
}

// within keeps the crashes of the last loopWindow.
func within(crashes []time.Time, t time.Time) []time.Time {
	keep := crashes[:0]
	for _, at := range crashes {
		if t.Sub(at) < loopWindow {
			keep = append(keep, at)
		}
	}
	return keep
}

func ranFor(n *Notice, d time.Duration) {
	if d <= 0 {
		return
	}
	s := int64(d / time.Second)
	n.RanFor, n.RanSeconds = Duration(d), &s
}

func shortImage(id string) string {
	return short(strings.TrimPrefix(id, "sha256:"))
}

func ptr[T any](v T) *T { return &v }
