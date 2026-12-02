// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Checks 19 to 21 (SEC4, section 3.2): no alert of code scanning, secret
// scanning or Dependabot is open, so none is left unread. Each list is read
// to its last page. An answer that says the feature is off, or has nothing
// to count from, fails and says so: no alert there means nobody looked.

const (
	needCodeScanning   = "write access to the repository (classic token: repo or security_events; fine-grained: Code scanning alerts, read)"
	needSecretScanning = "the repository's admin (classic token: repo or security_events; fine-grained: Secret scanning alerts, read)"
	needDependabot     = "write access to the repository (classic token: repo or security_events; fine-grained: Dependabot alerts, read)"
)

// alertPages is the most pages of 100 alerts a check reads.
const alertPages = 50

// An alert is one entry of a list, named by its number and its rule or type.
type alert interface{ name() string }

type codeScanningAlert struct {
	Number int `json:"number"`
	Rule   struct {
		ID               string `json:"id"`
		Severity         string `json:"severity"`
		SecuritySeverity string `json:"security_severity_level"`
	} `json:"rule"`
}

func (a codeScanningAlert) name() string {
	s := fmt.Sprintf("#%d %s", a.Number, a.Rule.ID)
	if sev := cmp.Or(a.Rule.SecuritySeverity, a.Rule.Severity); sev != "" {
		s += " (" + sev + ")"
	}
	return s
}

type secretScanningAlert struct {
	Number      int    `json:"number"`
	Type        string `json:"secret_type"`
	DisplayName string `json:"secret_type_display_name"`
}

func (a secretScanningAlert) name() string {
	return fmt.Sprintf("#%d %s", a.Number, cmp.Or(a.DisplayName, a.Type))
}

type dependabotAlert struct {
	Number     int `json:"number"`
	Dependency struct {
		Package struct {
			Name string `json:"name"`
		} `json:"package"`
	} `json:"dependency"`
	Advisory struct {
		GHSA     string `json:"ghsa_id"`
		Severity string `json:"severity"`
	} `json:"security_advisory"`
}

func (a dependabotAlert) name() string {
	return fmt.Sprintf("#%d %s (%s, %s)", a.Number, a.Dependency.Package.Name, a.Advisory.GHSA, a.Advisory.Severity)
}

// alertList is one of the three lists of open alerts.
type alertList struct {
	what, path, need, jq string
	// off says what an answer other than 200 means when GitHub's message
	// says the feature is off, or has nothing to count from; "" otherwise.
	off func(status int, message string) string
	fix string // what to do about an open one, and where
}

// 19. No code scanning alert is open on the default branch.
func (c Checker) codeScanningAlerts() []Result {
	return openAlerts[codeScanningAlert](c, alertList{
		what: "code scanning alert", need: needCodeScanning,
		path: "repos/" + c.Repo + "/code-scanning/alerts?state=open&per_page=100",
		jq:   `.[] | "#\(.number) \(.rule.id)"`,
		off: func(status int, m string) string {
			l := strings.ToLower(m)
			switch {
			case status == 403 && (strings.Contains(l, "must be enabled") || strings.Contains(l, "is not enabled")):
				return "code scanning is off, so no alert can be counted (GitHub: " + quote(m) + "): on GitHub Free only a public repository has it, and there codeql.yml's first run on the default branch turns it on"
			case status == 404 && strings.Contains(l, "no analysis found"):
				return "code scanning has no analysis, so no alert can be counted (GitHub: " + quote(m) + "): codeql.yml has not run on the default branch yet, or its upload failed (Actions → CodeQL)"
			}
			return ""
		},
		fix: "Security → Code scanning: fix each, or dismiss it with its reason",
	})
}

// 20. No secret scanning alert is open. The list is asked for without the
// secrets (hide_secret), so this never fetches one.
func (c Checker) secretScanningAlerts() []Result {
	return openAlerts[secretScanningAlert](c, alertList{
		what: "secret scanning alert", need: needSecretScanning,
		path: "repos/" + c.Repo + "/secret-scanning/alerts?state=open&per_page=100&hide_secret=true",
		jq:   `.[] | "#\(.number) \(.secret_type_display_name)"`,
		off: func(status int, m string) string {
			if status == 404 && strings.Contains(strings.ToLower(m), "secret scanning is disabled") {
				return "secret scanning is off, so a pushed secret is not found (GitHub: " + quote(m) + "): setting 14, gh repo edit " + c.Repo + " --enable-secret-scanning"
			}
			return ""
		},
		fix: "Security → Secret scanning: revoke a real secret first, then close the alert",
	})
}

// 21. No Dependabot alert is open.
func (c Checker) dependabotAlerts() []Result {
	return openAlerts[dependabotAlert](c, alertList{
		what: "Dependabot alert", need: needDependabot,
		path: "repos/" + c.Repo + "/dependabot/alerts?state=open&per_page=100",
		jq:   `.[] | "#\(.number) \(.dependency.package.name) \(.security_advisory.ghsa_id)"`,
		off: func(status int, m string) string {
			if status == 403 && strings.Contains(strings.ToLower(m), "dependabot alerts are disabled") {
				return "Dependabot alerts are off, so a dependency with an advisory is not reported (GitHub: " + quote(m) + "): setting 14, gh api -X PUT repos/" + c.Repo + "/vulnerability-alerts"
			}
			return ""
		},
		fix: "Security → Dependabot: update the dependency, or dismiss the alert with its reason",
	})
}

// openAlerts counts the open alerts of a list, page by page, and names the
// first five.
func openAlerts[T alert](c Checker, l alertList) []Result {
	cmd := "gh api --paginate '" + l.path + "' --jq '" + l.jq + "'"
	var names []string
	path, more := l.path, false
	for page := 1; path != ""; page++ {
		if page > alertPages {
			more = true
			break
		}
		r := c.API(path)
		if r.Err == "" && r.Status != 200 {
			if why := l.off(r.Status, message(r.Body)); why != "" {
				return []Result{fail(why, cmd)}
			}
		}
		if r.Err != "" || r.Status != 200 {
			res := cannot(r, l.need, cmd)
			if m := message(r.Body); r.Err == "" && m != "" {
				res.What += "; GitHub says " + quote(m)
			}
			return []Result{res}
		}
		var list []T
		if err := json.Unmarshal(r.Body, &list); err != nil {
			return []Result{{"cannot check", "the answer is not the JSON expected: " + err.Error(), cmd}}
		}
		for _, a := range list {
			names = append(names, a.name())
		}
		var err error
		if path, err = nextPage(r.Header["link"]); err != nil {
			return []Result{{"cannot check", err.Error(), cmd}}
		}
	}
	if len(names) == 0 {
		return []Result{pass("no "+l.what+" is open", cmd)}
	}
	count := fmt.Sprintf("%d %ss are open", len(names), l.what)
	switch {
	case more:
		count = fmt.Sprintf("more than %d %ss are open", len(names), l.what)
	case len(names) == 1:
		count = "1 " + l.what + " is open"
	}
	shown := strings.Join(names[:min(len(names), 5)], ", ")
	if len(names) > 5 {
		shown += ", …"
	}
	return []Result{fail(count+": "+shown+" ("+l.fix+")", cmd)}
}

var nextLink = regexp.MustCompile(`<([^>]*)>\s*;[^,<]*rel="next"`)

// nextPage is the path of the page a Link header names as the next one, ""
// on the last page. GitHub names it by its full URL; only one of GitHub's
// API for a repository is followed.
func nextPage(link string) (string, error) {
	m := nextLink.FindStringSubmatch(link)
	if m == nil {
		return "", nil
	}
	path, ok := strings.CutPrefix(m[1], "https://api.github.com/")
	if !ok || !strings.HasPrefix(path, "repos/") && !strings.HasPrefix(path, "repositories/") {
		return "", fmt.Errorf("the next page is not one of GitHub's API for a repository: %s", m[1])
	}
	return path, nil
}

// message is the message of GitHub's JSON answer, "" when it has none.
func message(body []byte) string {
	var v struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &v)
	return strings.TrimSpace(v.Message)
}

func quote(s string) string { return "“" + s + "”" }
