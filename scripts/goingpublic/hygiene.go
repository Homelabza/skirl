// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"slices"
	"strings"
)

// The release's hygiene (SEC3, section C; the review's "GitHub settings this
// review cannot see"): what the release gate, SECURITY.md and the install
// guide rely on. docs/security/going-public.md, settings 11 to 15.

const (
	needSecurity = "the repository's admin (classic token: repo; fine-grained: Administration, read)"
	needPackages = "the read:packages scope of a classic token (gh auth refresh -h github.com -s read:packages)"
)

// 11. main takes changes only through a pull request and is never forced or
// deleted: "on main" and "CI passed on main" are what a release tag needs.
func (c Checker) mainBranch() []Result {
	path := "repos/" + c.Repo + "/rules/branches/main?per_page=100"
	var rules []struct {
		Type string `json:"type"`
	}
	if r, ok := c.get(path, needMetadata, &rules); !ok {
		return []Result{r}
	}
	var types []string
	for _, r := range rules {
		types = append(types, r.Type)
	}
	var missing []string
	for _, want := range []string{"pull_request", "non_fast_forward", "deletion"} {
		if !slices.Contains(types, want) {
			missing = append(missing, want)
		}
	}
	if len(missing) == 0 {
		return []Result{pass("main takes changes only by pull request, and cannot be force-pushed or deleted (rulesets)", "gh api "+path)}
	}
	// Classic branch protection does the same.
	classic := "repos/" + c.Repo + "/branches/main/protection"
	var p struct {
		Reviews *struct{} `json:"required_pull_request_reviews"`
		Force   *struct {
			Enabled bool `json:"enabled"`
		} `json:"allow_force_pushes"`
		Deletions *struct {
			Enabled bool `json:"enabled"`
		} `json:"allow_deletions"`
	}
	if _, ok := c.get(classic, needRepoAdmin, &p); ok && p.Reviews != nil && p.Force != nil && !p.Force.Enabled && p.Deletions != nil && !p.Deletions.Enabled {
		return []Result{pass("main takes changes only by pull request, and cannot be force-pushed or deleted (branch protection)", "gh api "+classic)}
	}
	return []Result{fail("main lacks the rules "+strings.Join(missing, ", ")+": a push or a force-push to main would skip review, and a release tag only needs to be on main (Settings → Rules → Rulesets → New branch ruleset for main: Restrict deletions, Block force pushes, Require a pull request before merging)", "gh api "+path)}
}

// 12. Security problems can be reported privately, as SECURITY.md says.
func (c Checker) vulnerabilityReporting() []Result {
	path := "repos/" + c.Repo + "/private-vulnerability-reporting"
	var v struct {
		Enabled *bool `json:"enabled"`
	}
	if r, ok := c.get(path, needMetadata, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path
	switch {
	case v.Enabled == nil:
		return []Result{{"cannot check", "the answer has no enabled", cmd}}
	case *v.Enabled:
		return []Result{pass("private vulnerability reporting is on (SECURITY.md relies on it)", cmd)}
	}
	return []Result{fail("private vulnerability reporting is off, though SECURITY.md tells people to use it (Settings → Advanced Security → Private vulnerability reporting: Enable)", cmd)}
}

// 13. A published release's files and tag cannot be changed.
func (c Checker) immutableReleases() []Result {
	path := "repos/" + c.Repo + "/immutable-releases"
	cmd := "gh api " + path
	r := c.API(path)
	if r.Err == "" && r.Status == 404 {
		return []Result{fail("immutable releases are off: a published release's files and tag could still be replaced (Settings → General → Releases → Enable release immutability). GitHub answers 404 too when the account is not the repository's admin", cmd)}
	}
	var v struct {
		Enabled *bool `json:"enabled"`
	}
	if res, ok := c.get(path, needRepoAdmin, &v); !ok {
		return []Result{res}
	}
	if v.Enabled == nil || !*v.Enabled {
		return []Result{fail("immutable releases are off (Settings → General → Releases → Enable release immutability)", cmd)}
	}
	return []Result{pass("published releases are immutable: their files and tag cannot be changed", cmd)}
}

// 14. Secret scanning and its push protection, and Dependabot's security
// updates, which .github/dependabot.yml relies on.
func (c Checker) securityAnalysis() []Result {
	path := "repos/" + c.Repo
	var v struct {
		SA *map[string]struct {
			Status string `json:"status"`
		} `json:"security_and_analysis"`
	}
	if r, ok := c.get(path, needMetadata, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path + " --jq .security_and_analysis"
	if v.SA == nil {
		return []Result{{"cannot check", "the answer has no security_and_analysis: GitHub shows it only to " + needSecurity, cmd}}
	}
	var out []Result
	for _, f := range []struct{ key, what, fix string }{
		{"secret_scanning", "secret scanning", "Settings → Advanced Security → Secret Protection"},
		{"secret_scanning_push_protection", "push protection (a pushed secret is refused)", "Settings → Advanced Security → Push protection"},
		{"dependabot_security_updates", "Dependabot security updates (.github/dependabot.yml relies on them)", "Settings → Advanced Security → Dependabot security updates"},
	} {
		switch s := (*v.SA)[f.key].Status; s {
		case "enabled":
			out = append(out, pass(f.what+" is on", cmd))
		case "":
			out = append(out, Result{"cannot check", "the answer does not say whether " + f.what + " is on", cmd})
		default:
			out = append(out, fail(f.what+" is "+s+" ("+f.fix+")", cmd))
		}
	}
	return out
}

// 15. The images are public, so a user can pull what the docs name, and
// belong to this repository, whose workflows are the only ones that may
// write them.
func (c Checker) packages() []Result {
	var out []Result
	for _, name := range []string{"skirl", "skirl-docker"} {
		path := "orgs/" + c.Org + "/packages/container/" + name
		cmd := "gh api " + path + " --jq '{visibility, repository: .repository.full_name}'"
		var v struct {
			Visibility *string `json:"visibility"`
			Repository *struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
		}
		if r, ok := c.get(path, needPackages, &v); !ok {
			if r.Status == "cannot check" && strings.Contains(r.What, "HTTP 404") {
				r.What = "ghcr.io/" + c.Org + "/" + name + " is not there: nothing is published yet, or the account lacks " + needPackages
			}
			r.Cmd = cmd
			out = append(out, r)
			continue
		}
		switch {
		case v.Visibility == nil:
			out = append(out, Result{"cannot check", "the answer has no visibility", cmd})
		case *v.Visibility != "public":
			out = append(out, fail(fmt.Sprintf("ghcr.io/%s/%s is %s: nobody can pull what the install guide names (the package's settings → Change visibility)", c.Org, name, *v.Visibility), cmd))
		case v.Repository == nil || !strings.EqualFold(v.Repository.FullName, c.Repo):
			out = append(out, fail(fmt.Sprintf("ghcr.io/%s/%s is not linked to %s: its access does not follow the repository's (the package's settings → Manage Actions access)", c.Org, name, c.Repo), cmd))
		default:
			out = append(out, pass(fmt.Sprintf("ghcr.io/%s/%s is public and belongs to %s", c.Org, name, c.Repo), cmd))
		}
	}
	return out
}
