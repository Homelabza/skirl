// SPDX-License-Identifier: AGPL-3.0-only

package main

// Versions (CONTRIBUTING.md, "Versions"). The VERSION file at the
// repository's root is the one place a version is written: the Makefile,
// the Dockerfiles' build arguments, the images' labels, this script and CI
// read it.
//
//	go run ./scripts/release version            what a build is: VERSION, plus
//	                                            +<commit> from another commit or a changed tree
//	go run ./scripts/release version file       VERSION as written (checked)
//	go run ./scripts/release check-bump BASE    a change since BASE to what ships
//	                                            raises VERSION and touches CHANGELOG.md

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const versionFile = "VERSION"

// fileVersionPattern is what VERSION may say: 1.0.0-test.N while the
// repository is private, then 1.0.0-rc.N, then 1.0.0 and on.
var fileVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(test|rc)\.(0|[1-9][0-9]*))?$`)

// FileVersion is VERSION's one line.
func FileVersion() (string, error) {
	b, err := os.ReadFile(versionFile)
	if err != nil {
		return "", fmt.Errorf("%s: %w", versionFile, err)
	}
	v := strings.TrimSpace(string(b))
	if !fileVersionPattern.MatchString(v) {
		return "", fmt.Errorf("%s says %q: want MAJOR.MINOR.PATCH, optionally -test.N or -rc.N", versionFile, v)
	}
	return v, nil
}

// BuildVersion is VERSION, with +<short commit> when HEAD is not the commit
// that last changed VERSION or the tree has changes: a build that is not
// the one VERSION names says so. Without git (a source archive), VERSION.
func BuildVersion() (string, error) {
	v, err := FileVersion()
	if err != nil {
		return "", err
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil || head == "" {
		return v, nil // no git (a source archive): VERSION as it is
	}
	setBy, _ := git("log", "-1", "--format=%H", "--", versionFile)
	changed, _ := git("status", "--porcelain", "--untracked-files=no")
	if setBy == head && changed == "" {
		return v, nil
	}
	short, err := git("rev-parse", "--short=12", "HEAD")
	if err != nil {
		return "", err
	}
	return v + "+" + short, nil
}

// Ships says whether a change to path changes what ships: the Go code and
// what it embeds, the web app and the build plugins that make it
// (web/tools/*.ts but its tests), the Dockerfiles, deploy/, the help pages
// the app shows, and the licence and notices every archive and image
// carries. Tests, test data, CI, scripts and the rest of docs/ do not.
func Ships(path string) bool {
	switch {
	case path == versionFile || path == "CHANGELOG.md":
		return false
	case strings.HasSuffix(path, "_test.go"), strings.Contains(path, "/testdata/"),
		strings.Contains(path, ".test.ts"), strings.HasPrefix(path, "web/e2e/"),
		strings.HasPrefix(path, ".github/"), strings.HasPrefix(path, "test/"),
		path == "web/playwright.config.ts", path == "web/vitest.config.ts":
		return false
	case path == "LICENSE", path == "THIRD_PARTY_NOTICES.md":
		return true
	case strings.HasPrefix(path, "docs/help/"), strings.HasPrefix(path, "deploy/"):
		return true
	case path == "Dockerfile", strings.HasSuffix(path, "/Dockerfile"), path == ".dockerignore":
		return true
	case path == "go.mod", path == "go.sum":
		return true
	case strings.HasPrefix(path, "cmd/"), strings.HasPrefix(path, "internal/"), strings.HasPrefix(path, "web/"):
		return true
	}
	return false
}

// CheckBump is the CI check: when a change to what ships is among changed,
// VERSION must go up from was and CHANGELOG.md must be among them too.
func CheckBump(changed []string, was, now string) error {
	var shipping []string
	touched := map[string]bool{}
	for _, p := range changed {
		touched[p] = true
		if Ships(p) {
			shipping = append(shipping, p)
		}
	}
	if len(shipping) == 0 {
		return nil
	}
	more := ""
	if len(shipping) > 3 {
		more = fmt.Sprintf(" and %d more", len(shipping)-3)
		shipping = shipping[:3]
	}
	what := strings.Join(shipping, ", ") + more
	var missing []string
	if !touched[versionFile] || now == was {
		next := nextBuild(was)
		missing = append(missing, fmt.Sprintf("raise VERSION (%s → %s, CONTRIBUTING.md, \"Versions\")", orNone(was), next))
	} else if was != "" && compareVersions(now, was) <= 0 {
		missing = append(missing, fmt.Sprintf("make VERSION go up: it was %s and is now %s", was, now))
	}
	if !touched["CHANGELOG.md"] {
		missing = append(missing, "say what changed for people who run Skirl in CHANGELOG.md (the section being written)")
	}
	if len(missing) == 0 {
		return nil
	}
	record := ""
	if m := fileVersionPattern.FindStringSubmatch(was); m != nil && m[5] == "test" {
		// Only test builds go there: it is the record of the private ones.
		record = "; and add the build to docs/testing/test-builds.md"
	}
	return fmt.Errorf("this change ships (%s): %s%s", what, strings.Join(missing, "; "), record)
}

func orNone(v string) string {
	if v == "" {
		return "no VERSION yet"
	}
	return v
}

// nextBuild is the pre-release after v, of the same kind: 1.0.0-test.5 →
// 1.0.0-test.6, 1.0.0-rc.1 → 1.0.0-rc.2. After a release, which number goes
// up depends on the change (CONTRIBUTING.md, "Versions").
func nextBuild(v string) string {
	if m := fileVersionPattern.FindStringSubmatch(v); m != nil && m[5] != "" {
		n, _ := strconv.Atoi(m[6])
		return fmt.Sprintf("%s.%s.%s-%s.%d", m[1], m[2], m[3], m[5], n+1)
	}
	return "the next version"
}

// compareVersions orders versions VERSION may hold: by MAJOR.MINOR.PATCH,
// then test.N < rc.N < the release itself.
func compareVersions(a, b string) int {
	ma, mb := fileVersionPattern.FindStringSubmatch(a), fileVersionPattern.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return strings.Compare(a, b)
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(ma[i])
		y, _ := strconv.Atoi(mb[i])
		if x != y {
			return x - y
		}
	}
	rank := map[string]int{"test": 0, "rc": 1, "": 2}
	if ra, rb := rank[ma[5]], rank[mb[5]]; ra != rb {
		return ra - rb
	}
	x, _ := strconv.Atoi(ma[6])
	y, _ := strconv.Atoi(mb[6])
	return x - y
}

// checkBump runs CheckBump on the changes from base (a ref) to HEAD.
func checkBump(base string) error {
	if base == "" {
		return errors.New("check-bump needs the base ref (origin/main)")
	}
	mergeBase, err := git("merge-base", base, "HEAD")
	if err != nil {
		return fmt.Errorf("git merge-base %s HEAD: %w (fetch the base branch first)", base, err)
	}
	out, err := git("diff", "--name-only", mergeBase, "HEAD")
	if err != nil {
		return fmt.Errorf("git diff: %w", err)
	}
	was, _ := git("show", mergeBase+":"+versionFile)
	now, err := FileVersion()
	if err != nil {
		return err
	}
	var changed []string
	for _, l := range strings.Split(out, "\n") {
		if l != "" {
			changed = append(changed, l)
		}
	}
	if err := CheckBump(changed, strings.TrimSpace(was), now); err != nil {
		return err
	}
	fmt.Printf("VERSION %s (was %s): fine for these changes\n", now, orNone(strings.TrimSpace(was)))
	return nil
}
