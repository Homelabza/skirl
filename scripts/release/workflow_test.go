// SPDX-License-Identifier: AGPL-3.0-only

// Reading the workflows and Dockerfiles for the pipeline's checks
// (ci_supplychain_test.go), by indentation as GitHub writes them: no YAML
// library is a dependency of Skirl.

package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// pinnedRef is an image by tag and digest: name:tag@sha256:<64 hex>.
var pinnedRef = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*:[A-Za-z0-9_][A-Za-z0-9._-]*@sha256:[0-9a-f]{64}$`)

func indent(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// block is the lines under lines[i] that are indented deeper than it.
func block(lines []string, i int) []string {
	in := indent(lines[i])
	var out []string
	for _, l := range lines[i+1:] {
		if strings.TrimSpace(l) != "" && indent(l) <= in {
			break
		}
		out = append(out, l)
	}
	return out
}

// workflowJobs is each job of a workflow, by its id, with its lines.
func workflowJobs(t *testing.T, rel string) map[string][]string {
	t.Helper()
	lines := ciReadLines(t, rel)
	jobs := map[string][]string{}
	for i, l := range lines {
		if l != "jobs:" {
			continue
		}
		body := block(lines, i)
		for j, jl := range body {
			if indent(jl) == 2 && strings.HasSuffix(jl, ":") && !strings.HasPrefix(strings.TrimSpace(jl), "#") {
				jobs[strings.TrimSuffix(strings.TrimSpace(jl), ":")] = block(body, j)
			}
		}
	}
	if len(jobs) == 0 {
		t.Fatalf("%s: no jobs", rel)
	}
	return jobs
}

// steps is a job's steps, each with its lines (the "- " line first).
func steps(job []string) [][]string {
	var out [][]string
	for i, l := range job {
		if strings.TrimSpace(l) == "steps:" {
			for j, sl := range job[i+1:] {
				if strings.HasPrefix(strings.TrimSpace(sl), "- ") && indent(sl) == indent(l)+2 {
					out = append(out, append([]string{sl}, block(job[i+1:], j)...))
				}
			}
			break
		}
	}
	return out
}

// field is the value of "key:" among lines (the first), trimmed, or "".
func field(lines []string, key string) string {
	for _, l := range lines {
		s := strings.TrimPrefix(strings.TrimSpace(l), "- ")
		if v, ok := strings.CutPrefix(s, key+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// dockerfiles is every file of the repository whose name says Dockerfile,
// as Dependabot finds them (DOCKER_REGEXP = /dockerfile|containerfile/i),
// relative to the root.
func dockerfiles(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(ciRepoRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			switch name {
			case ".git", "node_modules", "dist", "e2e-results", "test-results", "playwright-report", "release", ".claude":
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(name)
		if (strings.Contains(lower, "dockerfile") || strings.Contains(lower, "containerfile")) && !strings.HasSuffix(lower, ".go") {
			rel, _ := filepath.Rel(ciRepoRoot, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// fromImages is each FROM line of a Dockerfile: its line number, the
// image it names and its stage name ("" without AS).
type fromLine struct {
	n            int
	image, stage string
}

var fromRe = regexp.MustCompile(`(?i)^FROM\s+(?:--platform=\S+\s+)?(\S+)(?:\s+AS\s+(\S+))?\s*$`)

func fromImages(t *testing.T, rel string) []fromLine {
	t.Helper()
	var out []fromLine
	for i, l := range ciReadLines(t, rel) {
		if m := fromRe.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			out = append(out, fromLine{i + 1, m[1], m[2]})
		} else if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(l)), "FROM ") {
			out = append(out, fromLine{i + 1, "unreadable: " + l, ""})
		}
	}
	return out
}

// shellCode is a shell script without its comment lines, so a check finds
// a command only where it runs.
func shellCode(script string) string {
	var out []string
	for _, l := range strings.Split(script, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func readRoot(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ciRepoRoot, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// workflowFiles is every workflow's path, relative to the root.
func workflowFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(ciRepoRoot, ".github", "workflows"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".yml") || strings.HasSuffix(e.Name(), ".yaml") {
			out = append(out, ".github/workflows/"+e.Name())
		}
	}
	return out
}

// CI1's claim (.github/workflows/ci.yml, CONTRIBUTING.md, "CI's runners"):
// with RUNS_ON deleted every job runs on GitHub's runners. Every runs-on is
// ubuntu-latest, or RUNS_ON with ubuntu-latest when it is not set.
func TestEveryJobRunsOnGitHubWithoutRunsOn(t *testing.T) {
	allowed := map[string]bool{
		"ubuntu-latest": true,
		`${{ fromJSON(vars.RUNS_ON || '"ubuntu-latest"') }}`:                                                             true,
		`${{ startsWith(github.ref, 'refs/tags/v') && 'ubuntu-latest' || fromJSON(vars.RUNS_ON || '"ubuntu-latest"') }}`: true,
	}
	for _, rel := range workflowFiles(t) {
		for name, job := range workflowJobs(t, rel) {
			if on := field(job, "runs-on"); !allowed[on] {
				t.Errorf("%s, job %s: runs-on %q: without RUNS_ON it must run on ubuntu-latest", rel, name, on)
			}
		}
	}
}

// What a fork's pull request could get from the repository's settings: the
// workflows read no variable but RUNS_ON (deleted before going public,
// going-public.md setting 9) and no secret but GITHUB_TOKEN.
func TestWorkflowsReadOnlyRunsOnAndTheToken(t *testing.T) {
	ref := regexp.MustCompile(`\b(vars|secrets)\.([A-Za-z_][A-Za-z0-9_]*)`)
	for _, rel := range workflowFiles(t) {
		for i, l := range ciReadLines(t, rel) {
			for _, m := range ref.FindAllStringSubmatch(l, -1) {
				if (m[1] == "vars" && m[2] != "RUNS_ON") || (m[1] == "secrets" && m[2] != "GITHUB_TOKEN") {
					t.Errorf("%s:%d: %s.%s: going-public.md says the workflows read only vars.RUNS_ON and secrets.GITHUB_TOKEN", rel, i+1, m[1], m[2])
				}
			}
		}
	}
}

// going-public.md, setting 7, lists the actions to allow: every action a
// workflow uses is among them, and the list names none that no workflow uses.
func TestWorkflowsUseTheListedActions(t *testing.T) {
	doc := readRoot(t, "docs/security/going-public.md")
	start := strings.Index(doc, "(today: ")
	end := strings.Index(doc[max(start, 0):], ";")
	if start < 0 || end < 0 {
		t.Fatal("going-public.md, setting 7: no list \"(today: …;\"")
	}
	var listed []string
	for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(doc[start:start+end], -1) {
		listed = append(listed, m[1])
	}
	matches := func(pattern, action string) bool {
		if p, ok := strings.CutSuffix(pattern, "*"); ok {
			return strings.HasPrefix(action, p)
		}
		return action == pattern
	}
	used := map[string]bool{}
	uses := regexp.MustCompile(`uses:\s*([^@\s]+)@`)
	for _, rel := range workflowFiles(t) {
		for _, m := range uses.FindAllStringSubmatch(readRoot(t, rel), -1) {
			if strings.HasPrefix(m[1], "./") {
				continue
			}
			used[m[1]] = true
			if !slices.ContainsFunc(listed, func(p string) bool { return matches(p, m[1]) }) {
				t.Errorf("%s uses %s, which going-public.md's setting 7 does not list %v", rel, m[1], listed)
			}
		}
	}
	for _, p := range listed {
		found := false
		for a := range used {
			found = found || matches(p, a)
		}
		if !found {
			t.Errorf("going-public.md's setting 7 lists %s, which no workflow uses", p)
		}
	}
}

// RC1, section 5: a test file the default build leaves out (//go:build
// fuzz: the SEC1 input fuzz targets and the template engine's) still runs
// in CI. Every package with one is tested by a workflow step that passes
// -tags fuzz and names the package or ./...; the seed corpora then run on
// every change, and the long runs stay by hand or weekly.
func TestFuzzTaggedTestsRunInCI(t *testing.T) {
	tagged := map[string]bool{}
	err := filepath.WalkDir(ciRepoRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "dist") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if regexp.MustCompile(`(?m)^//go:build fuzz$`).Match(b) {
			rel, _ := filepath.Rel(ciRepoRoot, filepath.Dir(p))
			tagged["./"+filepath.ToSlash(rel)+"/"] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tagged) < 5 {
		t.Fatalf("found the fuzz tag in %d packages: %v", len(tagged), tagged)
	}
	run := map[string]bool{}
	for _, rel := range workflowFiles(t) {
		for _, l := range strings.Split(shellCode(readRoot(t, rel)), "\n") {
			w := shellWords(l)
			i := slices.Index(w, "-tags")
			if !strings.Contains(l, "go test") || i < 0 || i+1 == len(w) || w[i+1] != "fuzz" {
				continue
			}
			for _, a := range w {
				if strings.HasPrefix(a, "./") {
					run[strings.TrimSuffix(a, "/")+"/"] = true
				}
			}
		}
	}
	for pkg := range tagged {
		if !run[pkg] && !run["./.../"] {
			t.Errorf("%s has tests behind the fuzz tag that no workflow runs (go test -tags fuzz)", pkg)
		}
	}
}

// The repeated tests (Makefile, race-streams) run 50 times on every push and
// pull request, however CI's jobs share them out (docs/specs/P1.md, section
// 2): a make race-streams… line runs RACE_REPEATS times, 50 without it, once
// for each entry of its job's matrix, and race-streams is all of its parts.
// Splitting the runs across jobs side by side cannot quietly run fewer.
func TestRepeatedTestsRunFiftyTimesInCI(t *testing.T) {
	parts := []string{"api", "push", "tmpl"}
	call := regexp.MustCompile(`\bmake (race-streams(?:-` + strings.Join(parts, "|-") + `)?)(?:[^\w-]|$)(?:.*\bRACE_REPEATS=(\d+))?`)
	list := regexp.MustCompile(`^\s+[\w-]+: \[(.+)\]$`)
	runs := map[string]int{}
	for _, job := range workflowJobs(t, ".github/workflows/ci.yml") {
		copies := 1
		for i, l := range job {
			if strings.TrimSpace(l) == "matrix:" {
				for _, m := range block(job, i) {
					if v := list.FindStringSubmatch(m); v != nil {
						copies *= len(strings.Split(v[1], ","))
					}
				}
			}
		}
		for _, l := range strings.Split(shellCode(strings.Join(job, "\n")), "\n") {
			m := call.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			n := 50
			if m[2] != "" {
				n, _ = strconv.Atoi(m[2])
			}
			for _, part := range parts {
				if m[1] == "race-streams" || m[1] == "race-streams-"+part {
					runs[part] += n * copies
				}
			}
		}
	}
	for _, part := range parts {
		if runs[part] != 50 {
			t.Errorf("ci.yml runs the tests of make race-streams-%s %d times in all, not 50", part, runs[part])
		}
	}
}

// RC1 1.7: docs/install.md says which system its paths are proven on, and
// it is the one CI follows them on: the install box's Ubuntu
// (test/installbox/Dockerfile, which CI's install job starts), an LTS
// release. Dependabot moves the box (.github/dependabot.yml skips the
// interim releases); this fails until the guide names the new one.
func TestInstallGuideNamesTheSystemCIProvesItOn(t *testing.T) {
	const box = "test/installbox/Dockerfile"
	froms := fromImages(t, box)
	if len(froms) != 1 {
		t.Fatalf("%s: want one FROM line, got %d", box, len(froms))
	}
	m := regexp.MustCompile(`^ubuntu:(\d\d)\.(\d\d)@sha256:[0-9a-f]{64}$`).FindStringSubmatch(froms[0].image)
	if m == nil {
		t.Fatalf("%s:%d: want FROM ubuntu:YY.MM@sha256:…, not %s", box, froms[0].n, froms[0].image)
	}
	release := m[1] + "." + m[2]
	if year, _ := strconv.Atoi(m[1]); m[2] != "04" || year%2 != 0 {
		t.Errorf("%s runs Ubuntu %s, an interim release (nine months of support): the guide must be proven on an LTS release, an even year's .04", box, release)
	}
	guide := readRoot(t, "docs/install.md")
	if !strings.Contains(guide, "on Ubuntu "+release+" LTS") {
		t.Errorf("docs/install.md does not say it is proven on Ubuntu %s LTS, the install box's (%s)", release, box)
	}
	for _, c := range regexp.MustCompile(`Ubuntu (\d\d\.\d\d)`).FindAllStringSubmatch(guide, -1) {
		if c[1] != release {
			t.Errorf("docs/install.md names Ubuntu %s; CI follows it on Ubuntu %s (%s)", c[1], release, box)
		}
	}
	install := strings.Join(workflowJobs(t, ".github/workflows/ci.yml")["install"], "\n")
	for _, path := range []string{"start", "path lan", "path traefik", "path caddy", "path nginx", "path systemd"} {
		if !strings.Contains(install, "test/installbox/run.sh "+path) {
			t.Errorf("ci.yml's install job does not run test/installbox/run.sh %s: the guide says CI follows every path but the tunnel", path)
		}
	}
}
