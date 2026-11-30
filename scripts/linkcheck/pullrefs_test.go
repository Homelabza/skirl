// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The public repository starts from one commit of this tree
// (docs/specs/RC1.md, section 6): the pull requests, issues and CI runs of
// the repository it was made from are not published with it. A reference to
// one ("PR #13", "(#22)", "the merge of #7", a link to .../skirl/pull/16) is
// a dead link in every document a reader meets, so the documents and Help
// name the round instead ("the SEC2 round", "the link-test round").
//
// A number that is not this repository's is fine where it is listed in
// allowedPullRefs: what a built-in template shows for a sender's own pull
// request, run or pipeline.

var (
	// PR #13, PRs #25, pull request #21, pull requests 25, issue #4.
	namedPullRef = regexp.MustCompile(`\bPRs? ?#?\d+|(?i:\bpull[ -]requests? #?\d+|\bissues? #\d+)`)
	// A link to this repository's (or its archive's) pull requests, issues,
	// commits or CI runs.
	// (Opening a new issue, issues/new, is no reference: it works in any
	// repository.)
	pullLink = regexp.MustCompile(`(?i)github\.com/homelabza/skirl[\w-]*/(?:pull/\w+|issues/\d+|commit/\w+|actions/runs/\w+)`)
	// A pull request's number: no leading zero, at most five digits (#008000
	// and #646972 are colours).
	hashNum = regexp.MustCompile(`#[1-9][0-9]{0,4}`)
)

// pullRefs are the references to pull requests, issues, commits or CI runs
// of this repository in one line of text.
func pullRefs(line string) []string {
	var out []string
	out = append(out, namedPullRef.FindAllString(line, -1)...)
	out = append(out, pullLink.FindAllString(line, -1)...)
	// A bare #22, as GitHub writes a pull request or an issue: not inside a
	// word or address (page#1, &#35;), and not a heading's anchor (#1-intro).
	for _, m := range hashNum.FindAllStringIndex(line, -1) {
		if m[0] > 0 && (isWordByte(line[m[0]-1]) || strings.ContainsRune("&/#", rune(line[m[0]-1]))) {
			continue
		}
		if m[1] < len(line) && (line[m[1]] == '-' || isWordByte(line[m[1]])) {
			continue
		}
		ref := line[m[0]:m[1]]
		if !slices.ContainsFunc(out, func(s string) bool { return strings.HasSuffix(s, ref) }) {
			out = append(out, ref)
		}
	}
	return out
}

func isWordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// allowedPullRefs are the numbers that are not this repository's: the file,
// the text around the reference, and why it is not one.
var allowedPullRefs = []struct{ file, text, why string }{
	{"docs/help/gitea.md", "PR #1 merged: Add nas02", "what the gitea template shows for a merged pull request of Gitea's"},
	{"docs/help/github.md", "Run #163, started by Codertocat", "what the github template shows for a workflow run of GitHub's sample payload"},
	{"docs/help/gitlab.md", "Pipeline #31, by root", "what the gitlab template shows for a pipeline of GitLab's"},
}

// pendingPullRefs are the files another part of the RC1 round rewrites,
// with the number of lines in each that still hold a reference; a file's
// entry goes once it holds none. docs/specs/ is the working record of each
// round, written while its pull request was open; docs/testing/test-builds.md
// the record of the private test builds.
var pendingPullRefs = map[string]int{}

// What is not the repository's own: dependencies and tools wherever they
// are, and the build output and data at their places (.gitignore).
var (
	pullRefSkipNames = []string{".git", "node_modules", ".venv-integrations", ".claude"}
	pullRefSkipPaths = []string{"release", "data", "web/dist", "web/e2e-results"}
)

// The documents and Help hold no reference to a pull request, issue, commit
// or CI run of the repository the public one was made from.
func TestNoReferenceToAnOldPullRequest(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string][]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() && p != root && (slices.Contains(pullRefSkipNames, d.Name()) || slices.Contains(pullRefSkipPaths, rel)) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(rel, ".md") && !strings.HasPrefix(rel, ".github/ISSUE_TEMPLATE/") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			refs := pullRefs(line)
			if len(refs) == 0 {
				continue
			}
			if slices.ContainsFunc(allowedPullRefs, func(a struct{ file, text, why string }) bool {
				return a.file == rel && strings.Contains(line, a.text)
			}) {
				continue
			}
			found[rel] = append(found[rel], fmt.Sprintf("%s:%d: %s in %q", rel, i+1, strings.Join(refs, ", "), strings.TrimSpace(line)))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	files := make([]string, 0, len(found))
	for f := range found {
		files = append(files, f)
	}
	slices.Sort(files)
	for _, f := range files {
		n, pending := pendingPullRefs[f]
		switch {
		case pending && n == len(found[f]):
		case pending && len(found[f]) < n:
			t.Errorf("%s has %d lines with references to old pull requests now, and pendingPullRefs says %d: lower it to %d", f, len(found[f]), n, len(found[f]))
		default:
			t.Errorf("a reference to a pull request, issue, commit or CI run of the old repository, which the public one does not have: name the round in words instead (\"the SEC2 round\")\n\t%s", strings.Join(found[f], "\n\t"))
		}
	}
	for f, n := range pendingPullRefs {
		if len(found[f]) == 0 {
			t.Errorf("%s holds no reference to an old pull request now (pendingPullRefs has it at %d): remove its entry", f, n)
		}
	}
	// Each exception is still where it is said to be.
	for _, a := range allowedPullRefs {
		b, err := os.ReadFile(filepath.Join(root, a.file))
		if err != nil || !strings.Contains(string(b), a.text) {
			t.Errorf("allowedPullRefs: %s no longer says %q (%v): remove the exception", a.file, a.text, err)
		}
	}
}

func TestPullRefs(t *testing.T) {
	for line, want := range map[string][]string{
		"not in a review (PR #13).":                                    {"PR #13"},
		"Bring it into this PR, then close pull request #21.":          {"pull request #21"},
		"Four Dependabot pull requests are open (#25 to #28).":         {"#25", "#28"},
		"- **Date, commit:** 2026-11-27, the merge of #7 (T1c)":        {"#7"},
		"SEC2: fix the high findings (1.0.0-test.12) (#22)":            {"#22"},
		"see https://github.com/homelabza/skirl/pull/16 for it":        {"github.com/homelabza/skirl/pull/16"},
		"[run](https://github.com/homelabza/skirl/actions/runs/4576)":  {"github.com/homelabza/skirl/actions/runs/4576"},
		"as reported in issue #4":                                      {"issue #4"},
		"found in the PR 13 review, and in SEC2's pull-request #22.":   {"PR 13", "pull-request #22"},
		"[#22](https://github.com/homelabza/skirl/pull/22)":            {"github.com/homelabza/skirl/pull/22", "#22"},
		"at https://github.com/Homelabza/skirl-archive/commit/4bd730d": {"github.com/Homelabza/skirl-archive/commit/4bd730d"},
		"as reported in https://github.com/homelabza/skirl/issues/21":  {"github.com/homelabza/skirl/issues/21"},
		// Not one: anchors, addresses, entities, other projects, words.
		"[1. Components](#1-components-linked-into-your-program)":                                 nil,
		"https://example.com/page#1 and &#35; and ##1":                                            nil,
		"https://github.com/louislam/uptime-kuma/pull/5123":                                       nil,
		"[the form](https://github.com/homelabza/skirl/issues/new?template=template-request.yml)": nil,
		"CI runs the same check on every PR.":                                                     nil,
		"the fork-PR approval policy, a PR's workflow":                                            nil,
		"| dim | #8A919C | #646972 | and green, 32768 (#008000)":                                  nil,
	} {
		if got := pullRefs(line); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}
