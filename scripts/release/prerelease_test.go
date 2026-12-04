// SPDX-License-Identifier: AGPL-3.0-only

// A release candidate's path through the release (docs/specs/RC1.md, item
// 4): the tag v1.0.0-rc.N is planned as a pre-release, its draft release is
// marked as one, and publishing it moves no image tag. These run the
// workflows' own steps as GitHub runs them (bash -eo pipefail), in a copy
// of the tree with VERSION set, against a stand-in for gh that answers as
// GitHub would and records what it was asked; `go run ./scripts/release`
// runs this package, built once per test.

package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// stepRun is the shell of a workflow job's step, by the step's name.
func stepRun(t *testing.T, rel, job, name string) string {
	t.Helper()
	for _, st := range steps(workflowJobs(t, rel)[job]) {
		if field(st, "name") != name {
			continue
		}
		for i, l := range st {
			v, ok := strings.CutPrefix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- ")), "run:")
			if !ok {
				continue
			}
			if v = strings.TrimSpace(v); v != "|" {
				return v + "\n"
			}
			body := block(st, i)
			cut := indent(body[0])
			var out []string
			for _, b := range body {
				out = append(out, strings.TrimRight(b[min(cut, indent(b)):], " "))
			}
			return strings.Join(out, "\n") + "\n"
		}
		t.Fatalf("%s, job %s, step %q: no run", rel, job, name)
	}
	t.Fatalf("%s, job %s: no step %q", rel, job, name)
	return ""
}

// fakeGH answers what the steps ask GitHub, from the environment: the
// commit a tag names (FAKE_SHA), whether the release is a draft
// (FAKE_DRAFT), and the releases GitHub lists (FAKE_RELEASES, the API's
// JSON, releasesJSON), with the step's own --jq applied as gh applies it.
// An attestation verifies unless its image's reference has FAKE_UNATTESTED
// in it, and is written to $CALLS_LOG too, in order with docker's calls
// (fakeDocker). Each call's arguments, one per line, then "--", go to
// $GH_LOG.
const fakeGH = `#!/bin/sh
for a in "$@"; do printf '%s\n' "$a" >> "$GH_LOG"; done
echo -- >> "$GH_LOG"
case "$1 $2" in
  "api repos/homelabza/skirl/commits/"*) echo "$FAKE_SHA" ;;
  "api repos/homelabza/skirl/compare/main..."*) echo identical ;;
  "api repos/homelabza/skirl/actions/workflows/ci.yml/runs"*) echo 1 ;;
  "api repos/homelabza/skirl/releases/tags/"*) echo "${FAKE_DRAFT:-false}" ;;
  "api repos/homelabza/skirl/actions/workflows/release.yml/runs"*) echo '{"id":7,"status":"completed","conclusion":"success"}' ;;
  "api --paginate")
    q="" prev=""
    for a in "$@"; do [ "$prev" = --jq ] && q=$a; prev=$a; done
    printf '%s' "${FAKE_RELEASES:-[]}" | jq -r "$q" ;;
  "attestation verify")
    [ -z "${CALLS_LOG:-}" ] || echo "gh $*" >> "$CALLS_LOG"
    case "$3" in *"${FAKE_UNATTESTED:-no image is unattested}"*) echo 'Error: verifying with issuer "sigstore.dev"' >&2; exit 1 ;; esac ;;
  "release create") ;;
  *) echo "fake gh: not expected: $*" >&2; exit 9 ;;
esac
`

// releasesJSON is GitHub's list of releases (GET /repos/…/releases), each
// given as its tag, with " draft" or " pre-release" after it when it is one.
func releasesJSON(t *testing.T, releases ...string) string {
	t.Helper()
	type release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	list := []release{}
	for _, r := range releases {
		tag, marks, _ := strings.Cut(r, " ")
		list = append(list, release{tag, strings.Contains(marks, "draft"), strings.Contains(marks, "pre-release")})
	}
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The tree a step runs in: VERSION, the repository's CHANGELOG.md and
// published.json, one commit; the bin directory with go (this package) and
// gh; and GitHub's releases API ($GITHUB_API_URL), listing as published
// what published.json does unless a test sets it otherwise.
type stepTree struct {
	dir, bin, sha string
	api           *fakeReleases
}

func newStepTree(t *testing.T, version string) stepTree {
	t.Helper()
	for _, tool := range []string{"bash", "git", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("%s is not installed: the release's steps need it", tool)
			}
			t.Skipf("%s is not installed", tool)
		}
	}
	tr := stepTree{dir: t.TempDir(), bin: t.TempDir()}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(tr.bin, "release"), ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	for name, script := range map[string]string{
		"go": "#!/bin/sh\n[ \"$1 $2\" = \"run ./scripts/release\" ] || { echo \"fake go: $*\" >&2; exit 9; }\nshift 2\nexec \"" + filepath.Join(tr.bin, "release") + "\" \"$@\"\n",
		"gh": fakeGH,
	} {
		if err := os.WriteFile(filepath.Join(tr.bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	changelog, err := os.ReadFile(filepath.Join(ciRepoRoot, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(filepath.Join(ciRepoRoot, publishedFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tr.dir, filepath.Dir(publishedFile)), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"VERSION": []byte(version + "\n"), "CHANGELOG.md": changelog, publishedFile: list} {
		if err := os.WriteFile(filepath.Join(tr.dir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	versions, err := ReadPublished(ciRepoRoot)
	if err != nil {
		t.Fatal(err)
	}
	var tags []string
	for _, v := range versions {
		tags = append(tags, "v"+v)
	}
	tr.api = newFakeReleases(t, published(tags...)...)
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = tr.dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t",
			"GIT_COMMITTER_EMAIL=t@example.com", "GIT_AUTHOR_DATE=2026-12-01T10:00:00Z", "GIT_COMMITTER_DATE=2026-12-01T10:00:00Z")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("add", "VERSION", "CHANGELOG.md", publishedFile)
	git("-c", "commit.gpgsign=false", "commit", "-q", "-m", "v"+version)
	tr.sha = git("rev-parse", "HEAD")
	return tr
}

// stepResult is what a step left: $GITHUB_OUTPUT as name=value, the step
// summary, gh's calls (each its arguments) and the step's output.
type stepResult struct {
	outputs map[string]string
	summary string
	gh      [][]string
	out     string
	err     error
}

// run runs a step's shell in the tree with env (and GitHub's own variables).
func (tr stepTree) run(t *testing.T, script string, env map[string]string) stepResult {
	t.Helper()
	tmp := t.TempDir()
	files := map[string]string{"GITHUB_OUTPUT": "output", "GITHUB_STEP_SUMMARY": "summary", "GH_LOG": "gh.log"}
	vars := []string{"PATH=" + tr.bin + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=" + tmp,
		"GITHUB_REPOSITORY=homelabza/skirl", "GITHUB_API_URL=" + tr.api.URL, "RUNNER_TEMP=" + tmp, "FAKE_SHA=" + tr.sha}
	for k, f := range files {
		vars = append(vars, k+"="+filepath.Join(tmp, f))
	}
	for k, v := range env {
		vars = append(vars, k+"="+v)
	}
	if err := os.WriteFile(filepath.Join(tmp, "step.sh"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", filepath.Join(tmp, "step.sh"))
	cmd.Dir = tr.dir
	cmd.Env = vars
	out, err := cmd.CombinedOutput()
	r := stepResult{outputs: map[string]string{}, out: string(out), err: err}
	if b, e := os.ReadFile(filepath.Join(tmp, "output")); e == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(l, "="); ok {
				r.outputs[k] = v
			}
		}
	}
	b, _ := os.ReadFile(filepath.Join(tmp, "summary"))
	r.summary = string(b)
	b, _ = os.ReadFile(filepath.Join(tmp, "gh.log"))
	var call []string
	for _, l := range strings.Split(string(b), "\n") {
		if l == "--" {
			r.gh = append(r.gh, call)
			call = nil
		} else if l != "" {
			call = append(call, l)
		}
	}
	return r
}

func wantOutputs(t *testing.T, what string, r stepResult, want map[string]string) {
	t.Helper()
	if r.err != nil {
		t.Fatalf("%s: %v\n%s", what, r.err, r.out)
	}
	for k, v := range want {
		if r.outputs[k] != v {
			t.Errorf("%s: output %s=%q, want %q (all: %v)", what, k, r.outputs[k], v, r.outputs)
		}
	}
}

// The tag v1.0.0-rc.1 on the commit that set VERSION to 1.0.0-rc.1 is
// published as a pre-release: the plan says so, and the draft release is
// created with --prerelease, the notes of the release it leads to, and the
// files. The dry run of the same tree says pre-release too, and asks
// GitHub nothing but its releases, read-only (check-published).
func TestReleaseOfAReleaseCandidateIsAPrerelease(t *testing.T) {
	plan := stepRun(t, ".github/workflows/release.yml", "plan", "Version, and the checks a tag must pass")
	draft := stepRun(t, ".github/workflows/release.yml", "release", "Draft release with the notes from CHANGELOG.md")
	jobs := workflowJobs(t, ".github/workflows/release.yml")
	if !strings.Contains(strings.Join(jobs["plan"], "\n"), "prerelease: ${{ steps.plan.outputs.prerelease }}") ||
		!strings.Contains(strings.Join(jobs["release"], "\n"), "PRERELEASE: ${{ needs.plan.outputs.prerelease }}") ||
		!strings.Contains(field(jobs["release"], "needs"), "plan") {
		t.Fatal("release.yml: the plan's prerelease output must reach the draft release's PRERELEASE")
	}

	for _, c := range []struct {
		version, tag string
		prerelease   bool
	}{
		{"1.0.0-rc.1", "v1.0.0-rc.1", true},
		{"1.0.0-rc.12", "v1.0.0-rc.12", true},
		{"1.0.0", "v1.0.0", false},
	} {
		tr := newStepTree(t, c.version)
		pre := map[bool]string{true: "true", false: "false"}[c.prerelease]
		r := tr.run(t, plan, map[string]string{"EVENT": "push", "REF": "refs/tags/" + c.tag, "REF_NAME": c.tag, "SHA": tr.sha, "RUN": "5"})
		wantOutputs(t, "plan of "+c.tag, r, map[string]string{"publish": "true", "version": c.version, "tag": c.tag, "prerelease": pre})
		if !strings.Contains(r.summary, "### Release "+c.tag) {
			t.Errorf("plan of %s: summary %q", c.tag, r.summary)
		}

		d := tr.run(t, draft, map[string]string{"TAG": r.outputs["tag"], "VERSION": r.outputs["version"], "PRERELEASE": r.outputs["prerelease"]})
		if d.err != nil {
			t.Fatalf("draft release of %s: %v\n%s", c.tag, d.err, d.out)
		}
		want := []string{"release", "create", c.tag, "--draft", "--verify-tag"}
		if c.prerelease {
			want = append(want, "--prerelease")
		}
		want = append(want, "--title", "Skirl "+c.version, "--notes-file")
		if len(d.gh) != 1 || len(d.gh[0]) < len(want) || !slices.Equal(d.gh[0][:len(want)], want) || d.gh[0][len(d.gh[0])-1] != "dist/*" {
			t.Errorf("draft release of %s: gh %q; want %q, the notes file and dist/*", c.tag, d.gh, want)
		}
		notes, err := Notes(filepath.Join(ciRepoRoot, "CHANGELOG.md"), "1.0.0")
		if err != nil {
			t.Fatal(err)
		}
		if len(d.gh) == 1 && len(d.gh[0]) > len(want) {
			if got, err := os.ReadFile(d.gh[0][len(want)]); err != nil || string(got) != notes {
				t.Errorf("draft release of %s: the notes file is not CHANGELOG.md's 1.0.0 section (%v)", c.tag, err)
			}
		}
	}

	tr := newStepTree(t, "1.0.0-rc.1")
	r := tr.run(t, plan, map[string]string{"EVENT": "pull_request", "REF": "refs/pull/31/merge", "REF_NAME": "31/merge", "SHA": tr.sha, "RUN": "42"})
	wantOutputs(t, "the dry run", r, map[string]string{"publish": "false", "version": "1.0.0-rc.1+dryrun.42", "tag": "", "prerelease": "true"})
	if len(r.gh) != 0 {
		t.Errorf("the dry run asked GitHub %q", r.gh)
	}
	reqs := tr.api.sent()
	if len(reqs) == 0 {
		t.Error("the dry run did not check published.json against GitHub's releases")
	}
	for _, q := range reqs {
		if q.Method != http.MethodGet || q.URL.Path != "/repos/homelabza/skirl/releases" {
			t.Errorf("the dry run asked GitHub %s %s; it may only read the releases", q.Method, q.URL)
		}
	}
}

// Check 5 of the plan: published.json must be what GitHub has published, on
// a tag before anything is published, and on a dry run, which proves it on
// a pull request. A release published and not listed, or listed and not
// published, refuses the tag and fails the dry run; so does an API that
// does not answer, which never counts as a pass.
func TestReleasePlanRefusesAStalePublishedList(t *testing.T) {
	plan := stepRun(t, ".github/workflows/release.yml", "plan", "Version, and the checks a tag must pass")
	tag := func(tr stepTree) map[string]string {
		return map[string]string{"EVENT": "push", "REF": "refs/tags/v1.0.0", "REF_NAME": "v1.0.0", "SHA": tr.sha, "RUN": "5"}
	}
	dry := func(tr stepTree) map[string]string {
		return map[string]string{"EVENT": "pull_request", "REF": "refs/pull/31/merge", "REF_NAME": "31/merge", "SHA": tr.sha, "RUN": "42"}
	}
	for _, c := range []struct {
		what     string
		releases []gitHubRelease
		status   int
		says     string
	}{
		{"1.0.0-rc.7 published and not listed", published("v1.0.0-rc.2", "v1.0.0-rc.3", "v1.0.0-rc.4", "v1.0.0-rc.5", "v1.0.0-rc.6", "v1.0.0-rc.7"), 0, "GitHub has published 1.0.0-rc.7, older than 1.0.0"},
		{"1.0.0-rc.2 listed and only a draft", []gitHubRelease{{Tag: "v1.0.0-rc.2", Draft: true}}, 0, "lists 1.0.0-rc.2 under versions, and GitHub has no published release of it"},
		{"the API failing", published("v1.0.0-rc.2", "v1.0.0-rc.3"), 503, "cannot check scripts/release/published.json against GitHub"},
	} {
		for _, run := range []struct {
			name string
			env  func(stepTree) map[string]string
		}{{"tag", tag}, {"dry run", dry}} {
			tr := newStepTree(t, "1.0.0")
			tr.api.lists(c.releases)
			tr.api.fails(c.status)
			r := tr.run(t, plan, run.env(tr))
			if r.err == nil || !strings.Contains(r.out, c.says) || !strings.Contains(r.out, "::error::") || r.outputs["publish"] != "" {
				t.Errorf("%s, %s: %v, %q; want it to fail, saying %q, with no outputs", c.what, run.name, r.err, r.out, c.says)
			}
			if run.name == "tag" && !strings.Contains(r.out, "::error::Refusing: scripts/release/published.json is not what GitHub has published") {
				t.Errorf("%s, tag: %q; want the refusal", c.what, r.out)
			}
		}
	}
	// Listed as GitHub has it: the tag of 1.0.0 goes ahead.
	tr := newStepTree(t, "1.0.0")
	tr.api.lists(published("v1.0.0-rc.2", "v1.0.0-rc.3", "v1.0.0-rc.4", "v1.0.0-rc.5", "v1.0.0-rc.6", "v0.0.1-rc.1-not-a-version"))
	wantOutputs(t, "plan of v1.0.0", tr.run(t, plan, tag(tr)), map[string]string{"publish": "true", "version": "1.0.0"})
	// This round's pull request: VERSION 1.0.0-rc.7, GitHub with 1.0.0-rc.2
	// to 1.0.0-rc.6 published and 1.0.0-rc.1's draft (seen only by a token
	// that may push).
	tr = newStepTree(t, "1.0.0-rc.7")
	tr.api.lists(append(published("v1.0.0-rc.2", "v1.0.0-rc.3", "v1.0.0-rc.4", "v1.0.0-rc.5", "v1.0.0-rc.6"), gitHubRelease{Tag: "v1.0.0-rc.1", Draft: true}))
	wantOutputs(t, "the dry run of 1.0.0-rc.7", tr.run(t, plan, dry(tr)), map[string]string{"publish": "false", "version": "1.0.0-rc.7+dryrun.42"})
}

// What the plan refuses before anything is published: a tag that is not v
// + VERSION, a test version, and a tag that names another commit.
func TestReleasePlanRefusesTheWrongTag(t *testing.T) {
	plan := stepRun(t, ".github/workflows/release.yml", "plan", "Version, and the checks a tag must pass")
	for _, c := range []struct{ version, tag, sha, says string }{
		{"1.0.0-rc.1", "v1.0.0-rc.2", "", "is not v + VERSION (v1.0.0-rc.1)"},
		{"1.0.0-rc.1", "v1.0.0", "", "is not v + VERSION (v1.0.0-rc.1)"},
		{"1.0.0-test.14", "v1.0.0-test.14", "", "is not vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-rc.N"},
		{"1.0.0-rc.1", "v1.0.0-rc1", "", "is not vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-rc.N"},
		{"1.0.0-rc.1", "v1.0.0-rc.1", "0123456789abcdef0123456789abcdef01234567", "this run is for 0123456789abcdef0123456789abcdef01234567"},
	} {
		tr := newStepTree(t, c.version)
		sha := tr.sha
		if c.sha != "" {
			sha = c.sha
		}
		r := tr.run(t, plan, map[string]string{"EVENT": "push", "REF": "refs/tags/" + c.tag, "REF_NAME": c.tag, "SHA": sha, "RUN": "5"})
		if r.err == nil || !strings.Contains(r.out, "::error::Refusing: ") || !strings.Contains(r.out, c.says) || r.outputs["publish"] != "" {
			t.Errorf("plan of %s with VERSION %s: %v, %q; want it refused, saying %q, with no outputs", c.tag, c.version, r.err, r.out, c.says)
		}
	}
}

// Publishing a release candidate's draft starts promote.yml (a published
// pre-release is "published" too). It checks the release as for any other,
// then moves nothing: MAJOR.MINOR, MAJOR and latest stay where they were, and
// the step that moves them does not run. The same harness moves all three
// for 1.0.0, so "nothing" is the release candidate's answer, not the stand-in's.
func TestPromoteMovesNoTagForAReleaseCandidate(t *testing.T) {
	const wf = ".github/workflows/promote.yml"
	tagStep := stepRun(t, wf, "tags", "The tag, as release.yml accepts it")
	checks := stepRun(t, wf, "tags", "The release is published, and every job of its run passed")
	var move []string
	for _, st := range steps(workflowJobs(t, wf)["tags"]) {
		if field(st, "name") == "Move them to the attested images" {
			move = st
		}
		if field(st, "name") == "The release is published, and every job of its run passed" && field(st, "id") != "checks" {
			t.Fatalf("%s: the checks step's id is %q, want checks", wf, field(st, "id"))
		}
	}
	if field(move, "if") != "steps.checks.outputs.tags != ''" {
		t.Fatalf("%s: the step that moves tags runs if %q; want only when the checks gave tags", wf, field(move, "if"))
	}

	for _, c := range []struct {
		version, releases, tags, summary string
	}{
		{"1.0.0-rc.1", releasesJSON(t, "v1.0.0-rc.1 pre-release"), "", "### v1.0.0-rc.1: no tag moves"},
		{"1.0.0-rc.2", releasesJSON(t, "v0.9.0", "v1.0.0-rc.2 pre-release"), "", "### v1.0.0-rc.2: no tag moves"},
		{"1.0.0", releasesJSON(t, "v1.0.0"), "1.0 1 latest ", "### v1.0.0: moving 1.0 1 latest "},
	} {
		tr := newStepTree(t, c.version)
		r := tr.run(t, tagStep, map[string]string{"EVENT_TAG": "v" + c.version, "INPUT_TAG": ""})
		wantOutputs(t, "promote's tag for v"+c.version, r, map[string]string{"tag": "v" + c.version, "version": c.version})
		r = tr.run(t, checks, map[string]string{"TAG": "v" + c.version, "VERSION": c.version, "FAKE_RELEASES": c.releases})
		wantOutputs(t, "promote's checks for v"+c.version, r, map[string]string{"tags": c.tags})
		if !strings.Contains(r.summary, c.summary) {
			t.Errorf("promote for v%s: summary %q, want %q", c.version, r.summary, c.summary)
		}
	}

	// Still a draft: refused, for a release candidate as for any release.
	tr := newStepTree(t, "1.0.0-rc.1")
	r := tr.run(t, checks, map[string]string{"TAG": "v1.0.0-rc.1", "VERSION": "1.0.0-rc.1", "FAKE_DRAFT": "true"})
	if r.err == nil || !strings.Contains(r.out, "is not published (draft: true)") {
		t.Errorf("promote for a draft: %v, %q; want it refused", r.err, r.out)
	}
}
