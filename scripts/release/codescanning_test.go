// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeCodeScanning answers the gh api calls of codeql.yml's new-alerts
// step from the environment: FAKE_PRIVATE, FAKE_ANALYSES (the categories
// of this commit's analyses, a JSON list), FAKE_PR (the pull request's open
// alerts), FAKE_BASE_OPEN and FAKE_BASE_DISMISSED (the base branch's), each
// as the API's list; FAKE_FAIL fails a call whose path has it in, as gh
// does on HTTP 403. Each call's arguments go to $GH_LOG, one line each.
const fakeCodeScanning = `#!/bin/sh
printf '%s\n' "$*" | tr '\n' ' ' >> "$GH_LOG"
echo >> "$GH_LOG"
[ "$1" = api ] || { echo "fake gh: $*" >&2; exit 9; }
shift
q=.
path=
while [ $# -gt 0 ]; do
  case "$1" in
    --paginate) shift ;;
    --jq) q=$2; shift 2 ;;
    *) path=$1; shift ;;
  esac
done
if [ -n "${FAKE_FAIL:-}" ]; then
  case "$path" in *"$FAKE_FAIL"*) echo "gh: Resource not accessible by integration (HTTP 403)" >&2; exit 1 ;; esac
fi
case "$path" in
  repos/homelabza/skirl) body="{\"private\": ${FAKE_PRIVATE:-false}}" ;;
  repos/homelabza/skirl/code-scanning/analyses\?ref=refs/pull/7/merge\&sha=abc123\&per_page=100) body=${FAKE_ANALYSES:-[]} ;;
  repos/homelabza/skirl/code-scanning/alerts\?ref=refs/pull/7/merge\&state=open\&per_page=100) body=${FAKE_PR:-[]} ;;
  repos/homelabza/skirl/code-scanning/alerts\?ref=refs/heads/main\&state=open\&per_page=100) body=${FAKE_BASE_OPEN:-[]} ;;
  repos/homelabza/skirl/code-scanning/alerts\?ref=refs/heads/main\&state=dismissed\&per_page=100) body=${FAKE_BASE_DISMISSED:-[]} ;;
  *) echo "fake gh: no answer for $path" >&2; exit 9 ;;
esac
printf '%s' "$body" | jq -r "$q"
`

type scanAlert struct {
	n                    int
	severity, rule, path string
}

func alertsJSON(t *testing.T, alerts ...scanAlert) string {
	t.Helper()
	var list []map[string]any
	for _, a := range alerts {
		list = append(list, map[string]any{
			"number":               a.n,
			"rule":                 map[string]any{"id": a.rule, "security_severity_level": a.severity},
			"most_recent_instance": map[string]any{"location": map[string]any{"path": a.path, "start_line": 12}},
			"html_url":             "https://github.com/homelabza/skirl/security/code-scanning/" + strconv.Itoa(a.n),
		})
	}
	if list == nil {
		return "[]"
	}
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type gateRun struct {
	out, summary string
	calls        []string
	err          error
}

func runGate(t *testing.T, env map[string]string) gateRun {
	t.Helper()
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("%s is not installed: the step needs it", tool)
			}
			t.Skipf("%s is not installed", tool)
		}
	}
	script := stepRun(t, ".github/workflows/codeql.yml", "new-alerts", "The pull request's alerts against its base branch's")
	dir, bin := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeCodeScanning), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "step.sh"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=" + dir,
		"GITHUB_REPOSITORY=homelabza/skirl", "GITHUB_SHA=abc123", "PR=7", "BASE=main",
		"CATEGORIES=/language:go /language:javascript-typescript /language:actions",
		"GITHUB_STEP_SUMMARY=" + filepath.Join(dir, "summary"), "GH_LOG=" + filepath.Join(dir, "gh.log"),
		"FAKE_ANALYSES=" + `[{"category":"/language:go"},{"category":"/language:javascript-typescript"},{"category":"/language:actions"}]`}
	for k, v := range env {
		vars = append(vars, k+"="+v)
	}
	cmd := exec.Command("bash", "--noprofile", "--norc", "-e", filepath.Join(dir, "step.sh"))
	cmd.Dir = dir
	cmd.Env = vars
	out, err := cmd.CombinedOutput()
	r := gateRun{out: string(out), err: err}
	b, _ := os.ReadFile(filepath.Join(dir, "summary"))
	r.summary = string(b)
	b, _ = os.ReadFile(filepath.Join(dir, "gh.log"))
	r.calls = strings.Split(strings.TrimSpace(string(b)), "\n")
	return r
}

// SEC4, section 3: a pull request fails when its analysis finds an alert of
// high or critical severity that its base branch has neither open nor
// dismissed, and passes otherwise; it fails, too, when it cannot tell.
func TestCodeScanningGateFailsANewHighAlert(t *testing.T) {
	onMain := scanAlert{16, "high", "go/incorrect-integer-conversion", "internal/tmpl/funcs/numeric.go"}
	dismissed := scanAlert{19, "high", "go/clear-text-logging", "internal/api/errors.go"}
	injection := scanAlert{30, "critical", "go/command-injection", "internal/api/fault.go"}
	for _, c := range []struct {
		what   string
		env    map[string]string
		fails  bool
		says   string
		absent string
	}{
		{"nothing new", map[string]string{"FAKE_PR": alertsJSON(t, onMain), "FAKE_BASE_OPEN": alertsJSON(t, onMain)}, false,
			"No new code scanning alert of high severity or above", "::error::"},
		{"no alert at all", nil, false, "No new code scanning alert of high severity or above", "::error::"},
		{"a new critical alert", map[string]string{"FAKE_PR": alertsJSON(t, onMain, injection), "FAKE_BASE_OPEN": alertsJSON(t, onMain)}, true,
			"::error::New code scanning alert 30 (critical): go/command-injection at internal/api/fault.go:12", "alert 16"},
		{"a new high alert", map[string]string{"FAKE_PR": alertsJSON(t, scanAlert{31, "high", "js/xss", "web/src/x.ts"})}, true,
			"::error::New code scanning alert 31 (high): js/xss at web/src/x.ts:12", ""},
		{"a new medium alert", map[string]string{"FAKE_PR": alertsJSON(t, scanAlert{32, "medium", "go/cookie-secure-not-set", "internal/api/native.go"})}, false,
			"No new code scanning alert", "::error::"},
		{"one dismissed on main", map[string]string{"FAKE_PR": alertsJSON(t, dismissed), "FAKE_BASE_DISMISSED": alertsJSON(t, dismissed)}, false,
			"No new code scanning alert", "::error::"},
		{"one fixed on main and found again", map[string]string{"FAKE_PR": alertsJSON(t, onMain)}, true,
			"::error::New code scanning alert 16 (high)", ""},
		{"this commit's actions analysis not in yet", map[string]string{"FAKE_ANALYSES": `[{"category":"/language:go"},{"category":"/language:javascript-typescript"}]`, "FAKE_PR": alertsJSON(t, injection)}, true,
			"::error::The /language:actions analysis of abc123 is not in code scanning yet", "alert 30"},
		{"the alerts cannot be read", map[string]string{"FAKE_FAIL": "alerts?ref=refs/pull/", "FAKE_PR": alertsJSON(t, injection)}, true,
			"HTTP 403", "No new code scanning alert"},
		{"a private repository", map[string]string{"FAKE_PRIVATE": "true", "FAKE_PR": alertsJSON(t, injection)}, false,
			"The repository is private", "::error::"},
		// A file name is the pull request's to choose: it cannot start a
		// workflow command of its own on a line of the log.
		{"a path with a line end in it", map[string]string{"FAKE_PR": alertsJSON(t, scanAlert{33, "high", "js/xss", "web/a\n::warning::forged"})}, true,
			"::error::New code scanning alert 33 (high)", "\n::warning::"},
	} {
		r := runGate(t, c.env)
		if failed := r.err != nil; failed != c.fails {
			t.Errorf("%s: failed %v, want %v\n%s", c.what, failed, c.fails, r.out)
		}
		if !strings.Contains(r.out, c.says) {
			t.Errorf("%s: %q; want it to say %q", c.what, r.out, c.says)
		}
		if c.absent != "" && strings.Contains(r.out, c.absent) {
			t.Errorf("%s: %q; it says %q", c.what, r.out, c.absent)
		}
		if c.fails && strings.Contains(c.says, "New code scanning alert") && !strings.Contains(r.summary, "security/code-scanning/") {
			t.Errorf("%s: summary %q; want each new alert with its link", c.what, r.summary)
		}
		if c.env["FAKE_PRIVATE"] == "" && c.env["FAKE_ANALYSES"] == "" && c.env["FAKE_FAIL"] == "" {
			// Every list is read whole, page after page.
			for _, call := range r.calls[1:] {
				if !strings.Contains(call, "--paginate") {
					t.Errorf("%s: gh %s reads one page only", c.what, call)
				}
			}
		}
	}
}
