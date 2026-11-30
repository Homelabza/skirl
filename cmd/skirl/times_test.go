// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// goStyleTime is a time as Go writes it ("1m0s", "10m0s", "500ms", "5s",
// "1h30m") or a short form of it ("10m", "30d"): web/src/lib/duration.ts's
// GO_STYLE_TIME, which the app's pages and Help never show either.
var goStyleTime = regexp.MustCompile(`\b\d+(?:\.\d+)?(?:ns|us|µs|μs|ms|s|m|h|d)(?:\d+(?:\.\d+)?(?:ns|us|µs|μs|ms|s|m|h))*\b`)

// No command prints a time as Go writes it: its help, its flags' defaults
// and what it prints (RC1, the owner's review of PR 31, item 4). They take
// both: "--timeout 5s" and "--expires 12h" as before, "--timeout '5 seconds'"
// and "--expires '12 hours'" as people write them.
func TestCommandsWriteTimesAsPeopleDo(t *testing.T) {
	if !goStyleTime.MatchString("(default 5s)") || !goStyleTime.MatchString("30d") || goStyleTime.MatchString("5 seconds") {
		t.Fatal("goStyleTime does not tell Go's forms from people's")
	}
	dir := t.TempDir()
	skirlCLI(t, dir, "ops-password\n", "user", "add", "--admin", "ops", "--password-stdin").ok(t)
	st, ws := openData(t, dir)
	if _, _, err := st.CreateTopic(context.Background(), store.Topic{WorkspaceID: ws, Name: "backups", RetentionDays: 30, CreatedAt: 1}, 0); err != nil {
		t.Fatal(err)
	}

	runs := [][]string{{}, {"help"}, {"version"}, {"serve", "-h"}, {"backup", "-h"}, {"restore", "-h"}, {"health", "-h"},
		{"user", "-h"}, {"token", "-h"}, {"topic", "-h"}, {"template", "-h"}}
	names := make([]string, 0, len(adminCommands))
	for name := range adminCommands {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		runs = append(runs, append(strings.Fields(name), "-h"))
	}
	runs = append(runs,
		[]string{"token", "create", "ops", "--name", "ci", "--publish", "--expires", "12 hours"},
		[]string{"token", "create", "ops", "--name", "ci", "--publish", "--expires", "12"},
		[]string{"token", "list"},
		[]string{"topic", "list"},
		[]string{"topic", "set", "backups", "--retention-days", "1"},
		[]string{"topic", "list"},
		[]string{"health", "--listen", "127.0.0.1:1", "--timeout", "nope"},
	)
	var all strings.Builder
	for _, args := range runs {
		r := skirlCLI(t, dir, "", args...)
		out := r.stdout + r.stderr
		all.WriteString(out)
		if m := goStyleTime.FindString(out); m != "" {
			t.Errorf("skirl %s prints %q:\n%s", strings.Join(args, " "), m, out)
		}
	}
	for _, want := range []string{"(default 5 seconds)", "such as 12 hours or 30 days", "30 days", "retention 1 day\n", "12 hours or 30 days"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("the commands never say %q", want)
		}
	}
}

// --timeout takes a time as people write it and as Go does.
func TestHealthTimeoutAsPeopleWriteIt(t *testing.T) {
	for in, want := range map[string]time.Duration{"5 seconds": 5 * time.Second, "5s": 5 * time.Second, "500 ms": 500 * time.Millisecond, "1m0s": time.Minute} {
		fs, _, timeout := healthFlagSet(func(string) string { return "" })
		if err := fs.Parse([]string{"--timeout", in}); err != nil || *timeout != want {
			t.Errorf("--timeout %q: %v, %v", in, *timeout, err)
		}
	}
	fs, _, timeout := healthFlagSet(func(string) string { return "" })
	if err := fs.Parse(nil); err != nil || *timeout != 5*time.Second || fs.Lookup("timeout").DefValue != "5 seconds" {
		t.Errorf("default %v, shown %q", *timeout, fs.Lookup("timeout").DefValue)
	}
	if err := fs.Parse([]string{"--timeout", "5"}); err == nil {
		t.Error("--timeout 5, without a unit, taken")
	}
}
