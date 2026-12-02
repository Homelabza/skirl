// SPDX-License-Identifier: AGPL-3.0-only

// Command goingpublic checks, read-only, what docs/security/going-public.md
// says must be true of the repository on GitHub, before it is made public
// and after: one line per check, "pass", "FAIL" or "cannot check" (with
// why: usually the permission the signed-in gh lacks). It only reads: every
// request to GitHub is a `gh api` GET, the images' visibility is two
// anonymous GET requests to ghcr.io per image, as anyone pulling them
// makes, and the tree checks are `git grep` and `git log`. It never changes
// a setting. Run it from the root of a clone of the repository, the one to
// be published or the published one:
//
//	scripts/check-going-public.sh [owner/repo]
//
// Exit status: 0 when every check passes, 1 when one fails, 2 when none
// fails but one could not be checked.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Response is one answer of the REST API, as `gh api --include` prints it.
type Response struct {
	Status int
	Header map[string]string // canonical names, e.g. X-Accepted-Github-Permissions
	Body   []byte
	Err    string // gh's own complaint when there is no HTTP answer at all
}

// API makes a GET request through gh. Tests replace it.
type API func(path string) Response

// Tree runs git in the working tree and returns its output and exit
// status (-1 when it could not run). Tests replace it.
type Tree func(args ...string) (string, int)

var statusLine = regexp.MustCompile(`^HTTP/[0-9.]+ ([0-9]{3})`)

// ParseInclude reads what `gh api --include` printed: the status line, the
// headers, a blank line and the body.
func ParseInclude(out []byte, stderr string) Response {
	m := statusLine.FindSubmatch(out)
	if m == nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = "gh printed no HTTP answer"
		}
		return Response{Err: msg}
	}
	code, _ := strconv.Atoi(string(m[1]))
	r := Response{Status: code, Header: map[string]string{}}
	rd := bufio.NewReader(bytes.NewReader(out))
	_, _ = rd.ReadString('\n') // the status line
	for {
		line, err := rd.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if line == "" || err != nil {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			r.Header[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	r.Body, _ = io.ReadAll(rd)
	return r
}

// GH is the API through the gh on PATH (or $GH).
func GH(path string) Response {
	bin := os.Getenv("GH")
	if bin == "" {
		bin = "gh"
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(bin, "api", "--method", "GET", "--include", "-H", "X-GitHub-Api-Version: 2022-11-28", path) //nolint:gosec // the path is built from constants and the repository name, or is the next page of a list on api.github.com (nextPage)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil && stdout.Len() == 0 {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return Response{Err: msg}
	}
	return ParseInclude(stdout.Bytes(), stderr.String())
}

// Git runs git in the current directory.
func Git(args ...string) (string, int) { return GitIn("", args...) }

// GitIn runs git in dir ("" for the current directory). Its patterns match
// bytes, in the C locale: in a UTF-8 one the system's regular expressions
// match nothing on a line that is not valid UTF-8, which is every line of a
// binary file such as a test database.
func GitIn(dir string, args ...string) (string, int) {
	cmd := exec.Command("git", args...) //nolint:gosec // fixed arguments
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &exit):
		return string(out), exit.ExitCode()
	}
	return "", -1
}

// Result is one line of the report.
type Result struct {
	Status string // "pass", "FAIL" or "cannot check"
	What   string
	Cmd    string // how to see it yourself
}

// Checker holds what the checks read from: GitHub through API, the clone
// through Tree, and the images as a stranger meets them: the registry at
// Registry ("" for ghcr.io) through HTTP (nil for a client with a timeout),
// at the tag Version, the clone's VERSION.
type Checker struct {
	Repo, Org string
	API       API
	Tree      Tree
	Registry  string
	HTTP      *http.Client
	Version   string
}

func pass(what, cmd string) Result { return Result{"pass", what, cmd} }
func fail(what, cmd string) Result { return Result{"FAIL", what, cmd} }

// cannot says why a request gave no answer to judge, with the permission
// GitHub names when it names one.
func cannot(r Response, need, cmd string) Result {
	why := r.Err
	switch {
	case r.Err != "":
	case r.Status == 401:
		why = "HTTP 401: gh is not signed in, or its token is no longer valid (gh auth status)"
	case r.Status == 403 || r.Status == 404:
		why = fmt.Sprintf("HTTP %d: the signed-in account cannot see it; it needs %s", r.Status, need)
		if p := r.Header["x-accepted-github-permissions"]; p != "" {
			why += " (GitHub asks for " + p + ")"
		}
	default:
		why = fmt.Sprintf("HTTP %d", r.Status)
	}
	return Result{"cannot check", why, cmd}
}

// get fetches path and decodes it into v, or says why it cannot.
func (c Checker) get(path, need string, v any) (Result, bool) {
	cmd := "gh api " + path
	r := c.API(path)
	if r.Err != "" || r.Status != 200 {
		return cannot(r, need, cmd), false
	}
	if err := json.Unmarshal(r.Body, v); err != nil {
		return Result{"cannot check", "the answer is not the JSON expected: " + err.Error(), cmd}, false
	}
	return Result{}, true
}

// Run makes every check, in the order docs/security/going-public.md lists them.
func (c Checker) Run() []Result {
	var out []Result
	for _, check := range []func() []Result{
		c.runnerGroups, c.repoRunnerPolicy, c.repoRunners, c.forkApproval, c.pullRequests, c.openForkPulls,
		c.actionsPermissions, c.workflowPermissions, c.runsOn, c.tagRuleset,
		c.mainBranch, c.vulnerabilityReporting, c.immutableReleases, c.securityAnalysis, c.packages,
		c.treeNames, c.historyNames, c.historyAddresses,
		c.codeScanningAlerts, c.secretScanningAlerts, c.dependabotAlerts,
	} {
		out = append(out, check()...)
	}
	return out
}

func main() {
	repo := "homelabza/skirl"
	if len(os.Args) > 1 {
		repo = os.Args[1]
	}
	org, _, ok := strings.Cut(repo, "/")
	if !ok || org == "" || strings.ContainsAny(repo, " ?#") {
		fmt.Fprintln(os.Stderr, "usage: scripts/check-going-public.sh [owner/repo]")
		os.Exit(2)
	}
	version, _ := os.ReadFile("VERSION")
	os.Exit(Report(os.Stdout, Checker{Repo: repo, Org: org, API: GH, Tree: Git, Registry: os.Getenv("GHCR"), Version: strings.TrimSpace(string(version))}))
}

// Report prints every result and the totals, and returns the exit status.
func Report(w io.Writer, c Checker) int {
	fmt.Fprintf(w, "%s: what must be true on GitHub, before it is made public and after (docs/security/going-public.md). Read-only: nothing is changed.\n", c.Repo)
	counts := map[string]int{}
	for _, r := range c.Run() {
		counts[r.Status]++
		fmt.Fprintf(w, "%-12s  %s", r.Status, r.What)
		if r.Cmd != "" {
			fmt.Fprintf(w, "  [%s]", r.Cmd)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "%d passed, %d failed, %d could not be checked.\n", counts["pass"], counts["FAIL"], counts["cannot check"])
	switch {
	case counts["FAIL"] > 0:
		return 1
	case counts["cannot check"] > 0:
		return 2
	}
	return 0
}
