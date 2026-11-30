// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What each recorded container should produce (docs/specs/T1c.md, section
// 2, and docs/specs/T2.md, section 4), as "kind" or "kind:detail", every
// kind on: a restart, a recreate and the daemon restarting are one message.
var wantAll = map[string][]string{
	"r-stop":      {"started", "stopped:on purpose"},
	"r-stopkill":  {"started", "stopped:on purpose"},
	"r-kill":      {"started", "stopped:on purpose"},
	"r-exit1":     {"started", "crash:1"},
	"r-exit0":     {"started", "stopped:by itself"},
	"r-oom":       {"started", "oom:137:16 MiB"},
	"r-unhealthy": {"started", "unhealthy"},
	"r-healthy":   {"started", "unhealthy", "recovered:unhealthy"},
	"r-loop":      {"started", "crash:3", "restart_loop:3"},
	"r-restart":   {"started", "restarted", "stopped:on purpose"},
	// compose: up, recreate with another image, down.
	"skirlres-worker-1": {"started", "stopped:on purpose"},
	"skirlres-web-1":    {"started", "updated", "stopped:on purpose"},
	// The daemon stopping its containers, then starting those with a policy.
	"always": {"restarted"}, "unless": {"restarted"}, "norestart": {"stopped:on purpose"},
}

// Every kind on but restarted, as EVENTS set before restarted existed: a
// stop and a start each, as before (nothing waits).
var wantWithoutRestarted = map[string][]string{
	"r-stop":            {"started", "stopped:on purpose"},
	"r-stopkill":        {"started", "stopped:on purpose"},
	"r-kill":            {"started", "stopped:on purpose"},
	"r-exit1":           {"started", "crash:1"},
	"r-exit0":           {"started", "stopped:by itself"},
	"r-oom":             {"started", "oom:137:16 MiB"},
	"r-unhealthy":       {"started", "unhealthy"},
	"r-healthy":         {"started", "unhealthy", "recovered:unhealthy"},
	"r-loop":            {"started", "crash:3", "restart_loop:3"},
	"r-restart":         {"started", "stopped:on purpose", "started", "stopped:on purpose"},
	"skirlres-worker-1": {"started", "stopped:on purpose"},
	"skirlres-web-1":    {"started", "stopped:on purpose", "updated", "stopped:on purpose"},
	"always":            {"stopped:on purpose", "started"}, "unless": {"stopped:on purpose", "started"}, "norestart": {"stopped:on purpose"},
}

// With the defaults, only these: no stop, compose down, recreate or daemon
// restart pages anyone.
var wantDefault = map[string][]string{
	"r-exit1":     {"crash:1"},
	"r-oom":       {"oom:137:16 MiB"},
	"r-unhealthy": {"unhealthy"},
	"r-healthy":   {"unhealthy", "recovered:unhealthy"},
	"r-loop":      {"crash:3", "restart_loop:3"},
}

// fakeInspect answers as the daemon did for the recorded containers.
type fakeInspect map[string]Info

func (f fakeInspect) Inspect(id string) (Info, bool) {
	for prefix, info := range f {
		if strings.HasPrefix(id, prefix) {
			return info, true
		}
	}
	return Info{ImageID: "sha256:same"}, true
}

var recorded = fakeInspect{
	"5f0817b2": {ImageID: "sha256:4bd7abff67b3541b9f2ff905196b1f29d204c167c238af6f05f49f2fb061788f", HasHealth: true},
	"84dc2649": {ImageID: "sha256:9a1e0c2b7f3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7", HasHealth: true},
	"70b2ece1": {ImageID: "sha256:4bd7abff67b3541b9f2ff905196b1f29d204c167c238af6f05f49f2fb061788f"},
	"68b97107": {MemoryLimit: 16 << 20},
}

func replay(t *testing.T, enabled []string, files ...string) map[string][]string {
	t.Helper()
	got := map[string][]string{}
	r := NewRules("test-host", enabled, recorded)
	var last time.Time
	note := func(ns []Notice) {
		for _, n := range ns {
			if n.Host != "test-host" || n.Container == "" || n.Time == "" {
				t.Errorf("incomplete notice %+v", n)
			}
			got[n.Container] = append(got[n.Container], describe(n))
		}
	}
	for _, name := range files {
		f, err := os.Open(filepath.Join("testdata", "events", name))
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
		for sc.Scan() {
			e, err := ParseEvent(sc.Bytes())
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			note(r.Tick(e.When()))
			note(r.Handle(e))
			last = e.When()
		}
		_ = f.Close()
		note(r.Tick(last.Add(time.Minute)))
	}
	return got
}

func describe(n Notice) string {
	switch n.Event {
	case Crash:
		return fmt.Sprintf("%s:%d", n.Event, *n.ExitCode)
	case OOM:
		return fmt.Sprintf("%s:%d%s", n.Event, *n.ExitCode, map[bool]string{true: ":" + n.MemoryLimit}[n.MemoryLimit != ""])
	case RestartLoop:
		return fmt.Sprintf("%s:%d", n.Event, n.Restarts)
	case Recovered:
		return n.Event + ":" + n.Was
	case Stopped:
		if *n.OnPurpose {
			return "stopped:on purpose"
		}
		return "stopped:by itself"
	}
	return n.Event
}

var allFiles = []string{"cases-api1.55.jsonl", "compose-api1.55.jsonl", "daemon-restart-api1.57.jsonl"}

func without(kinds []string, k string) []string {
	return slices.DeleteFunc(slices.Clone(kinds), func(x string) bool { return x == k })
}

func TestRulesRecordedEveryKind(t *testing.T) {
	expect(t, replay(t, Kinds, allFiles...), wantAll)
}

func TestRulesRecordedWithoutRestarted(t *testing.T) {
	expect(t, replay(t, without(Kinds, Restarted), allFiles...), wantWithoutRestarted)
}

// docker restart, a docker stop and a docker start 3 s later, docker
// compose restart of a project and of one service, then compose down and
// docker rm -f (testdata/events/restart-api1.55.jsonl, Docker Desktop
// 29.7.2).
func TestRulesRecordedRestarts(t *testing.T) {
	expect(t, replay(t, Kinds, "restart-api1.55.jsonl"), map[string][]string{
		"r2-restart":        {"started", "restarted", "stopped:on purpose"},
		"r2-stopstart":      {"started", "restarted", "stopped:on purpose"},
		"skirlres-web-1":    {"started", "restarted", "restarted", "stopped:on purpose"},
		"skirlres-worker-1": {"started", "restarted", "stopped:on purpose"},
	})
	expect(t, replay(t, without(Kinds, Restarted), "restart-api1.55.jsonl"), map[string][]string{
		"r2-restart":        {"started", "stopped:on purpose", "started", "stopped:on purpose"},
		"r2-stopstart":      {"started", "stopped:on purpose", "started", "stopped:on purpose"},
		"skirlres-web-1":    {"started", "stopped:on purpose", "started", "stopped:on purpose", "started", "stopped:on purpose"},
		"skirlres-worker-1": {"started", "stopped:on purpose", "started", "stopped:on purpose"},
	})
	// Only restarted on: the restarts, and not the stops at the end.
	expect(t, replay(t, []string{Restarted}, "restart-api1.55.jsonl"), map[string][]string{
		"r2-restart": {"restarted"}, "r2-stopstart": {"restarted"}, "skirlres-web-1": {"restarted", "restarted"}, "skirlres-worker-1": {"restarted"},
	})
	if got := replay(t, DefaultKinds, "restart-api1.55.jsonl"); len(got) != 0 {
		t.Errorf("with the defaults: %v, want nothing", got)
	}
}

func expect(t *testing.T, got, wantByName map[string][]string) {
	t.Helper()
	for name, want := range wantByName {
		if !slices.Equal(got[name], want) {
			t.Errorf("%s: %v, want %v", name, got[name], want)
		}
	}
	for name := range got {
		if _, ok := wantByName[name]; !ok {
			t.Errorf("%s: %v, want nothing", name, got[name])
		}
	}
}

func TestRulesRecordedDefaults(t *testing.T) {
	got := replay(t, DefaultKinds, allFiles...)
	if len(got) != len(wantDefault) {
		t.Errorf("messages for %d containers, want %d: %v", len(got), len(wantDefault), got)
	}
	for name, want := range wantDefault {
		if !slices.Equal(got[name], want) {
			t.Errorf("%s: %v, want %v", name, got[name], want)
		}
	}
}

// An older API version (1.41, Docker 20.10) writes the same events with the
// deprecated fields beside them: the same messages.
func TestRulesRecordedAPI141(t *testing.T) {
	a := replay(t, Kinds, "cases-api1.41.jsonl")
	b := replay(t, Kinds, "cases-api1.55.jsonl")
	for name, want := range b {
		if !slices.Equal(a[name], want) {
			t.Errorf("%s at 1.41: %v, at 1.55 %v", name, a[name], want)
		}
	}
}

// A synthetic stream, for what the recordings leave out.
type script struct {
	t   *testing.T
	r   *Rules
	now time.Time
	out []string
}

func newScript(t *testing.T, in Inspector) *script {
	return &script{t: t, r: NewRules("h", Kinds, in), now: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)}
}

func (s *script) ev(name, action string, attrs ...string) {
	s.t.Helper()
	s.evID(name+strings.Repeat("0", 64-len(name)), name, action, attrs...)
}

func (s *script) evID(id, name, action string, attrs ...string) {
	s.t.Helper()
	e := Event{Type: "container", Action: action, TimeNano: s.now.UnixNano()}
	e.Actor.ID = id
	e.Actor.Attributes = map[string]string{"name": name, "image": "app:1"}
	for i := 0; i+1 < len(attrs); i += 2 {
		e.Actor.Attributes[attrs[i]] = attrs[i+1]
	}
	for _, n := range s.r.Tick(s.now) {
		s.out = append(s.out, describe(n))
	}
	for _, n := range s.r.Handle(e) {
		s.out = append(s.out, describe(n))
	}
}

func (s *script) wait(d time.Duration) {
	s.now = s.now.Add(d)
	for _, n := range s.r.Tick(s.now) {
		s.out = append(s.out, describe(n))
	}
}

func (s *script) want(want ...string) {
	s.t.Helper()
	if !slices.Equal(s.out, want) {
		s.t.Errorf("%v, want %v", s.out, want)
	}
	s.out = nil
}

func TestCrashThenHealthyRestartIsOneResolvedMessage(t *testing.T) {
	s := newScript(t, fakeInspect{})
	s.ev("app", "start")
	s.want("started")
	s.wait(time.Hour)
	s.ev("app", "die", "exitCode", "1")
	s.wait(time.Second)
	s.ev("app", "start")
	s.wait(5 * time.Second)
	s.want("crash:1") // not yet: it has to stay up
	s.wait(6 * time.Second)
	s.want("recovered:crash")
}

func TestCrashWithHealthCheckRecoversWhenHealthy(t *testing.T) {
	s := newScript(t, fakeInspect{"app": {HasHealth: true}})
	s.ev("app", "start")
	s.ev("app", "die", "exitCode", "2")
	s.ev("app", "start")
	s.wait(30 * time.Second)
	s.want("started", "crash:2")
	s.ev("app", "health_status: healthy")
	s.want("recovered:crash")
}

func TestRestartLoopIsOneMessageUntilStable(t *testing.T) {
	s := newScript(t, fakeInspect{})
	s.ev("app", "start")
	for range 6 {
		s.wait(2 * time.Second)
		s.ev("app", "die", "exitCode", "1")
		s.ev("app", "start")
	}
	s.want("started", "crash:1", "restart_loop:3")
	s.wait(9 * time.Minute)
	s.ev("app", "die", "exitCode", "1") // still looping: quiet
	s.ev("app", "start")
	s.wait(9 * time.Minute)
	s.want()
	s.wait(2 * time.Minute) // ten minutes up since the last start
	s.want("recovered:restart_loop")
	// Stable, then it starts looping again: a new message.
	s.wait(time.Hour)
	for range 3 {
		s.ev("app", "die", "exitCode", "1")
		s.ev("app", "start")
		s.wait(time.Second)
	}
	s.want("crash:1", "restart_loop:3")
}

func TestUnhealthyWhileStoppingIsIgnored(t *testing.T) {
	s := newScript(t, fakeInspect{})
	s.ev("app", "start")
	s.ev("app", "kill", "signal", "15")
	s.ev("app", "health_status: unhealthy")
	s.ev("app", "die", "exitCode", "0")
	s.wait(restartWindow + time.Second) // no start: a stop
	s.want("started", "stopped:on purpose")
}

func TestReloadSignalExpires(t *testing.T) {
	s := newScript(t, fakeInspect{})
	s.ev("app", "start")
	s.ev("app", "kill", "signal", "1") // a reload; it keeps running
	s.wait(time.Hour)
	s.ev("app", "die", "exitCode", "1")
	s.want("started", "crash:1")
}

// Compose recreates a crashed container (a new ID, the same name): when
// the new one runs, the crash it replaced is resolved.
func TestRecreatedContainerKeepsItsProblem(t *testing.T) {
	old, nu := strings.Repeat("a", 64), strings.Repeat("b", 64)
	s := newScript(t, fakeInspect{"a": {ImageID: "sha256:1"}, "b": {ImageID: "sha256:1"}})
	s.evID(old, "app", "start")
	s.evID(old, "app", "die", "exitCode", "1")
	s.evID(nu, "1a2b3c_app", "create") // under a temporary name…
	s.evID(old, "app", "destroy")
	s.evID(nu, "app", "rename") // …then renamed, and started
	s.evID(nu, "app", "start")
	s.wait(11 * time.Second)
	s.want("started", "crash:1", "recovered:crash")
}

func TestHealthOutputIsCut(t *testing.T) {
	long := strings.Repeat("x", 1000)
	s := newScript(t, fakeInspect{"app": {HealthOutput: long + "\n"}})
	s.ev("app", "start")
	s.out = nil
	ns := s.r.Handle(Event{Type: "container", Action: "health_status: unhealthy", TimeNano: s.now.UnixNano(), Actor: struct {
		ID         string            `json:"ID"`
		Attributes map[string]string `json:"Attributes"`
	}{ID: "app" + strings.Repeat("0", 61), Attributes: map[string]string{"name": "app"}}})
	if len(ns) != 1 || len([]rune(ns[0].HealthOutput)) != healthOutputMax+1 {
		t.Fatalf("%+v", ns)
	}
}

func TestDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		4 * time.Second: "4 seconds", 192 * time.Second: "3 minutes 12 seconds", 3 * time.Minute: "3 minutes",
		2*time.Hour + 5*time.Minute: "2 hours 5 minutes", 76 * time.Hour: "3 days 4 hours", time.Second: "1 second",
	} {
		if got := Duration(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
	if Bytes(16<<20) != "16 MiB" || Bytes(2<<30) != "2 GiB" || Bytes(1536<<20) != "1.5 GiB" {
		t.Error(Bytes(16<<20), Bytes(2<<30), Bytes(1536<<20))
	}
}

// docs/specs/T2.md, section 4: a stop on purpose and a start within
// restartWindow are one restarted; a stop with no start in time is sent as
// it is once the window is over; the companion stopping sends what waits.
func TestRestartIsOneMessage(t *testing.T) {
	s := newScript(t, nil)
	s.ev("app", "start")
	s.want("started")
	s.wait(time.Minute)
	s.ev("app", "kill", "signal", "15")
	s.ev("app", "die", "exitCode", "0")
	s.want()
	s.wait(3 * time.Second)
	s.ev("app", "start")
	s.want("restarted")

	s.wait(time.Minute)
	s.ev("app", "kill", "signal", "15")
	s.ev("app", "die", "exitCode", "0")
	s.wait(restartWindow - time.Second)
	s.want()
	s.wait(2 * time.Second)
	s.want("stopped:on purpose")
	s.wait(time.Minute)
	s.ev("app", "start")
	s.want("started")

	s.ev("app", "kill", "signal", "15")
	s.ev("app", "die", "exitCode", "0")
	for _, n := range s.r.Release() {
		s.out = append(s.out, describe(n))
	}
	s.want("stopped:on purpose")
	if len(s.r.Release()) != 0 {
		t.Error("released twice")
	}
}

// A crash is never a restart: restarted is for stops someone asked for.
func TestCrashThenStartIsNotARestart(t *testing.T) {
	s := newScript(t, nil)
	s.ev("app", "start")
	s.ev("app", "die", "exitCode", "1")
	s.wait(time.Second)
	s.ev("app", "start")
	s.wait(stableAfter + time.Second)
	s.want("started", "crash:1", "recovered:crash")
}
