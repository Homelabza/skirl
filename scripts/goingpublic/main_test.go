// SPDX-License-Identifier: AGPL-3.0-only

// The checks against recorded answers (shaped as GitHub's REST reference
// documents them), never the real repository or organisation; and the
// script itself, with a gh on PATH that prints those answers as
// `gh api --include` does.

package main

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const repo = "homelabza/skirl"

// safe is every answer as it must be before going public.
func safe() map[string]Response {
	ok := func(body string) Response { return Response{Status: 200, Body: []byte(body)} }
	return map[string]Response{
		"orgs/homelabza/actions/runner-groups?per_page=100": ok(`{"total_count":2,"runner_groups":[
			{"id":1,"name":"Default","visibility":"all","default":true,"inherited":false,"allows_public_repositories":false,"restricted_to_workflows":false},
			{"id":2,"name":"builds","visibility":"selected","default":false,"inherited":false,"allows_public_repositories":false}]}`),
		"orgs/homelabza/actions/permissions/self-hosted-runners":                 ok(`{"enabled_repositories":"none"}`),
		"repos/homelabza/skirl/actions/runners?per_page=100":                     ok(`{"total_count":0,"runners":[]}`),
		"repos/homelabza/skirl/actions/permissions/fork-pr-contributor-approval": ok(`{"approval_policy":"all_external_contributors"}`),
		"repos/homelabza/skirl": ok(`{"full_name":"homelabza/skirl","visibility":"private","has_pull_requests":true,"pull_request_creation_policy":"collaborators_only",
			"security_and_analysis":{"secret_scanning":{"status":"enabled"},"secret_scanning_push_protection":{"status":"enabled"},"dependabot_security_updates":{"status":"enabled"}}}`),
		"repos/homelabza/skirl/rules/branches/main?per_page=100": ok(`[{"type":"deletion","ruleset_source_type":"Repository","ruleset_id":8},{"type":"non_fast_forward"},
			{"type":"pull_request","parameters":{"required_approving_review_count":0}},{"type":"required_status_checks"}]`),
		"repos/homelabza/skirl/private-vulnerability-reporting":                         ok(`{"enabled":true}`),
		"repos/homelabza/skirl/immutable-releases":                                      ok(`{"enabled":true,"enforced_by_owner":false}`),
		"orgs/homelabza/packages/container/skirl":                                       ok(`{"name":"skirl","package_type":"container","visibility":"public","repository":{"full_name":"homelabza/skirl"}}`),
		"orgs/homelabza/packages/container/skirl-docker":                                ok(`{"name":"skirl-docker","package_type":"container","visibility":"public","repository":{"full_name":"homelabza/skirl"}}`),
		"repos/homelabza/skirl/pulls?state=open&per_page=100":                           ok(`[{"number":21,"head":{"repo":{"full_name":"homelabza/skirl"}}}]`),
		"repos/homelabza/skirl/actions/permissions":                                     ok(`{"enabled":true,"allowed_actions":"selected","selected_actions_url":"x","sha_pinning_required":true}`),
		"repos/homelabza/skirl/actions/permissions/workflow":                            ok(`{"default_workflow_permissions":"read","can_approve_pull_request_reviews":false}`),
		"repos/homelabza/skirl/actions/variables?per_page=30&page=1":                    ok(`{"total_count":1,"variables":[{"name":"OTHER","value":"1"}]}`),
		"repos/homelabza/skirl/actions/organization-variables?per_page=30&page=1":       ok(`{"total_count":0,"variables":[]}`),
		"repos/homelabza/skirl/rulesets?targets=tag&includes_parents=true&per_page=100": ok(`[{"id":7,"name":"Version tags","target":"tag","enforcement":"active"}]`),
		"repos/homelabza/skirl/rulesets/7": ok(`{"id":7,"name":"Version tags","target":"tag","source_type":"Repository","enforcement":"active",
			"conditions":{"ref_name":{"include":["refs/tags/v*"],"exclude":[]}},
			"rules":[{"type":"creation"},{"type":"update"},{"type":"deletion"}],"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole","bypass_mode":"always"}]}`),
		codeScanning:   ok(`[]`),
		secretScanning: ok(`[]`),
		dependabot:     ok(`[]`),
	}
}

func checker(answers map[string]Response, tree Tree) Checker {
	if tree == nil {
		tree = func(args ...string) (string, int) {
			if args[0] == "grep" {
				return "", 1 // no match
			}
			return "", 0
		}
	}
	return Checker{Repo: repo, Org: "homelabza", Tree: tree, Registry: safeRegistry, Version: testVersion, API: func(path string) Response {
		if r, ok := answers[path]; ok {
			return r
		}
		return Response{Status: 404, Body: []byte(`{"message":"Not Found"}`)}
	}}
}

// lines runs the checks and returns the report's lines and exit status.
func lines(t *testing.T, c Checker) ([]string, int) {
	t.Helper()
	var b bytes.Buffer
	code := Report(&b, c)
	return strings.Split(strings.TrimSpace(b.String()), "\n"), code
}

func has(t *testing.T, out []string, status, part string) {
	t.Helper()
	for _, l := range out {
		if strings.HasPrefix(l, status) && strings.Contains(l, part) {
			return
		}
	}
	t.Errorf("no %q line with %q in:\n%s", status, part, strings.Join(out, "\n"))
}

func TestEverythingSafePasses(t *testing.T) {
	out, code := lines(t, checker(safe(), nil))
	if code != 0 {
		t.Errorf("exit %d:\n%s", code, strings.Join(out, "\n"))
	}
	if want := 31; len(out) != want { // the heading, 29 checks, the totals
		t.Errorf("%d lines, want %d:\n%s", len(out), want, strings.Join(out, "\n"))
	}
	has(t, out, "pass", "every runner group refuses public repositories (Default, builds)")
	has(t, out, "pass", "[gh api orgs/homelabza/actions/runner-groups?per_page=100]")
	has(t, out, "pass", "main takes changes only by pull request, and cannot be force-pushed or deleted (rulesets)")
	has(t, out, "pass", "private vulnerability reporting is on")
	has(t, out, "pass", "published releases are immutable")
	has(t, out, "pass", "push protection (a pushed secret is refused) is on")
	has(t, out, "pass", "ghcr.io/homelabza/skirl-docker:1.0.0-rc.2 is public: anyone can pull it, with no account")
	has(t, out, "pass", "ghcr.io/homelabza/skirl-docker belongs to homelabza/skirl")
	has(t, out, "pass", "no code scanning alert is open  [gh api --paginate '"+codeScanning+"' --jq")
	has(t, out, "pass", "no secret scanning alert is open")
	has(t, out, "pass", "no Dependabot alert is open")
	if !strings.HasPrefix(out[len(out)-1], "29 passed, 0 failed, 0 could not be checked.") {
		t.Errorf("totals: %s", out[len(out)-1])
	}
}

func TestEachUnsafeSettingFails(t *testing.T) {
	ok := func(body string) Response { return Response{Status: 200, Body: []byte(body)} }
	for _, c := range []struct {
		name, path string
		answer     Response
		want       string
	}{
		{"a group allows public repositories", "orgs/homelabza/actions/runner-groups?per_page=100",
			ok(`{"total_count":1,"runner_groups":[{"name":"Default","allows_public_repositories":true}]}`), "runner groups that let public repositories use their runners: Default"},
		{"an enterprise group allows them", "orgs/homelabza/actions/runner-groups?per_page=100",
			ok(`{"total_count":1,"runner_groups":[{"name":"ent","inherited":true,"allows_public_repositories":false,"inherited_allows_public_repositories":true}]}`), "ent (from the enterprise)"},
		{"every repository may have its own runners", "orgs/homelabza/actions/permissions/self-hosted-runners", ok(`{"enabled_repositories":"all"}`), "every repository of the organisation may add self-hosted runners"},
		{"the repository has a runner", "repos/homelabza/skirl/actions/runners?per_page=100", ok(`{"total_count":1,"runners":[{"name":"gha-1"}]}`), "1 self-hosted runners of its own: gha-1"},
		{"first-timers only", "repos/homelabza/skirl/actions/permissions/fork-pr-contributor-approval", ok(`{"approval_policy":"first_time_contributors"}`), "approval_policy is first_time_contributors"},
		{"anyone opens pull requests", "repos/homelabza/skirl", ok(`{"has_pull_requests":true,"pull_request_creation_policy":"all"}`), "pull_request_creation_policy is all"},
		{"a fork's pull request is open", "repos/homelabza/skirl/pulls?state=open&per_page=100", ok(`[{"number":3,"head":{"repo":{"full_name":"someone/skirl"}}},{"number":4,"head":{"repo":null}}]`), "open pull requests from forks: #3, #4"},
		{"all actions allowed", "repos/homelabza/skirl/actions/permissions", ok(`{"enabled":true,"allowed_actions":"all","sha_pinning_required":true}`), "allowed_actions is all"},
		{"no SHA pinning", "repos/homelabza/skirl/actions/permissions", ok(`{"enabled":true,"allowed_actions":"selected","sha_pinning_required":false}`), "sha_pinning_required is false"},
		{"write token", "repos/homelabza/skirl/actions/permissions/workflow", ok(`{"default_workflow_permissions":"write","can_approve_pull_request_reviews":false}`), "default_workflow_permissions is write"},
		{"workflows approve", "repos/homelabza/skirl/actions/permissions/workflow", ok(`{"default_workflow_permissions":"read","can_approve_pull_request_reviews":true}`), "can_approve_pull_request_reviews is true"},
		{"RUNS_ON is set", "repos/homelabza/skirl/actions/variables?per_page=30&page=1", ok(`{"total_count":1,"variables":[{"name":"RUNS_ON","value":"[\"self-hosted\"]"}]}`), "RUNS_ON is a repository variable"},
		{"RUNS_ON from the organisation", "repos/homelabza/skirl/actions/organization-variables?per_page=30&page=1", ok(`{"total_count":1,"variables":[{"name":"RUNS_ON"}]}`), "RUNS_ON is an organisation variable shared with the repository"},
		{"no tag ruleset", "repos/homelabza/skirl/rulesets?targets=tag&includes_parents=true&per_page=100", ok(`[]`), "no active tag ruleset"},
		{"a ruleset only evaluating", "repos/homelabza/skirl/rulesets/7", ok(`{"name":"t","target":"tag","enforcement":"evaluate","conditions":{"ref_name":{"include":["refs/tags/v*"]}},"rules":[{"type":"creation"},{"type":"update"},{"type":"deletion"}]}`), "no active tag ruleset"},
		{"a ruleset without deletion", "repos/homelabza/skirl/rulesets/7", ok(`{"name":"t","target":"tag","enforcement":"active","conditions":{"ref_name":{"include":["refs/tags/v*"]}},"rules":[{"type":"creation"},{"type":"update"}]}`), "no active tag ruleset"},
		{"a ruleset for other tags", "repos/homelabza/skirl/rulesets/7", ok(`{"name":"t","target":"tag","enforcement":"active","conditions":{"ref_name":{"include":["refs/tags/release-*"]}},"rules":[{"type":"creation"},{"type":"update"},{"type":"deletion"}]}`), "no active tag ruleset"},
		{"main unprotected", "repos/homelabza/skirl/rules/branches/main?per_page=100", ok(`[]`), "main lacks the rules pull_request, non_fast_forward, deletion"},
		{"main may be force-pushed", "repos/homelabza/skirl/rules/branches/main?per_page=100", ok(`[{"type":"deletion"},{"type":"pull_request"}]`), "main lacks the rules non_fast_forward"},
		{"no private reporting", "repos/homelabza/skirl/private-vulnerability-reporting", ok(`{"enabled":false}`), "private vulnerability reporting is off"},
		{"mutable releases", "repos/homelabza/skirl/immutable-releases", Response{Status: 404, Body: []byte(`{"message":"Not Found"}`)}, "immutable releases are off"},
		{"no secret scanning", "repos/homelabza/skirl", ok(`{"has_pull_requests":false,"security_and_analysis":{"secret_scanning":{"status":"disabled"},"secret_scanning_push_protection":{"status":"enabled"},"dependabot_security_updates":{"status":"enabled"}}}`), "secret scanning is disabled"},
		{"no Dependabot security updates", "repos/homelabza/skirl", ok(`{"has_pull_requests":false,"security_and_analysis":{"secret_scanning":{"status":"enabled"},"secret_scanning_push_protection":{"status":"enabled"},"dependabot_security_updates":{"status":"disabled"}}}`), "Dependabot security updates (.github/dependabot.yml relies on them) is disabled"},
		{"an image of another repository", "orgs/homelabza/packages/container/skirl-docker", ok(`{"visibility":"public","repository":{"full_name":"homelabza/other"}}`), "ghcr.io/homelabza/skirl-docker is not linked to homelabza/skirl"},
		// Checks 19 to 21: an open alert, and a feature that is off or has
		// nothing to count from (GitHub's answers as it gave them).
		{"open code scanning alerts", codeScanning, ok(`[{"number":24,"state":"open","rule":{"id":"js/incomplete-multi-character-sanitization","severity":"warning","security_severity_level":"high"},"tool":{"name":"CodeQL"}},
			{"number":18,"state":"open","rule":{"id":"go/cookie-secure-not-set","severity":"warning","security_severity_level":"medium"}},{"number":9,"rule":{"id":"go/unhandled-writable-file-close","severity":"note"}}]`),
			"3 code scanning alerts are open: #24 js/incomplete-multi-character-sanitization (high), #18 go/cookie-secure-not-set (medium), #9 go/unhandled-writable-file-close (note) (Security → Code scanning: fix each, or dismiss it with its reason)"},
		{"code scanning off", codeScanning, gave(403, "Advanced Security must be enabled for this repository to use code scanning."),
			"code scanning is off, so no alert can be counted (GitHub: “Advanced Security must be enabled for this repository to use code scanning.”): on GitHub Free only a public repository has it"},
		{"code scanning off, in newer words", codeScanning, gave(403, "GitHub Code Security or GitHub Advanced Security must be enabled for this repository to use code scanning."), "code scanning is off"},
		{"code scanning not enabled", codeScanning, gave(403, "Code scanning is not enabled for this repository. Please enable code scanning in the repository settings."), "code scanning is off"},
		{"code scanning never ran", codeScanning, gave(404, "no analysis found"),
			"code scanning has no analysis, so no alert can be counted (GitHub: “no analysis found”): codeql.yml has not run on the default branch yet, or its upload failed"},
		{"an open secret scanning alert", secretScanning, ok(`[{"number":3,"state":"open","secret_type":"stripe_api_key","secret_type_display_name":"Stripe API Key"}]`),
			"1 secret scanning alert is open: #3 Stripe API Key (Security → Secret scanning: revoke a real secret first, then close the alert)"},
		{"secret scanning off", secretScanning, gave(404, "Secret scanning is disabled on this repository."),
			"secret scanning is off, so a pushed secret is not found (GitHub: “Secret scanning is disabled on this repository.”): setting 14"},
		{"an open Dependabot alert", dependabot, ok(`[{"number":7,"state":"open","dependency":{"package":{"ecosystem":"go","name":"golang.org/x/net"},"manifest_path":"go.mod"},"security_advisory":{"ghsa_id":"GHSA-aaaa-bbbb-cccc","severity":"medium"}}]`),
			"1 Dependabot alert is open: #7 golang.org/x/net (GHSA-aaaa-bbbb-cccc, medium) (Security → Dependabot"},
		{"Dependabot alerts off", dependabot, gave(403, "Dependabot alerts are disabled for this repository."),
			"Dependabot alerts are off, so a dependency with an advisory is not reported (GitHub: “Dependabot alerts are disabled for this repository.”): setting 14"},
	} {
		t.Run(c.name, func(t *testing.T) {
			answers := safe()
			answers[c.path] = c.answer
			out, code := lines(t, checker(answers, nil))
			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			has(t, out, "FAIL", c.want)
		})
	}
}

func TestSecondPageOfVariables(t *testing.T) {
	answers := safe()
	page := `{"total_count":31,"variables":[` + strings.Repeat(`{"name":"V"},`, 29) + `{"name":"V"}]}`
	answers["repos/homelabza/skirl/actions/variables?per_page=30&page=1"] = Response{Status: 200, Body: []byte(page)}
	answers["repos/homelabza/skirl/actions/variables?per_page=30&page=2"] = Response{Status: 200, Body: []byte(`{"total_count":31,"variables":[{"name":"RUNS_ON"}]}`)}
	out, _ := lines(t, checker(answers, nil))
	has(t, out, "FAIL", "RUNS_ON is a repository variable")
}

func TestWhatCannotBeChecked(t *testing.T) {
	answers := safe()
	answers["orgs/homelabza/actions/runner-groups?per_page=100"] = Response{Status: 403, Header: map[string]string{"x-accepted-github-permissions": "organization_self_hosted_runners=read"}, Body: []byte(`{"message":"Resource not accessible by personal access token"}`)}
	answers["orgs/homelabza/actions/permissions/self-hosted-runners"] = Response{Status: 404, Body: []byte(`{"message":"Not Found"}`)}
	answers["repos/homelabza/skirl"] = Response{Status: 200, Body: []byte(`{"has_pull_requests":true}`)}
	answers["repos/homelabza/skirl/actions/runners?per_page=100"] = Response{Err: "To get started with GitHub CLI, please run:  gh auth login"}
	answers["repos/homelabza/skirl/actions/permissions/workflow"] = Response{Status: 401}
	answers["repos/homelabza/skirl/actions/permissions"] = Response{Status: 200, Body: []byte(`<html>`)}
	answers["orgs/homelabza/actions/runner-groups?per_page=100"] = Response{Status: 403, Header: map[string]string{"x-accepted-github-permissions": "organization_self_hosted_runners=read"}}
	out, code := lines(t, checker(answers, nil))
	if code != 2 {
		t.Errorf("exit %d, want 2 (nothing failed, some unchecked):\n%s", code, strings.Join(out, "\n"))
	}
	has(t, out, "cannot check", "HTTP 403: the signed-in account cannot see it; it needs an organisation owner (classic token: admin:org; fine-grained: Self-hosted runners, read) (GitHub asks for organization_self_hosted_runners=read)")
	has(t, out, "cannot check", "HTTP 404")
	has(t, out, "cannot check", "no pull_request_creation_policy")
	has(t, out, "cannot check", "gh auth login")
	has(t, out, "cannot check", "HTTP 401: gh is not signed in")
	has(t, out, "cannot check", "not the JSON expected")
	// A missing field is never a pass.
	answers = safe()
	answers["repos/homelabza/skirl/actions/permissions/fork-pr-contributor-approval"] = Response{Status: 200, Body: []byte(`{}`)}
	answers["orgs/homelabza/actions/runner-groups?per_page=100"] = Response{Status: 200, Body: []byte(`{"total_count":1,"runner_groups":[{"name":"Default"}]}`)}
	out, _ = lines(t, checker(answers, nil))
	has(t, out, "cannot check", "no approval_policy")
	has(t, out, "cannot check", "whether these runner groups allow public repositories: Default")
}

// A clone of today's repository: names in two files, earlier commits
// naming them, and one made with a person's own address beside the
// project's commit address, a web merge and a bot's.
func dirtyTree(args ...string) (string, int) {
	joined := strings.Join(args, " ")
	switch {
	case args[0] == "grep" && strings.Contains(joined, namePattern):
		return "CONTRIBUTING.md\n.github/workflows/ci.yml\n", 0
	case args[0] == "log" && strings.Contains(joined, "-G"):
		return "1a2b3c4\n5d6e7f8\n", 0
	case args[0] == "log":
		return "1a2b3c4 1+owner@users.noreply.github.com noreply@github.com\n5d6e7f8 owner@mail.example owner@mail.example\n9a8b7c6 49699333+dependabot[bot]@users.noreply.github.com noreply@github.com\n3c4d5e6 no-reply@skirl.app no-reply@skirl.app\n", 0
	}
	return "", 0
}

func TestTheTree(t *testing.T) {
	out, _ := lines(t, checker(safe(), dirtyTree))
	has(t, out, "FAIL", "are in 2 files (.github/workflows/ci.yml, CONTRIBUTING.md): remove them")
	has(t, out, "FAIL", "2 commits name a runner, a host of the owner's domain or a home folder, and the history is published with the repository")
	has(t, out, "FAIL", "1 commits carry an author or committer address that is neither the project's commit address (no-reply@skirl.app) nor one of GitHub's no-reply addresses (5d6e7f8)")
	// A fresh history: nothing to find; the owner's commit carries the
	// project's address, a merge on GitHub the account's no-reply one.
	fresh := func(args ...string) (string, int) {
		switch {
		case args[0] == "grep":
			return "", 1
		case args[0] == "log" && slices.Contains(args, "-G"):
			return "", 0
		case args[0] == "log":
			return "0f1e2d3 no-reply@skirl.app no-reply@skirl.app\n4e5f6a7 44844166+owner@users.noreply.github.com noreply@github.com\n8b9c0d1 44844166+Owner@Users.Noreply.GitHub.com 44844166+owner@users.noreply.github.com\n", 0
		}
		return "", 0
	}
	out, code := lines(t, checker(safe(), fresh))
	if code != 0 {
		t.Errorf("exit %d:\n%s", code, strings.Join(out, "\n"))
	}
	has(t, out, "pass", "no file names a runner, a host of the owner's domain or a home folder")
	has(t, out, "pass", "no commit names a runner")
	has(t, out, "pass", "every commit's author and committer is the project's commit address (no-reply@skirl.app) or a GitHub no-reply address")
	// Six commits with a person's own address: five are named.
	many := func(args ...string) (string, int) {
		if args[0] == "grep" {
			return "", 1
		}
		if slices.Contains(args, "-G") {
			return "", 0
		}
		return strings.Repeat("abc1234 me@mail.example noreply@github.com\n", 6), 0
	}
	out, _ = lines(t, checker(safe(), many))
	has(t, out, "FAIL", "6 commits carry an author or committer address that is neither the project's commit address (no-reply@skirl.app) nor one of GitHub's no-reply addresses (abc1234, abc1234, abc1234, abc1234, abc1234, …)")
	broken := func(...string) (string, int) { return "", 128 }
	out, _ = lines(t, checker(safe(), broken))
	has(t, out, "cannot check", "git grep failed")
	has(t, out, "cannot check", "git log failed")
}

// The tree checks with real git, in a repository made the way the public
// one is (going-public.md, step 3: one commit of the tree, by
// git commit-tree, with the project's commit address): it passes, and so
// does a merge on GitHub after it; a binary file with a home folder's path,
// or a commit with a person's own address, fails.
func TestTheTreeChecksWithGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	// As on the owner's Mac: a UTF-8 locale, and none of his configuration.
	t.Setenv("LC_ALL", "en_US.UTF-8")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	project := []string{"GIT_AUTHOR_NAME=Owner", "GIT_AUTHOR_EMAIL=no-reply@skirl.app", "GIT_COMMITTER_NAME=Owner", "GIT_COMMITTER_EMAIL=no-reply@skirl.app"}
	tree := func(args ...string) (string, int) { return GitIn(dir, args...) }
	run := func(with []string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), with...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	statuses := func() []string {
		var s []string
		c := Checker{Tree: tree}
		for _, r := range slices.Concat(c.treeNames(), c.historyNames(), c.historyAddresses()) {
			s = append(s, r.Status)
		}
		return s
	}
	run(nil, "init", "-q")
	write("docs/api.md", "GET /api/v1/users/{id}\n")
	write("data/test.db", "SQLite format 3\x00\x01\x02 SQLite at /data/skirl.db\x00")
	write("scripts/goingpublic/tree.go", namePattern+"\n")
	run(nil, "add", "-A")
	commit := run(project, "commit-tree", run(nil, "write-tree"), "-m", "Skirl 1.0.0-rc.1")
	run(nil, "update-ref", "refs/heads/main", commit)
	run(nil, "symbolic-ref", "HEAD", "refs/heads/main")
	if got := run(nil, "rev-list", "--count", "--all"); got != "1" {
		t.Fatalf("%s commits, want 1", got)
	}
	if got := statuses(); !slices.Equal(got, []string{"pass", "pass", "pass"}) {
		t.Errorf("a fresh history of one commit: %v", got)
	}
	// A test database made in a scratch folder named after a home folder.
	// Its bytes are not UTF-8, as no SQLite file's are.
	write("data/test.db", "SQLite format 3\x00\x10\x00\x02\x02\x00@  \x00\x00\x00\xd7\x00\xff\xfe SQLite at /private/tmp/claude-1/-Users-someone-project/skirl.db\x00")
	run(nil, "add", "-A")
	if got := statuses(); got[0] != "FAIL" {
		t.Errorf("a binary file with a home folder's path: %v", got)
	}
	run(nil, "reset", "-q", "--hard")
	// A merge in the web interface while the account keeps its addresses
	// private: the account's no-reply address, and GitHub's as committer.
	write("CHANGELOG.md", "# Changelog\n")
	run(nil, "add", "-A")
	run([]string{"GIT_AUTHOR_NAME=Owner", "GIT_AUTHOR_EMAIL=1+owner@users.noreply.github.com", "GIT_COMMITTER_NAME=GitHub", "GIT_COMMITTER_EMAIL=noreply@github.com"}, "commit", "-q", "-m", "A web merge")
	if got := statuses(); !slices.Equal(got, []string{"pass", "pass", "pass"}) {
		t.Errorf("the project's commit and a merge on GitHub: %v", got)
	}
	// A merge in the web interface with the person's own address.
	write("README.md", "Skirl\n")
	run(nil, "add", "-A")
	run([]string{"GIT_AUTHOR_NAME=Owner", "GIT_AUTHOR_EMAIL=owner@mail.example", "GIT_COMMITTER_NAME=GitHub", "GIT_COMMITTER_EMAIL=noreply@github.com"}, "commit", "-q", "-m", "Another web merge")
	if got := statuses(); !slices.Equal(got, []string{"pass", "pass", "FAIL"}) {
		t.Errorf("a commit with a person's own address: %v", got)
	}
}

// Check 18 takes the project's commit address and GitHub's no-reply
// addresses, and nothing else: not a person's own address, not a look-alike
// of either, not another address at the project's domain.
func TestTheCommitAddresses(t *testing.T) {
	for address, want := range map[string]string{
		"no-reply@skirl.app":                                    "pass",
		"No-Reply@Skirl.app":                                    "pass", // the same address, in another case
		"1+owner@users.noreply.github.com":                      "pass",
		"44844166+Owner@Users.Noreply.GitHub.com":               "pass",
		"owner@users.noreply.github.com":                        "pass", // an account made before 18 July 2017
		"49699333+dependabot[bot]@users.noreply.github.com":     "pass",
		"41898282+github-actions[bot]@users.noreply.github.com": "pass",
		"noreply@github.com":                                    "pass", // the web interface's committer
		"owner@mail.example":                                    "FAIL", // a person's own
		"no-reply@skirl.app.example":                            "FAIL",
		"No-Reply@other.app":                                    "FAIL",
		"no-reply@skirl.apps":                                   "FAIL",
		"no-reply+owner@skirl.app":                              "FAIL",
		"owner.no-reply@skirl.app":                              "FAIL",
		"support@skirl.app":                                     "FAIL", // the project's, but not for commits
		"no-reply@mail.skirl.app":                               "FAIL",
		"owner@users.noreply.github.com.example":                "FAIL",
		"owner@mail.example@users.noreply.github.com":           "FAIL",
		"owner.name@users.noreply.github.com":                   "FAIL",
		"1+owner@noreply.github.com":                            "FAIL",
		"noreply@github.com.example":                            "FAIL",
	} {
		for _, line := range []string{"abc1234 " + address + " noreply@github.com", "abc1234 1+owner@users.noreply.github.com " + address} {
			tree := func(args ...string) (string, int) { return line + "\n", 0 }
			r := Checker{Tree: tree}.historyAddresses()
			if len(r) != 1 || r[0].Status != want {
				t.Errorf("%q: %+v, want %s", line, r, want)
			}
		}
	}
	// A commit without an address at all, or with one field missing.
	for _, line := range []string{"abc1234  noreply@github.com", "abc1234 no-reply@skirl.app"} {
		r := Checker{Tree: func(...string) (string, int) { return line + "\n", 0 }}.historyAddresses()
		if len(r) != 1 || r[0].Status != "FAIL" {
			t.Errorf("%q: %+v", line, r)
		}
	}
}

// The address is written once, in commit-address.txt; a file that does not
// hold exactly one is never read as some address.
func TestTheCommitAddressFile(t *testing.T) {
	if got, err := commitAddress(commitAddressFile); got != "no-reply@skirl.app" || err != nil {
		t.Errorf("commit-address.txt: %q, %v", got, err)
	}
	for _, file := range []string{"", "# only a comment\n", "a@b.example\nc@d.example\n", "no-reply at skirl.app\n", "no-reply@skirl\n", "<no-reply@skirl.app>\n"} {
		if got, err := commitAddress(file); err == nil {
			t.Errorf("%q: read as %q", file, got)
		}
	}
}

// The guide and CONTRIBUTING.md write the address the check accepts, and no
// other address at the project's domain but the support address: a change
// of commit-address.txt fails here until they follow it.
func TestTheDocumentsNameTheCommitAddress(t *testing.T) {
	project, err := commitAddress(commitAddressFile)
	if err != nil {
		t.Fatal(err)
	}
	domain := regexp.MustCompile(`[A-Za-z0-9._+-]+@skirl\.app\b`)
	for _, f := range []string{"docs/security/going-public.md", "CONTRIBUTING.md"} {
		b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), project) {
			t.Errorf("%s does not name the project's commit address, %s", f, project)
		}
		for _, a := range domain.FindAllString(string(b), -1) {
			if a != project && a != "support@skirl.app" {
				t.Errorf("%s names %s, which is neither the commit address (%s) nor the support address", f, a, project)
			}
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "security", "going-public.md"))
	if err != nil {
		t.Fatal(err)
	}
	// The owner runs these by hand, in zsh on a Mac: there "$commit:refs/…"
	// is $commit with the :r modifier, and the push names no commit.
	if m := regexp.MustCompile(`\$[A-Za-z_][A-Za-z0-9_]*:[A-Za-z&]`).FindString(string(b)); m != "" {
		t.Errorf("going-public.md: %q reads as a zsh modifier; write ${name}:", m)
	}
	// Step 3's commit and the fresh clone; step 0's check of the clone.
	for _, want := range []string{"addr=" + project + "\n", "git config user.email " + project + "\n", "Expect `" + project + "`."} {
		if !strings.Contains(string(b), want) {
			t.Errorf("going-public.md: no %q", want)
		}
	}
}

// CI9: no file of the tree names the runners, the owner's hosts or a home
// folder, the security review and the test databases included.
func TestSEC1_CI9_NoRunnerHostOrHomeFolderInTheTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	r := Checker{Tree: Git}.treeNames()
	if len(r) != 1 || r[0].Status != "pass" {
		t.Errorf("%+v", r)
	}
}

func TestParseInclude(t *testing.T) {
	// As gh 2.104.0 prints a refusal (recorded with a made-up token).
	out := []byte("HTTP/2.0 401 Unauthorized\nAccess-Control-Allow-Origin: *\r\nContent-Type: application/json; charset=utf-8\r\nX-Accepted-Github-Permissions: administration=read\r\n\r\n{\n  \"message\": \"Bad credentials\",\n  \"status\": \"401\"\n}")
	r := ParseInclude(out, "gh: Bad credentials (HTTP 401)")
	if r.Status != 401 || r.Header["x-accepted-github-permissions"] != "administration=read" || !strings.HasPrefix(string(r.Body), "{\n  \"message\"") {
		t.Errorf("%+v", r)
	}
	if r := ParseInclude(nil, "gh: command not found\n"); r.Err != "gh: command not found" {
		t.Errorf("%+v", r)
	}
}

// The script as the owner runs it, with a gh that answers from files and a
// fake ghcr.io that holds both images at the clone's VERSION: the real exec
// of gh, the parsing of its output, the version read, and the exit status.
func TestTheScriptWithAStubGH(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	v, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	version := strings.TrimSpace(string(v))
	registry := httptest.NewServer(fakeGHCR(map[string][]string{"homelabza/skirl": {version}, "homelabza/skirl-docker": {version}}))
	defer registry.Close()
	dir := t.TempDir()
	answers := map[string]string{}
	name := regexp.MustCompile(`[^A-Za-z0-9]`)
	for path, r := range safe() {
		f := name.ReplaceAllString(path, "_")
		answers[path] = f
		if err := os.WriteFile(filepath.Join(dir, f), append([]byte("HTTP/2.0 200 OK\nContent-Type: application/json\r\n\r\n"), r.Body...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// gh api --method GET --include -H <header> <path>: the answer's file, or a 404 as gh prints it.
	stub := `#!/bin/sh
[ "$1 $2 $3 $4 $5" = "api --method GET --include -H" ] || { echo "unexpected: $*" >&2; exit 3; }
f=$(printf '%s' "$7" | tr -c 'A-Za-z0-9' '_')
if [ -f "` + dir + `/$f" ]; then cat "` + dir + `/$f"; exit 0; fi
printf 'HTTP/2.0 404 Not Found\nContent-Type: application/json\r\n\r\n{"message":"Not Found"}'
echo "gh: Not Found (HTTP 404)" >&2
exit 1
`
	bin := filepath.Join(dir, "gh")
	if err := os.WriteFile(bin, []byte(stub), 0o700); err != nil {
		t.Fatal(err)
	}
	// The three tree checks read this clone as it is (in a clone of the old
	// repository the history fails; in the fresh one nothing does);
	// everything from GitHub passes.
	tree := 0
	real := Checker{Tree: Git}
	for _, r := range slices.Concat(real.treeNames(), real.historyNames(), real.historyAddresses()) {
		if r.Status == "FAIL" {
			tree++
		}
	}
	cmd := exec.Command("sh", "../check-going-public.sh", repo)
	cmd.Env = append(os.Environ(), "GH="+bin, "GHCR="+registry.URL)
	out, err := cmd.CombinedOutput()
	text := string(out)
	var exit *exec.ExitError
	if tree > 0 && (err == nil || !errorsAs(err, &exit) || exit.ExitCode() != 1) || tree == 0 && err != nil {
		t.Fatalf("exit: %v, with %d tree checks failing:\n%s", err, tree, text)
	}
	got := strings.Split(strings.TrimSpace(text), "\n")
	has(t, got, "pass", "every runner group refuses public repositories")
	has(t, got, "pass", "no repository variable RUNS_ON")
	has(t, got, "pass", "ghcr.io/homelabza/skirl:"+version+" is public")
	if want := fmt.Sprintf("%d passed, %d failed, 0 could not be checked.", 29-tree, tree); !strings.Contains(text, want) {
		t.Errorf("want %q:\n%s", want, text)
	}
	// Without the answers: everything from GitHub is "cannot check", nothing
	// passes for want of an answer; immutable releases fail, as GitHub's 404
	// means they are off. The images' visibility, asked of ghcr.io, passes.
	for _, f := range answers {
		_ = os.Remove(filepath.Join(dir, f))
	}
	cmd = exec.Command("sh", "../check-going-public.sh", repo)
	cmd.Env = append(os.Environ(), "GH="+bin, "GHCR="+registry.URL)
	out, _ = cmd.CombinedOutput()
	if want := fmt.Sprintf("%d passed, %d failed, 19 could not be checked.", 5-tree, tree+1); !strings.Contains(string(out), want) {
		t.Errorf("with every answer a 404, want %q:\n%s", want, out)
	}
}

func errorsAs(err error, target **exec.ExitError) bool {
	e, ok := err.(*exec.ExitError) //nolint:errorlint // exec returns it unwrapped
	if ok {
		*target = e
	}
	return ok
}
