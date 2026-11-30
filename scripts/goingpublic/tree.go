// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	_ "embed"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// CI9: what making the repository public publishes with the tree: every
// file and the whole history. The public repository starts from a fresh
// history, one commit of the tree (docs/specs/RC1.md, section 6), so these
// three are run in a clone of that repository: there they read what will be
// published. In a clone of the old repository, 17 and 18 fail, as they should.

// namePattern is the runners' labels and names, the owner's host names, and
// a home folder's path as a test database or a log keeps it (a macOS home
// folder, or the scratch folder named after one). It is case-sensitive: the
// API's "/users/" paths are not home folders.
const namePattern = `proxmox0[0-9]|gha-px[0-9]|homelabza[.]com|[/-]Users[/-]`

// 16. CI9: no file names the runners, the owner's hosts or a home folder,
// binary files (test databases, images) included. Only this program, which
// states the pattern, is left out.
func (c Checker) treeNames() []Result {
	cmd := "LC_ALL=C git grep -l -a -E '" + namePattern + "' -- ':!scripts/goingpublic'"
	out, code := c.Tree("grep", "-l", "-a", "--full-name", "-E", namePattern, "--", ":/", ":(top,exclude)scripts/goingpublic")
	switch code {
	case 1:
		return []Result{pass("no file names a runner, a host of the owner's domain or a home folder", cmd)}
	case 0:
		files := strings.Fields(out)
		sort.Strings(files)
		return []Result{fail(fmt.Sprintf("the runners' labels, the owner's host names or a home folder are in %d files (%s): remove them", len(files), strings.Join(files, ", ")), cmd)}
	}
	return []Result{{"cannot check", "git grep failed: run it from the repository's root", cmd}}
}

// 17. CI9: no commit of the history to be published names them. git log -G
// reads text changes only; check 16 reads the binary files of the tree.
func (c Checker) historyNames() []Result {
	cmd := "LC_ALL=C git log --all --oneline -E -G '" + namePattern + "' -- ':!scripts/goingpublic'"
	out, code := c.Tree("log", "--all", "--format=%h", "-E", "-G", namePattern, "--", ":/", ":(top,exclude)scripts/goingpublic")
	if code != 0 {
		return []Result{{"cannot check", "git log failed: run it from the repository's root", cmd}}
	}
	if commits := strings.Fields(out); len(commits) > 0 {
		return []Result{fail(fmt.Sprintf("%d commits name a runner, a host of the owner's domain or a home folder, and the history is published with the repository: publish a fresh history (%s, steps 1 to 3) and run this in a clone of it", len(commits), guide), cmd)}
	}
	return []Result{pass("no commit names a runner, a host of the owner's domain or a home folder", cmd)}
}

// commitAddressFile is the project's commit address, written once
// (commit-address.txt: comments, then the address).
//
//go:embed commit-address.txt
var commitAddressFile string

// commitAddress reads the project's commit address from its file: the one
// line that is not blank or a comment, shaped as an address.
func commitAddress(file string) (string, error) {
	var lines []string
	for _, l := range strings.Split(file, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 || !addressShape.MatchString(lines[0]) {
		return "", fmt.Errorf("scripts/goingpublic/commit-address.txt must hold one address, not %q", lines)
	}
	return lines[0], nil
}

var addressShape = regexp.MustCompile(`^[A-Za-z0-9._+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+$`)

// gitHubNoReply is one of GitHub's no-reply addresses: a person's or a
// bot's (ID+login@users.noreply.github.com, or login@… for accounts made
// before 18 July 2017; a bot's login ends in [bot]), or the web
// interface's committer. Logins are letters, digits and hyphens, and their
// case does not matter.
var gitHubNoReply = regexp.MustCompile(`(?i)^(?:(?:[0-9]+\+)?[a-z0-9-]+(?:\[bot\])?@users\.noreply\.github\.com|noreply@github\.com)$`)

// allowed says whether a commit may carry address: the project's commit
// address (in any case: it is still no one's own) or one of GitHub's
// no-reply addresses. Nothing else, so neither a look-alike nor another
// address at the project's domain.
func allowed(address, project string) bool {
	return strings.EqualFold(address, project) || gitHubNoReply.MatchString(address)
}

// 18. CI9: every commit to be published names its author and committer by
// the project's commit address or a GitHub no-reply address, never a
// person's own address. The owner's commits carry the project's; a merge
// in the web interface carries the account's GitHub no-reply address while
// the account keeps its addresses private, and the address chosen there
// otherwise.
func (c Checker) historyAddresses() []Result {
	cmd := "git log --all --format='%h %ae %ce'"
	project, err := commitAddress(commitAddressFile)
	if err != nil {
		return []Result{{"cannot check", err.Error(), cmd}}
	}
	out, code := c.Tree("log", "--all", "--format=%h %ae %ce")
	if code != 0 {
		return []Result{{"cannot check", "git log failed: run it from the repository's root", cmd}}
	}
	var own []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		if len(f) != 3 || !allowed(f[1], project) || !allowed(f[2], project) {
			own = append(own, f[0])
		}
	}
	if len(own) > 0 {
		shown := strings.Join(own[:min(len(own), 5)], ", ")
		if len(own) > 5 {
			shown += ", …"
		}
		return []Result{fail(fmt.Sprintf("%d commits carry an author or committer address that is neither the project's commit address (%s) nor one of GitHub's no-reply addresses (%s), and the history is published with the repository: make them with the project's commit address (%s, steps 0 and 3)", len(own), project, shown, guide), cmd)}
	}
	return []Result{pass("every commit's author and committer is the project's commit address ("+project+") or a GitHub no-reply address", cmd)}
}

const guide = "docs/security/going-public.md"
