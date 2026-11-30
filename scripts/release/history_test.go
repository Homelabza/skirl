// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The public repository starts from one commit of the finished tree
// (docs/specs/RC1.md, section 6): no earlier commit, no tag and no pull
// request behind it. What this script reads from git must answer right
// there: the version a build is called, the commit and time it is stamped
// with, and the version check of the first pull request made after it.
func TestAOneCommitRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	// This test's git alone: nobody's configuration, hooks or signing.
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "Skirl", "GIT_AUTHOR_EMAIL": "skirl@example.com",
		"GIT_COMMITTER_NAME": "Skirl", "GIT_COMMITTER_EMAIL": "skirl@example.com",
		"SKIRL_COMMIT": "", "SOURCE_DATE_EPOCH": "",
	} {
		t.Setenv(k, v)
	}
	t.Chdir(t.TempDir())
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	version := func(want string) {
		t.Helper()
		if v, err := BuildVersion(); err != nil || v != want {
			t.Errorf("BuildVersion: %q %v, want %q", v, err, want)
		}
	}

	write("VERSION", "1.0.0-rc.1\n")
	write("CHANGELOG.md", "# Changelog\n\n## 1.0.0\n\nFirst.\n")
	write("internal/x/x.go", "package x\n")
	git("init", "-q")
	git("checkout", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-q", "-m", "Skirl 1.0.0-rc.1")

	// The one commit set VERSION: a build of it is VERSION itself, stamped
	// with that commit and its time, tagged or not.
	version("1.0.0-rc.1")
	c, err := headCommit()
	sec, _ := strconv.ParseInt(git("log", "-1", "--format=%ct"), 10, 64)
	if err != nil || c.Hash != git("rev-parse", "--short=12", "HEAD") || !c.Time.Equal(time.Unix(sec, 0)) {
		t.Errorf("headCommit: %+v %v", c, err)
	}
	git("tag", "v1.0.0-rc.1")
	version("1.0.0-rc.1")
	if err := checkBump("main"); err != nil {
		t.Errorf("check-bump on main itself: %v", err)
	}

	// The first pull request: a change that ships, on a branch from it.
	git("checkout", "-q", "-b", "fix")
	write("internal/x/x.go", "package x // fixed\n")
	git("commit", "-q", "-am", "A fix")
	version("1.0.0-rc.1+" + git("rev-parse", "--short=12", "HEAD"))
	if err := checkBump("main"); err == nil || !strings.Contains(err.Error(), "raise VERSION") {
		t.Errorf("check-bump without a new VERSION: %v", err)
	}
	write("VERSION", "1.0.0-rc.2\n")
	write("CHANGELOG.md", "# Changelog\n\n## 1.0.0\n\nFirst. Fixed.\n")
	git("commit", "-q", "-am", "1.0.0-rc.2")
	if err := checkBump("main"); err != nil {
		t.Errorf("check-bump with VERSION raised: %v", err)
	}
	version("1.0.0-rc.2")
}
