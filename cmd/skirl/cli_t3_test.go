// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// docs/specs/T3.md, item 14: skirl user add follows "New people may create
// topics", and --can-create-topics overrides it either way.
func TestUserAddFollowsNewPeopleMayCreateTopics(t *testing.T) {
	dir := t.TempDir()
	skirlCLI(t, dir, "ops-password\n", "user", "add", "--admin", "ops", "--password-stdin").ok(t)
	st, ws := openData(t, dir)
	ctx := context.Background()
	creates := func(name string) bool {
		t.Helper()
		u, err := st.UserByName(ctx, ws, name)
		if err != nil {
			t.Fatal(err)
		}
		return u.CanCreateTopics
	}
	setting := func(v string) {
		t.Helper()
		if err := st.SetSetting(ctx, ws, settings.KeyDefaultCanCreate, v); err != nil {
			t.Fatal(err)
		}
	}

	skirlCLI(t, dir, "ann-password\n", "user", "add", "ann", "--password-stdin").ok(t)
	if !creates("ann") {
		t.Error("ann: the setting's default is on, she may not create topics")
	}
	setting("false")
	skirlCLI(t, dir, "ben-password\n", "user", "add", "ben", "--password-stdin").ok(t)
	if creates("ben") {
		t.Error("ben: the setting is off, he may create topics")
	}
	skirlCLI(t, dir, "cat-password\n", "user", "add", "cat", "--password-stdin", "--can-create-topics").ok(t)
	if !creates("cat") {
		t.Error("cat: --can-create-topics, the setting off: she may not")
	}
	skirlCLI(t, dir, "dan-password\n", "user", "add", "--can-create-topics=true", "dan", "--password-stdin").ok(t)
	if !creates("dan") {
		t.Error("dan: --can-create-topics=true, the setting off: he may not")
	}
	setting("true")
	skirlCLI(t, dir, "eve-password\n", "user", "add", "eve", "--password-stdin", "--can-create-topics=false").ok(t)
	if creates("eve") {
		t.Error("eve: --can-create-topics=false, the setting on: she may")
	}
	if r := skirlCLI(t, dir, "fay-password\n", "user", "add", "fay", "--password-stdin", "--can-create-topics=perhaps"); r.code != 2 || !strings.Contains(r.stderr, "true or false") {
		t.Errorf("--can-create-topics=perhaps: %+v", r)
	}
}

// docs/specs/T3.md, item 16: --retention-days 0 is refused, not ignored.
func TestTopicSetRetentionZeroIsRefused(t *testing.T) {
	dir := t.TempDir()
	st, ws := openData(t, dir)
	ctx := context.Background()
	if _, _, err := st.CreateTopic(ctx, store.Topic{WorkspaceID: ws, Name: "t", CreatedAt: 1, RetentionDays: 30}, 0); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"topic", "set", "t", "--retention-days", "0"},
		{"topic", "set", "t", "--retention-days=0", "--visibility", "public_read"},
		{"topic", "set", "t", "--retention-days", "3651"},
		{"topic", "set", "t", "--retention-days", "-1"},
	} {
		r := skirlCLI(t, dir, "", args...)
		if r.code == 0 || !strings.Contains(r.stderr, "1 to 3650") {
			t.Errorf("%q: %+v", args, r)
		}
	}
	if tp, _ := st.TopicByName(ctx, ws, "t"); tp.RetentionDays != 30 || tp.Visibility != store.VisibilityPrivate {
		t.Errorf("the topic changed: %+v", tp)
	}
	skirlCLI(t, dir, "", "topic", "set", "t", "--retention-days", "1").ok(t)
}

// docs/specs/T3.md, item 15: -h and --help work on every command and
// subcommand, exit 0 and print that command's usage.
func TestHelpFlagOnEveryCommand(t *testing.T) {
	cmds := [][]string{{"serve"}, {"backup"}, {"restore"}, {"health"}, {"version"}, {"help"},
		{"user"}, {"token"}, {"topic"}, {"template"}}
	names := make([]string, 0, len(adminCommands))
	for name := range adminCommands {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		cmds = append(cmds, strings.Fields(name))
		if h, ok := adminHelp[name]; !ok || h.text == "" {
			t.Errorf("skirl %s has no help: add it to adminHelp", name)
		}
	}
	if len(adminHelp) != len(adminCommands) {
		t.Errorf("adminHelp has %d commands, adminCommands %d", len(adminHelp), len(adminCommands))
	}
	for _, cmd := range cmds {
		for _, h := range []string{"-h", "--help", "-help"} {
			args := append(slices.Clone(cmd), h)
			r := skirlCLI(t, t.TempDir(), "", args...)
			want := "Usage: skirl " + strings.Join(cmd, " ")
			if cmd[0] == "help" || len(cmd) == 1 && adminGroup(cmd[0]) {
				want = "skirl "
			}
			if r.code != 0 || !strings.Contains(r.stdout, want) || strings.Contains(r.stdout+r.stderr, "help requested") {
				t.Errorf("skirl %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), r.code, r.stdout, r.stderr)
			}
		}
	}
	// A subcommand's help names its own flags, and not a mistyped command.
	if r := skirlCLI(t, t.TempDir(), "", "user", "add", "-h"); !strings.Contains(r.stdout, "--password-stdin") || !strings.Contains(r.stdout, "--can-create-topics") {
		t.Errorf("user add -h: %s", r.stdout)
	}
	if r := skirlCLI(t, t.TempDir(), "", "user", "rename", "-h"); r.code != 2 || !strings.Contains(r.stderr, "unknown command") {
		t.Errorf("user rename -h: %+v", r)
	}
	// Help asked for after arguments, too.
	if r := skirlCLI(t, t.TempDir(), "", "token", "create", "ann", "--name", "x", "--help"); r.code != 0 || !strings.Contains(r.stdout, "Usage: skirl token create") {
		t.Errorf("token create … --help: %+v", r)
	}
}

func adminGroup(s string) bool { return s == "user" || s == "token" || s == "topic" || s == "template" }
