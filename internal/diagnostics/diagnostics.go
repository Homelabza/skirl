// SPDX-License-Identifier: AGPL-3.0-only

// Package diagnostics runs the server-side checks of the Diagnostics page
// (docs/specs/M5.md, section 3): database, trusted proxies, push keys, push
// services, devices and recent deliveries. The connection checks run in the admin's
// browser instead; see web/src/setup.
package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/time/rate"

	"github.com/homelabza/skirl/internal/store"
)

// Check statuses.
const (
	Pass    = "pass"
	Warn    = "warn"
	Fail    = "fail"
	Skipped = "skipped"
)

// CheckTimeout bounds each check: none may hang.
const CheckTimeout = 5 * time.Second

// KeyLast is the setting holding the last run, as JSON.
const KeyLast = "diagnostics.last"

var (
	// ErrRunning: a run is in progress.
	ErrRunning = errors.New("the checks are already running")
	// ErrTooMany: more than six runs a minute.
	ErrTooMany = errors.New("too many runs")
)

// Service is one push service's result in push-reach.
type Service struct {
	Host    string `json:"host"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Problem string `json:"problem,omitempty"`
	// NotChecked: a run nobody asked for left it out, as no device uses it.
	NotChecked bool `json:"not_checked,omitempty"`
}

// Check is one result: what was found, and for a warning or failure what
// it means in practice and how to fix it.
type Check struct {
	ID       string            `json:"id"`
	Status   string            `json:"status"`
	Found    string            `json:"found"`
	Means    string            `json:"means,omitempty"`
	Fix      string            `json:"fix,omitempty"`
	Detail   map[string]string `json:"detail,omitempty"`
	Services []Service         `json:"services,omitempty"`
	Counts   map[string]int    `json:"counts,omitempty"`
	// Link is the app's page that shows what was found, if there is one.
	Link *Link `json:"link,omitempty"`
}

// Link is a page of the app: its words, and its path.
type Link struct {
	Label string `json:"label"`
	To    string `json:"to"`
}

// Run is one run of every check.
type Run struct {
	At     int64   `json:"at"`
	Checks []Check `json:"checks"`
}

// Scope says who wanted a run, which decides the push services it tries.
type Scope int

const (
	// Asked: an admin asked (Check again, the wizard): every push
	// service is tried, as README.md's Privacy section says.
	Asked Scope = iota
	// Unattended: nobody asked (the schedule, or a page that found the
	// result old). Only the push services this server's devices use are
	// tried: those it contacts anyway to send to them, so a server nobody
	// looks at opens no connection to anyone new.
	Unattended
)

// Config wires the checks.
type Config struct {
	Store       store.Store
	WorkspaceID int64
	// Engine and Location describe the database ("SQLite", the file).
	Engine, Location string
	// Reach opens a connection to a push service; nil when push is off
	// (push-reach is then skipped).
	Reach func(ctx context.Context, host string) error
	// ReachError words a Reach error for people.
	ReachError func(error) string
	Hosts      []string
	// CheckKeys reports whether the push key pair is in place.
	CheckKeys func(ctx context.Context) error
	// Private, if set, says what in the data directory other users can
	// read ("" when nothing): the database check then warns (SEC2 DATA3).
	Private func() string
	// WorkerBuild is the build every device's service worker should be
	// (webui.Build); "" when it is not known.
	WorkerBuild string
	// PreviousKey, if set, is the push key that was replaced, while
	// devices are on it ("" for none): the device list marks them.
	PreviousKey func() string
	// Proxy reads the proxy setting now (trusted-proxies); nil skips the
	// check.
	Proxy func() ProxyTrust
	// Refusals lists the admins' tokens and passwords refused on topics
	// members run (admin-sends, SEC3 AUTHZ6); nil skips the check.
	Refusals func() []Refusal
	// Requests is what the request limit refused in the last hour
	// (requests, RC6); nil skips the check.
	Requests func() RequestRefusals
	Now      func() time.Time
	// Done, if set, is called after every stored run (the API tells the
	// admins' pages, docs/specs/T1a.md, section 3).
	Done func(Run)
	// Log, if set, gets what a run nobody waits for has to say.
	Log interface{ Warn(msg string, args ...any) }
}

// Runner runs the checks, one run at a time and at most six a minute.
type Runner struct {
	cfg     Config
	busy    sync.Mutex
	running atomic.Bool
	limit   *rate.Limiter
	kick    chan struct{}
}

// New returns a Runner.
func New(cfg Config) *Runner {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.ReachError == nil {
		cfg.ReachError = func(error) string { return "the connection failed" }
	}
	return &Runner{cfg: cfg, limit: rate.NewLimiter(rate.Every(10*time.Second), 6), kick: make(chan struct{}, 1)}
}

// Running reports whether a run is in progress.
func (r *Runner) Running() bool { return r.running.Load() }

// Run runs every check, stores the result as the last run and returns it.
func (r *Runner) Run(ctx context.Context, scope Scope) (Run, error) {
	return r.run(ctx, scope, nil)
}

// run is Run, calling started (if set) once the run is under way.
func (r *Runner) run(ctx context.Context, scope Scope, started func()) (Run, error) {
	if !r.busy.TryLock() {
		return Run{}, ErrRunning
	}
	defer r.busy.Unlock()
	if !r.limit.AllowN(r.cfg.Now(), 1) {
		return Run{}, ErrTooMany
	}
	r.running.Store(true)
	defer r.running.Store(false)
	if started != nil {
		started()
	}
	run := Run{At: r.cfg.Now().Unix()}
	for _, s := range r.steps(scope) {
		run.Checks = append(run.Checks, s.check(ctx))
	}
	b, err := json.Marshal(run)
	if err != nil {
		return Run{}, err
	}
	if err := r.cfg.Store.SetSetting(ctx, r.cfg.WorkspaceID, KeyLast, string(b)); err != nil {
		return Run{}, fmt.Errorf("storing the run: %w", err)
	}
	if r.cfg.Done != nil {
		r.cfg.Done(run)
	}
	return run, nil
}

// Last returns the stored last run, or nil if there is none.
func (r *Runner) Last(ctx context.Context) (*Run, error) {
	rows, err := r.cfg.Store.Settings(ctx, r.cfg.WorkspaceID, KeyLast)
	if err != nil {
		return nil, err
	}
	s := rows[KeyLast]
	if s == "" {
		return nil, nil
	}
	var run Run
	if err := json.Unmarshal([]byte(s), &run); err != nil {
		return nil, nil // an unreadable run is as good as none
	}
	return &run, nil
}

// writeTestKey is the setting the database check writes and reads back.
const writeTestKey = "diagnostics.write_test"

func (r *Runner) database(ctx context.Context) Check {
	c := Check{ID: "database", Detail: map[string]string{"engine": r.cfg.Engine, "location": r.cfg.Location}}
	want := strconv.FormatInt(r.cfg.Now().UnixNano(), 10)
	err := r.cfg.Store.SetSetting(ctx, r.cfg.WorkspaceID, writeTestKey, want)
	var got string
	if err == nil {
		var rows map[string]string
		rows, err = r.cfg.Store.Settings(ctx, r.cfg.WorkspaceID, writeTestKey)
		got = rows[writeTestKey]
	}
	switch {
	case err != nil:
		c.Status, c.Found = Fail, fmt.Sprintf("Writing to the %s database at %s failed.", r.cfg.Engine, r.cfg.Location)
	case got != want:
		err = errors.New("read back a different value")
		c.Status, c.Found = Fail, fmt.Sprintf("The %s database at %s did not return what was written.", r.cfg.Engine, r.cfg.Location)
	default:
		c.Status, c.Found = Pass, fmt.Sprintf("%s at %s: a write and a read worked.", r.cfg.Engine, r.cfg.Location)
	}
	if err != nil {
		c.Means = "Nothing can be stored: messages, sign-ins and settings fail."
		c.Fix = "Check that the data directory's disk has free space and that Skirl may write to it, then restart Skirl."
		return c
	}
	if r.cfg.Private != nil {
		if open := r.cfg.Private(); open != "" {
			c.Status, c.Found = Warn, c.Found+" "+open
			c.Means = "Other users on this machine, or anything that can read the volume, can read every message, the password hashes, the push keys and the files. Skirl tightens this at each start, and could not."
			c.Fix = "Make the data directory and everything in it belong to the user Skirl runs as (65532 in the image), or make it readable by its owner only yourself, then restart Skirl."
		}
	}
	return c
}

func (r *Runner) pushKeys(ctx context.Context) Check {
	c := Check{ID: "push-keys"}
	err := r.cfg.CheckKeys(ctx)
	if err == nil {
		c.Status, c.Found = Pass, "The push key pair is in place."
		c.Found += r.keyMoves(ctx)
		return c
	}
	c.Status, c.Found = Fail, capitalise(err.Error())+"."
	c.Means = "Browsers cannot turn notifications on, and devices already on get nothing."
	c.Fix = "Restart Skirl: it creates a missing pair and corrects a stale public key. A new pair means every device has to turn notifications on again."
	return c
}

// keyMoves says, after the pair was replaced (SEC3 DEV3), how many devices
// are still on the old one: each moves with its next notification, or
// when Skirl is opened on it, and the old pair goes once none is left.
func (r *Runner) keyMoves(ctx context.Context) string {
	rows, err := r.cfg.Store.Settings(ctx, r.cfg.WorkspaceID, "push.vapid_")
	if err != nil || rows[store.SettingPushPreviousPublic] == "" {
		return ""
	}
	n, err := r.cfg.Store.DevicesOnKey(ctx, r.cfg.WorkspaceID, rows[store.SettingPushPreviousPublic])
	if err != nil || n == 0 {
		return ""
	}
	return fmt.Sprintf(" It was replaced; %s to move to the new one, which %s with the next notification or when Skirl is opened there.",
		plural(n, "device has", "devices have"), map[bool]string{true: "it does", false: "each does"}[n == 1])
}

// serviceNames say which devices use each push service.
var serviceNames = map[string]string{
	"fcm.googleapis.com":                "Google (Chrome, Android)",
	"updates.push.services.mozilla.com": "Mozilla (Firefox)",
	"web.push.apple.com":                "Apple (Safari, iPhone, iPad)",
}

func (r *Runner) pushReach(ctx context.Context, scope Scope) Check {
	c := Check{ID: "push-reach"}
	if r.cfg.Reach == nil {
		c.Status, c.Found = Skipped, "Web push is off on this server."
		return c
	}
	try := map[string]bool{}
	for _, host := range r.cfg.Hosts {
		try[host] = scope == Asked
	}
	if scope == Unattended {
		used, err := r.hostsInUse(ctx)
		if err != nil {
			c.Status, c.Found = Fail, "The device list could not be read."
			return c
		}
		for host := range used {
			if _, ok := try[host]; ok {
				try[host] = true
			}
		}
	}
	c.Services = make([]Service, len(r.cfg.Hosts))
	var wg sync.WaitGroup
	for i, host := range r.cfg.Hosts {
		s := Service{Host: host, Name: serviceNames[host]}
		if s.Name == "" {
			s.Name = host
		}
		if !try[host] {
			s.NotChecked = true
			c.Services[i] = s
			continue
		}
		wg.Go(func() {
			if err := r.cfg.Reach(ctx, host); err != nil {
				s.Problem = r.cfg.ReachError(err)
			} else {
				s.OK = true
			}
			c.Services[i] = s
		})
	}
	wg.Wait()
	var down []Service
	tried := 0
	for _, s := range c.Services {
		if s.NotChecked {
			continue
		}
		tried++
		if !s.OK {
			down = append(down, s)
		}
	}
	switch {
	case tried == 0:
		c.Status, c.Found = Skipped, "No device uses a push service yet. Check again to try Google, Mozilla and Apple."
		return c
	case len(down) == 0 && tried < len(c.Services):
		c.Status, c.Found = Pass, "The push services your devices use answer. Check again to try the others too."
		return c
	case len(down) == 0:
		c.Status, c.Found = Pass, "Every push service answers: Google, Mozilla and Apple."
		return c
	case len(down) == tried && tried == len(c.Services):
		c.Status, c.Found = Fail, "No push service can be reached from this server."
		c.Means = "No phone or desktop gets notifications."
	case len(down) == tried:
		c.Status, c.Found = Fail, "No push service your devices use can be reached from this server."
		c.Means = "No phone or desktop gets notifications."
	default:
		c.Status = Warn
		c.Found = fmt.Sprintf("%s cannot be reached: %s.", down[0].Name, down[0].Problem)
		if len(down) > 1 {
			c.Found = fmt.Sprintf("%d push services cannot be reached.", len(down))
		}
		c.Means = "Devices that use them get no notifications."
	}
	hosts := ""
	for i, s := range down {
		if i > 0 {
			hosts += ", "
		}
		hosts += s.Host
	}
	c.Fix = "Allow outgoing HTTPS (TCP port 443) from this server to " + hosts + "."
	return c
}

// hostsInUse are the push services' hosts of the stored devices.
func (r *Runner) hostsInUse(ctx context.Context) (map[string]bool, error) {
	devices, err := r.cfg.Store.AllDevices(ctx, r.cfg.WorkspaceID)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, d := range devices {
		if u, err := url.Parse(d.Endpoint); err == nil && u.Host != "" {
			used[strings.ToLower(u.Hostname())] = true
		}
	}
	return used, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func capitalise(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
