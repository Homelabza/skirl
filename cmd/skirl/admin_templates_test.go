// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplateCommands(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	list := skirlCLI(t, dir, "", "template", "list").ok(t)
	for _, n := range []string{"alertmanager", "discord", "gitea", "github", "gitlab", "grafana", "slack"} {
		if !strings.Contains(list.stdout, n+" ") || !strings.Contains(list.stdout, "built in") {
			t.Fatalf("list: %s", list.stdout)
		}
	}
	// Parts from files, so templates can live in a repository.
	title := write("title.txt", "{{ .title }}")
	msg := write("message.txt", "{{ .message | trunc 50 }}\n")
	if r := skirlCLI(t, dir, "", "template", "set", "deploys", "--title", title, "--message", msg).ok(t); r.stdout != "template deploys created\n" {
		t.Fatalf("set: %+v", r)
	}
	show := skirlCLI(t, dir, "", "template", "show", "deploys").ok(t)
	if !strings.Contains(show.stdout, "title: '{{ .title }}'") || !strings.Contains(show.stdout, "message: |\n  {{ .message | trunc 50 }}") {
		t.Fatalf("show: %s", show.stdout)
	}
	// A whole file, here an ntfy one, replacing a built-in.
	ntfy := write("grafana.yml", "title: |\n  {{ .title }}\nmessage: |\n  {{ .message }}\n")
	if r := skirlCLI(t, dir, "", "template", "set", "grafana", "--file", ntfy).ok(t); r.stdout != "template grafana created\n" {
		t.Fatalf("set file: %+v", r)
	}
	if r := skirlCLI(t, dir, "", "template", "list").ok(t); !strings.Contains(r.stdout, "replaced by a custom one") || !strings.Contains(r.stdout, "custom, replaces the built-in") {
		t.Fatalf("list: %s", r.stdout)
	}
	if r := skirlCLI(t, dir, "", "template", "delete", "grafana").ok(t); r.stdout != "template grafana deleted; the built-in one is back\n" {
		t.Fatalf("delete: %+v", r)
	}
	// The built-in's source.
	if r := skirlCLI(t, dir, "", "template", "show", "github").ok(t); !strings.Contains(r.stdout, "X-GitHub-Event") {
		t.Fatalf("show built-in: %s", r.stdout)
	}
	// Refused: bad names, bad templates, nothing given, unknown names.
	bad := write("bad.txt", "{{ .a ")
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"set", "yes", "--title", title}, 2, "inline"},
		{[]string{"set", "Bad", "--title", title}, 2, "a name is"},
		{[]string{"set", "x", "--title", bad}, 1, "title: template error 40043"},
		{[]string{"set", "x"}, 2, "give --file"},
		{[]string{"set", "x", "--file", ntfy, "--title", title}, 2, "not both"},
		{[]string{"show", "nosuch"}, 1, "no template"},
		{[]string{"delete", "nosuch"}, 1, "no custom template"},
	} {
		r := skirlCLI(t, dir, "", append([]string{"template"}, c.args...)...)
		if r.code != c.code || !strings.Contains(r.stderr, c.want) {
			t.Errorf("%v: %d %q", c.args, r.code, r.stderr)
		}
	}
}

// docs/specs/SEC3.md, E: template set asks before it replaces one of your
// templates; --force replaces without asking; with nobody to ask (stdin
// not a terminal) it refuses unless --force is given. A built-in of that
// name is not asked about.
func TestTemplateSetAsksBeforeReplacing(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	first, second := write("a.txt", "{{ .first }}"), write("b.txt", "{{ .second }}")
	shows := func(want string) {
		t.Helper()
		if r := skirlCLI(t, dir, "", "template", "show", "deploys").ok(t); !strings.Contains(r.stdout, want) {
			t.Fatalf("show: %s, want %s", r.stdout, want)
		}
	}
	skirlCLI(t, dir, "", "template", "set", "deploys", "--title", first).ok(t)
	// Not a terminal (a script, a pipe, here a string), even with a yes
	// piped in: refused, nothing changed.
	for _, stdin := range []string{"", "y\n", "yes\n"} {
		r := skirlCLI(t, dir, stdin, "template", "set", "deploys", "--title", second)
		if r.code != 1 || !strings.Contains(r.stderr, "give --force to replace it") || r.stdout != "" {
			t.Errorf("stdin %q: %+v", stdin, r)
		}
	}
	shows(".first")
	// On a terminal: asked, and only a yes replaces it.
	ask := func(answer string) (cliRun, string) {
		var out, errb bytes.Buffer
		c := newConsole(strings.NewReader(""), &out, &errb, func(k string) string {
			if k == "SKIRL_DATA_DIR" {
				return dir
			}
			return ""
		})
		var asked string
		c.confirm = func(q string) (bool, error) {
			asked = q
			return askYes(strings.NewReader(answer), &errb, q)
		}
		code := c.runAdmin("template", []string{"set", "deploys", "--title", second})
		return cliRun{code, out.String(), errb.String()}, asked
	}
	for _, no := range []string{"\n", "n\n", "no\n", "yess\n", ""} {
		r, asked := ask(no)
		if r.code != 1 || !strings.Contains(asked, "Replace your template deploys (changed ") || !strings.Contains(r.stderr, "[y/N] ") ||
			!strings.Contains(r.stderr, "template deploys is as it was") {
			t.Errorf("answer %q: %+v, asked %q", no, r, asked)
		}
	}
	shows(".first")
	if r, _ := ask(" YES \n"); r.code != 0 || r.stdout != "template deploys replaced\n" {
		t.Errorf("yes: %+v", r)
	}
	shows(".second")
	// --force: replaced without asking, terminal or not.
	if r := skirlCLI(t, dir, "", "template", "set", "deploys", "--title", first, "--force"); r.code != 0 || r.stdout != "template deploys replaced\n" {
		t.Errorf("--force: %+v", r)
	}
	shows(".first")
	// A new name, or a built-in's: nothing to ask.
	if r := skirlCLI(t, dir, "", "template", "set", "grafana", "--title", first); r.code != 0 || r.stdout != "template grafana created\n" {
		t.Errorf("over a built-in: %+v", r)
	}
	// The help says so.
	if r := skirlCLI(t, dir, "", "template", "set", "-h").ok(t); !strings.Contains(r.stdout, "--force") || !strings.Contains(r.stdout, "asks on the terminal") {
		t.Errorf("help: %s", r.stdout)
	}
}
