// SPDX-License-Identifier: AGPL-3.0-only

// Checks 19 to 21 against recorded answers: every page of a list, and what
// GitHub answers an account that may not read one. The answers of
// TestEachUnsafeSettingFails (main_test.go) hold what an open alert and a
// feature that is off give.

package main

import (
	"fmt"
	"strings"
	"testing"
)

// The three lists of open alerts, as checks 19 to 21 ask for them.
const (
	codeScanning   = "repos/homelabza/skirl/code-scanning/alerts?state=open&per_page=100"
	secretScanning = "repos/homelabza/skirl/secret-scanning/alerts?state=open&per_page=100&hide_secret=true"
	dependabot     = "repos/homelabza/skirl/dependabot/alerts?state=open&per_page=100"
)

// gave is an answer other than 200, with GitHub's message, as GitHub gives it.
func gave(status int, message string) Response {
	return Response{Status: status, Header: map[string]string{"content-type": "application/json; charset=utf-8"},
		Body: []byte(fmt.Sprintf(`{"message":%q,"documentation_url":"https://docs.github.com/rest","status":"%d"}`, message, status))}
}

// alertsJSON is n open alerts of any of the three lists, numbered from
// first down.
func alertsJSON(first, n int) []byte {
	var a []string
	for i := range n {
		a = append(a, fmt.Sprintf(`{"number":%d,"state":"open","rule":{"id":"go/path-injection","security_severity_level":"high"},"secret_type_display_name":"Stripe API Key",
			"dependency":{"package":{"name":"golang.org/x/net"}},"security_advisory":{"ghsa_id":"GHSA-aaaa-bbbb-cccc","severity":"high"}}`, first-i))
	}
	return []byte("[" + strings.Join(a, ",") + "]")
}

// Checks 19 to 21 read every page, following the Link header to the next
// one as GitHub names it: by page number (code scanning, secret scanning)
// or by cursor (Dependabot).
func TestTheAlertListsPageByPage(t *testing.T) {
	answers := safe()
	answers[codeScanning] = Response{Status: 200, Body: alertsJSON(130, 100), Header: map[string]string{
		"link": `<https://api.github.com/repositories/1478378413/code-scanning/alerts?state=open&per_page=100&page=2>; rel="next", <https://api.github.com/repositories/1478378413/code-scanning/alerts?state=open&per_page=100&page=2>; rel="last"`}}
	answers["repositories/1478378413/code-scanning/alerts?state=open&per_page=100&page=2"] = Response{Status: 200, Body: alertsJSON(30, 3), Header: map[string]string{
		"link": `<https://api.github.com/repositories/1478378413/code-scanning/alerts?state=open&per_page=100&page=1>; rel="prev", <https://api.github.com/repositories/1478378413/code-scanning/alerts?state=open&per_page=100&page=1>; rel="first"`}}
	answers[dependabot] = Response{Status: 200, Body: alertsJSON(200, 100), Header: map[string]string{
		"link": `<https://api.github.com/repositories/1478378413/dependabot/alerts?state=open&per_page=100&after=Y3Vyc29yOnYyOpLPAAABk2>; rel="next"`}}
	answers["repositories/1478378413/dependabot/alerts?state=open&per_page=100&after=Y3Vyc29yOnYyOpLPAAABk2"] = Response{Status: 200, Body: alertsJSON(100, 1)}
	out, code := lines(t, checker(answers, nil))
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	has(t, out, "FAIL", "103 code scanning alerts are open: #130 go/path-injection (high), #129 go/path-injection (high), #128 go/path-injection (high), #127 go/path-injection (high), #126 go/path-injection (high), … (Security")
	has(t, out, "FAIL", "101 Dependabot alerts are open: #200 golang.org/x/net (GHSA-aaaa-bbbb-cccc, high),")
	has(t, out, "pass", "no secret scanning alert is open")

	// A list that never ends is read for 50 pages, and still fails.
	c := checker(safe(), nil)
	pages := 0
	c.API = func(path string) Response {
		if !strings.Contains(path, "secret-scanning") {
			return safe()[path]
		}
		pages++
		return Response{Status: 200, Body: alertsJSON(1, 100), Header: map[string]string{"link": fmt.Sprintf(`<https://api.github.com/repositories/1/secret-scanning/alerts?page=%d>; rel="next"`, pages+1)}}
	}
	out, _ = lines(t, c)
	has(t, out, "FAIL", "more than 5000 secret scanning alerts are open: #1 Stripe API Key,")
	if pages != 50 {
		t.Errorf("read %d pages, want 50", pages)
	}

	// A next page anywhere but GitHub's API for a repository is not followed.
	for _, link := range []string{`<https://example.com/repos/homelabza/skirl/dependabot/alerts?page=2>; rel="next"`, `<https://api.github.com/user/repos?page=2>; rel="next"`, `<https://api.github.com.example/repos/x?page=2>; rel="next"`} {
		answers = safe()
		answers[dependabot] = Response{Status: 200, Body: []byte(`[]`), Header: map[string]string{"link": link}}
		out, _ = lines(t, checker(answers, nil))
		has(t, out, "cannot check", "the next page is not one of GitHub's API for a repository: ")
	}
}

// Checks 19 to 21 when the signed-in account cannot read the lists: GitHub
// answers 403 or 404, which the checks tell apart from a feature that is off
// by GitHub's message, and never take for no alert.
func TestTheAlertsCannotBeChecked(t *testing.T) {
	answers := safe()
	answers[codeScanning] = gave(403, "You are not authorized to read code scanning alerts.")
	answers[secretScanning] = gave(404, "Not Found")
	answers[dependabot] = gave(403, "You are not authorized to perform this operation.")
	out, code := lines(t, checker(answers, nil))
	if code != 2 {
		t.Errorf("exit %d, want 2 (nothing failed, some unchecked):\n%s", code, strings.Join(out, "\n"))
	}
	has(t, out, "cannot check", "HTTP 403: the signed-in account cannot see it; it needs write access to the repository (classic token: repo or security_events; fine-grained: Code scanning alerts, read); GitHub says “You are not authorized to read code scanning alerts.”")
	has(t, out, "cannot check", "HTTP 404: the signed-in account cannot see it; it needs the repository's admin (classic token: repo or security_events; fine-grained: Secret scanning alerts, read); GitHub says “Not Found”")
	has(t, out, "cannot check", "HTTP 403: the signed-in account cannot see it; it needs write access to the repository (classic token: repo or security_events; fine-grained: Dependabot alerts, read); GitHub says “You are not authorized to perform this operation.”")
	// A fine-grained token without the permission: GitHub names it.
	answers = safe()
	r := gave(403, "Resource not accessible by personal access token")
	r.Header["x-accepted-github-permissions"] = "security_events=read"
	answers[codeScanning] = r
	answers[secretScanning] = Response{Status: 401, Body: []byte(`{"message":"Bad credentials"}`)}
	answers[dependabot] = Response{Err: "To get started with GitHub CLI, please run:  gh auth login"}
	out, _ = lines(t, checker(answers, nil))
	has(t, out, "cannot check", "fine-grained: Code scanning alerts, read) (GitHub asks for security_events=read); GitHub says “Resource not accessible by personal access token”")
	has(t, out, "cannot check", "HTTP 401: gh is not signed in")
	has(t, out, "cannot check", "gh auth login  [gh api --paginate '"+dependabot+"'")
	// An answer that is not a list of alerts, on the first page or a later one.
	answers = safe()
	answers[codeScanning] = Response{Status: 200, Body: []byte(`{"message":"no list"}`)}
	answers[dependabot] = Response{Status: 200, Body: alertsJSON(9, 1), Header: map[string]string{"link": `<https://api.github.com/repositories/1/dependabot/alerts?after=x>; rel="next"`}}
	answers["repositories/1/dependabot/alerts?after=x"] = Response{Status: 502, Body: []byte(`{"message":"Server Error"}`)}
	out, code = lines(t, checker(answers, nil))
	if code != 2 {
		t.Errorf("exit %d, want 2:\n%s", code, strings.Join(out, "\n"))
	}
	has(t, out, "cannot check", "the answer is not the JSON expected")
	has(t, out, "cannot check", "HTTP 502; GitHub says “Server Error”")
}
