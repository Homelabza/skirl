// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// What the server and the commands print, in the RC1 review's words: their
// error messages, log lines, Diagnostics' findings and the commands' output
// are the Go code's strings, so these tests read every string in the code
// of cmd/ and internal/ (tests and test data aside). web/tools/help.test.ts
// and web/tools/wording.test.ts hold Help and the app to the same.

// goStrings is every string literal of the non-test Go files under the
// directories, unquoted, with where it is.
func goStrings(t *testing.T, dirs ...string) []struct{ where, text string } {
	t.Helper()
	var out []struct{ where, text string }
	for _, dir := range dirs {
		root := filepath.Join("..", "..", dir)
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if b, ok := n.(*ast.BasicLit); ok && b.Kind == token.STRING {
					s, err := strconv.Unquote(b.Value)
					if err != nil {
						s = b.Value
					}
					pos := fset.Position(b.Pos())
					rel, _ := filepath.Rel(filepath.Join("..", ".."), pos.Filename)
					out = append(out, struct{ where, text string }{fmt.Sprintf("%s:%d", filepath.ToSlash(rel), pos.Line), s})
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// A test build's version, as web/tools/help.test.ts has it: 1.0.0-test.N,
// test.N, test1. The test builds were the owner's, before the first release
// candidate (docs/testing/test-builds.md); nothing Skirl prints names one.
var testBuild = regexp.MustCompile(`\b\d+\.\d+\.\d+-test\.(?:\d+|N)\b|(?:^|[^\w.-])[Tt]est\.(?:\d+|N)\b|\b[Tt]est\d+\b`)

// testBuildKept is the one string that names a test build on purpose: the
// Wazuh script installed from 1.0.0-test.13 sends that release in its
// User-Agent, and the server maps it to the files' revision 5. It is read,
// never stored or shown as it is.
var testBuildKept = struct{ file, text string }{"internal/api/senders.go", "1.0.0-test.13"}

func TestWhatSkirlPrintsNamesNoTestBuild(t *testing.T) {
	strs := goStrings(t, "cmd", "internal")
	if len(strs) < 1000 {
		t.Fatalf("found %d strings in cmd/ and internal/: the walk looks in the wrong place", len(strs))
	}
	kept := 0
	for _, s := range strs {
		if file, _, _ := strings.Cut(s.where, ":"); file == testBuildKept.file && s.text == testBuildKept.text {
			kept++
			continue
		}
		if m := testBuild.FindString(s.text); m != "" {
			t.Errorf("%s: %q names a test build: say what is true of the product (upgrade notes for test builds are docs/testing/test-builds.md's)\n\t%q", s.where, strings.TrimSpace(m), s.text)
		}
	}
	if kept > 1 {
		t.Errorf("%s has %q %d times: it is kept once, for the installed Wazuh script's User-Agent", testBuildKept.file, testBuildKept.text, kept)
	}
	for _, s := range []string{"set up before 1.0.0-test.12, they", "a test.14 database", "test1"} {
		if !testBuild.MatchString(s) {
			t.Errorf("testBuild misses %q", s)
		}
	}
	for _, s := range []string{"1.0.0-rc.1", "main.test.1", "latest.1", "a test build"} {
		if testBuild.MatchString(s) {
			t.Errorf("testBuild takes %q for a test build", s)
		}
	}
}

// A priority's name with its number, as web/src/lib/priority.ts has it:
// "4 High", from ntfy's names. Skirl's Go code prints no priority by name
// (its messages, the delivery log and Diagnostics give the number); should
// it ever, it prints this form and no other.
var (
	priorityNames = []string{"Min", "Low", "Default", "High", "Urgent"}
	priorityWords = `min|low|default|high|urgent|max|everything|lowest|highest|normal`
	otherPriority = []*regexp.Regexp{
		// "1 · everything", "5, urgent", "1 (min)"
		regexp.MustCompile(`(?i)\b[1-5]\s*(?:[·,:–—(]|\s-)\s*(?:` + priorityWords + `)\b`),
		// "high (4)"
		regexp.MustCompile(`(?i)\b(?:` + priorityWords + `)\s*\(\s*[1-5]\s*\)`),
		// "4 high" ("5 min" is five minutes)
		regexp.MustCompile(`\b[1-5] (?:low|default|high|urgent|max|everything)\b`),
	}
	onePriority = regexp.MustCompile(`\b([1-5]) (Min|Low|Default|High|Urgent)\b`)
)

func priorityForms(s string) []string {
	var out []string
	for _, re := range otherPriority {
		if m := re.FindString(s); m != "" {
			out = append(out, m)
		}
	}
	for _, m := range onePriority.FindAllStringSubmatch(s, -1) {
		if n, _ := strconv.Atoi(m[1]); priorityNames[n-1] != m[2] {
			out = append(out, m[0])
		}
	}
	return out
}

func TestWhatSkirlPrintsNamesAPriorityOneWay(t *testing.T) {
	for _, s := range goStrings(t, "cmd", "internal") {
		if f := priorityForms(s.text); len(f) > 0 {
			t.Errorf("%s: a priority written as %q: write it as the app does, \"4 High\" (web/src/lib/priority.ts)\n\t%q", s.where, f, s.text)
		}
	}
	for _, s := range []string{"1 · everything", "5, urgent", "priority 1 (min)", "high (4)", "4 high", "4 Urgent"} {
		if len(priorityForms(s)) == 0 {
			t.Errorf("priorityForms misses %q", s)
		}
	}
	for _, s := range []string{"4 High", "after 2 h 5 min", "min_priority must be 1 to 5", "at priority 3", "the default, 3"} {
		if f := priorityForms(s); len(f) > 0 {
			t.Errorf("priorityForms takes %q in %q for a priority", f, s)
		}
	}
}

// Words the app no longer uses, in what the server prints too (the
// Diagnostics findings name the page's button); web/tools/wording.test.ts's
// RETIRED holds the app and Help to the same.
var retiredWords = []struct{ old, now string }{
	{"Run checks again", "Check again, as Diagnostics' button and setup's steps say it"},
}

func TestWhatSkirlPrintsUsesTheAppsWords(t *testing.T) {
	for _, s := range goStrings(t, "cmd", "internal") {
		for _, r := range retiredWords {
			if strings.Contains(s.text, r.old) {
				t.Errorf("%s: %q, now %s\n\t%q", s.where, r.old, r.now, s.text)
			}
		}
	}
}
