// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"slices"
	"strings"
)

// Permissions each request needs, as GitHub's REST reference names them
// (classic scope; fine-grained permission).
const (
	needOrgRunners = "an organisation owner (classic token: admin:org; fine-grained: Self-hosted runners, read)"
	needOrgAdmin   = "an organisation owner (classic token: admin:org; fine-grained: Administration of the organisation, read)"
	needRepoAdmin  = "the repository's admin (classic token: repo; fine-grained: Administration, read)"
	needMetadata   = "read access (fine-grained: Metadata, read)"
	needPulls      = "read access (fine-grained: Pull requests, read)"
	needVariables  = "the repository's admin (classic token: repo; fine-grained: Variables, read)"
)

// 1. Every runner group of the organisation refuses public repositories,
// whatever a pull request's workflow names in runs-on.
func (c Checker) runnerGroups() []Result {
	path := "orgs/" + c.Org + "/actions/runner-groups?per_page=100"
	var v struct {
		TotalCount   *int `json:"total_count"`
		RunnerGroups []struct {
			Name                     string `json:"name"`
			AllowsPublic             *bool  `json:"allows_public_repositories"`
			Inherited                bool   `json:"inherited"`
			InheritedAllowsPublicRep *bool  `json:"inherited_allows_public_repositories"`
		} `json:"runner_groups"`
	}
	if r, ok := c.get(path, needOrgRunners, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path
	if v.TotalCount == nil || *v.TotalCount > len(v.RunnerGroups) {
		return []Result{{"cannot check", "the answer does not list every runner group", cmd}}
	}
	var open, unknown, names []string
	for _, g := range v.RunnerGroups {
		names = append(names, g.Name)
		switch {
		case g.AllowsPublic == nil:
			unknown = append(unknown, g.Name)
		case *g.AllowsPublic:
			open = append(open, g.Name)
		case g.Inherited && (g.InheritedAllowsPublicRep == nil || *g.InheritedAllowsPublicRep):
			open = append(open, g.Name+" (from the enterprise)")
		}
	}
	switch {
	case len(open) > 0:
		return []Result{fail("runner groups that let public repositories use their runners: "+strings.Join(open, ", ")+" (Settings → Actions → Runner groups → Allow public repositories: off)", cmd)}
	case len(unknown) > 0:
		return []Result{{"cannot check", "the answer does not say whether these runner groups allow public repositories: " + strings.Join(unknown, ", "), cmd}}
	case len(names) == 0:
		return []Result{pass("the organisation has no runner groups", cmd)}
	}
	return []Result{pass("every runner group refuses public repositories ("+strings.Join(names, ", ")+")", cmd)}
}

// 2. The organisation lets no repository have runners of its own, or not this one.
func (c Checker) repoRunnerPolicy() []Result {
	path := "orgs/" + c.Org + "/actions/permissions/self-hosted-runners"
	var v struct {
		Enabled *string `json:"enabled_repositories"`
	}
	if r, ok := c.get(path, needOrgAdmin, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path
	switch {
	case v.Enabled == nil:
		return []Result{{"cannot check", "the answer has no enabled_repositories", cmd}}
	case *v.Enabled == "none":
		return []Result{pass("no repository of the organisation may have self-hosted runners of its own", cmd)}
	case *v.Enabled == "all":
		return []Result{fail("every repository of the organisation may add self-hosted runners of its own, which no runner group covers (Settings → Actions → Runners: repository-level runners disabled, or selected without "+c.Repo+")", cmd)}
	}
	listPath := path + "/repositories?per_page=100"
	var list struct {
		TotalCount   *int `json:"total_count"`
		Repositories []struct {
			FullName string `json:"full_name"`
		} `json:"repositories"`
	}
	if r, ok := c.get(listPath, needOrgAdmin, &list); !ok {
		return []Result{r}
	}
	if list.TotalCount == nil || *list.TotalCount > len(list.Repositories) {
		return []Result{{"cannot check", "the answer does not list every repository allowed runners of its own", "gh api " + listPath}}
	}
	for _, r := range list.Repositories {
		if strings.EqualFold(r.FullName, c.Repo) {
			return []Result{fail(c.Repo+" is among the repositories allowed self-hosted runners of their own", "gh api "+listPath)}
		}
	}
	return []Result{pass(c.Repo+" may not have self-hosted runners of its own (only selected repositories may)", "gh api "+listPath)}
}

// 3. The repository has no self-hosted runners of its own.
func (c Checker) repoRunners() []Result {
	path := "repos/" + c.Repo + "/actions/runners?per_page=100"
	var v struct {
		TotalCount *int `json:"total_count"`
		Runners    []struct {
			Name string `json:"name"`
		} `json:"runners"`
	}
	if r, ok := c.get(path, needRepoAdmin, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path
	if v.TotalCount == nil {
		return []Result{{"cannot check", "the answer has no total_count", cmd}}
	}
	if *v.TotalCount > 0 {
		var names []string
		for _, r := range v.Runners {
			names = append(names, r.Name)
		}
		return []Result{fail(fmt.Sprintf("the repository has %d self-hosted runners of its own: %s (remove them: Settings → Actions → Runners)", *v.TotalCount, strings.Join(names, ", ")), cmd)}
	}
	return []Result{pass("the repository has no self-hosted runners of its own", cmd)}
}

// 4. Every outside contributor's pull request waits for approval before a workflow runs.
func (c Checker) forkApproval() []Result {
	path := "repos/" + c.Repo + "/actions/permissions/fork-pr-contributor-approval"
	var v struct {
		Policy *string `json:"approval_policy"`
	}
	if r, ok := c.get(path, needRepoAdmin, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path
	switch {
	case v.Policy == nil:
		return []Result{{"cannot check", "the answer has no approval_policy", cmd}}
	case *v.Policy == "all_external_contributors":
		return []Result{pass("workflows of every outside contributor's pull request wait for approval (all_external_contributors)", cmd)}
	}
	return []Result{fail("approval_policy is "+*v.Policy+": set Settings → Actions → General → Approval for running fork pull request workflows to All external contributors", cmd)}
}

// 5. Only collaborators may open pull requests (or pull requests are off).
func (c Checker) pullRequests() []Result {
	path := "repos/" + c.Repo
	var v struct {
		HasPullRequests *bool   `json:"has_pull_requests"`
		Policy          *string `json:"pull_request_creation_policy"`
	}
	if r, ok := c.get(path, needMetadata, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path + " --jq '{has_pull_requests, pull_request_creation_policy}'"
	switch {
	case v.HasPullRequests != nil && !*v.HasPullRequests:
		return []Result{pass("pull requests are switched off", cmd)}
	case v.Policy == nil:
		return []Result{{"cannot check", "the answer has no pull_request_creation_policy (GitHub added it in February 2026)", cmd}}
	case *v.Policy == "collaborators_only":
		return []Result{pass("only collaborators may open pull requests (collaborators_only)", cmd)}
	}
	return []Result{fail("pull_request_creation_policy is "+*v.Policy+": set Settings → General → Pull requests → who can create them to Collaborators only", cmd)}
}

// 6. No pull request from a fork is open: its next push would run workflows once public.
func (c Checker) openForkPulls() []Result {
	path := "repos/" + c.Repo + "/pulls?state=open&per_page=100"
	var v []struct {
		Number int `json:"number"`
		Head   struct {
			Repo *struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
	}
	if r, ok := c.get(path, needPulls, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path
	if len(v) == 100 {
		return []Result{{"cannot check", "100 or more pull requests are open; look through them", cmd}}
	}
	var forks []string
	for _, p := range v {
		if p.Head.Repo == nil || !strings.EqualFold(p.Head.Repo.FullName, c.Repo) {
			forks = append(forks, fmt.Sprintf("#%d", p.Number))
		}
	}
	if len(forks) > 0 {
		return []Result{fail("open pull requests from forks: "+strings.Join(forks, ", ")+" (close them first)", cmd)}
	}
	return []Result{pass(fmt.Sprintf("no pull request from a fork is open (%d open)", len(v)), cmd)}
}

// 7. Only chosen actions run, each pinned to a full commit SHA.
func (c Checker) actionsPermissions() []Result {
	path := "repos/" + c.Repo + "/actions/permissions"
	var v struct {
		Allowed *string `json:"allowed_actions"`
		Pinning *bool   `json:"sha_pinning_required"`
	}
	if r, ok := c.get(path, needRepoAdmin, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path
	var out []Result
	switch {
	case v.Allowed == nil:
		out = append(out, Result{"cannot check", "the answer has no allowed_actions (Actions may be off)", cmd})
	case *v.Allowed == "selected" || *v.Allowed == "local_only":
		out = append(out, pass("only chosen actions may run (allowed_actions: "+*v.Allowed+")", cmd))
	default:
		out = append(out, fail("allowed_actions is "+*v.Allowed+": allow only the actions the workflows use (Settings → Actions → General → Allow select actions)", cmd))
	}
	switch {
	case v.Pinning == nil:
		out = append(out, Result{"cannot check", "the answer has no sha_pinning_required", cmd})
	case *v.Pinning:
		out = append(out, pass("every action must be pinned to a full commit SHA", cmd))
	default:
		out = append(out, fail("sha_pinning_required is false: require actions pinned to a full-length commit SHA (Settings → Actions → General)", cmd))
	}
	return out
}

// 8. A workflow's token reads by default and cannot approve pull requests.
func (c Checker) workflowPermissions() []Result {
	path := "repos/" + c.Repo + "/actions/permissions/workflow"
	var v struct {
		Default *string `json:"default_workflow_permissions"`
		Approve *bool   `json:"can_approve_pull_request_reviews"`
	}
	if r, ok := c.get(path, needRepoAdmin, &v); !ok {
		return []Result{r}
	}
	cmd := "gh api " + path
	var out []Result
	switch {
	case v.Default == nil:
		out = append(out, Result{"cannot check", "the answer has no default_workflow_permissions", cmd})
	case *v.Default == "read":
		out = append(out, pass("a workflow's GITHUB_TOKEN can only read unless the workflow asks for more", cmd))
	default:
		out = append(out, fail("default_workflow_permissions is "+*v.Default+": set Settings → Actions → General → Workflow permissions to Read repository contents", cmd))
	}
	switch {
	case v.Approve == nil:
		out = append(out, Result{"cannot check", "the answer has no can_approve_pull_request_reviews", cmd})
	case !*v.Approve:
		out = append(out, pass("workflows cannot approve pull requests", cmd))
	default:
		out = append(out, fail("can_approve_pull_request_reviews is true: untick Allow GitHub Actions to create and approve pull requests", cmd))
	}
	return out
}

// 9. RUNS_ON is gone: not a repository variable, nor an organisation one shared with it.
func (c Checker) runsOn() []Result {
	var out []Result
	for _, list := range []struct{ path, is, isNot string }{
		{"repos/" + c.Repo + "/actions/variables", "a repository variable", "no repository variable RUNS_ON"},
		{"repos/" + c.Repo + "/actions/organization-variables", "an organisation variable shared with the repository", "no organisation variable RUNS_ON is shared with the repository"},
	} {
		names, r, ok := c.variables(list.path)
		if !ok {
			out = append(out, r)
			continue
		}
		cmd := "gh api " + list.path + " --jq '.variables[].name'"
		if slices.Contains(names, "RUNS_ON") {
			out = append(out, fail("RUNS_ON is "+list.is+": delete it, so every job runs on GitHub's runners", cmd))
		} else {
			out = append(out, pass(list.isNot, cmd))
		}
	}
	return out
}

// variables lists every variable's name, page by page.
func (c Checker) variables(path string) ([]string, Result, bool) {
	var names []string
	for page := 1; page <= 20; page++ {
		var v struct {
			TotalCount *int `json:"total_count"`
			Variables  []struct {
				Name string `json:"name"`
			} `json:"variables"`
		}
		if r, ok := c.get(fmt.Sprintf("%s?per_page=30&page=%d", path, page), needVariables, &v); !ok {
			return nil, r, false
		}
		if v.TotalCount == nil {
			return nil, Result{"cannot check", "the answer has no total_count", "gh api " + path}, false
		}
		for _, x := range v.Variables {
			names = append(names, x.Name)
		}
		if len(v.Variables) < 30 || len(names) >= *v.TotalCount {
			return names, Result{}, true
		}
	}
	return nil, Result{"cannot check", "more than 600 variables", "gh api " + path}, false
}

// 10. Only the owner can make or move a version tag: the attestation's
// --source-ref refs/tags/v… (docs/install.md) is worth what that is.
func (c Checker) tagRuleset() []Result {
	path := "repos/" + c.Repo + "/rulesets?targets=tag&includes_parents=true&per_page=100"
	var list []struct {
		ID int `json:"id"`
	}
	if r, ok := c.get(path, needMetadata, &list); !ok {
		return []Result{r}
	}
	for _, rs := range list {
		one := fmt.Sprintf("repos/%s/rulesets/%d", c.Repo, rs.ID)
		var v struct {
			Name        string `json:"name"`
			Target      string `json:"target"`
			Enforcement string `json:"enforcement"`
			Conditions  struct {
				RefName struct {
					Include []string `json:"include"`
					Exclude []string `json:"exclude"`
				} `json:"ref_name"`
			} `json:"conditions"`
			Rules []struct {
				Type string `json:"type"`
			} `json:"rules"`
		}
		if r, ok := c.get(one, needMetadata, &v); !ok {
			return []Result{r}
		}
		covers := slices.Contains(v.Conditions.RefName.Include, "refs/tags/v*") || slices.Contains(v.Conditions.RefName.Include, "~ALL")
		var types []string
		for _, r := range v.Rules {
			types = append(types, r.Type)
		}
		if v.Target == "tag" && v.Enforcement == "active" && covers && len(v.Conditions.RefName.Exclude) == 0 &&
			slices.Contains(types, "creation") && slices.Contains(types, "update") && slices.Contains(types, "deletion") {
			return []Result{pass(fmt.Sprintf("the tag ruleset %q guards refs/tags/v*: creating, moving and deleting a version tag needs its bypass", v.Name), "gh api "+one)}
		}
	}
	return []Result{fail("no active tag ruleset restricts creating, moving and deleting refs/tags/v* (Settings → Rules → Rulesets → New tag ruleset)", "gh api "+path)}
}
