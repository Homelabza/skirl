// SPDX-License-Identifier: AGPL-3.0-only

// Command installguide follows one path of docs/install.md as a reader
// would, from an empty folder (docs/specs/T1a.md, section 8): it writes
// each file the page shows, runs each command, and after each step runs
// its check until the output is what the page says it should be (at most
// a minute), failing otherwise. CI runs every path but the tunnel one.
//
// The page marks what to do with HTML comments, which GitHub does not show,
// each on the line before a code block:
//
//	<!-- path: NAME -->  …  <!-- /path -->   the path's part of the page
//	<!-- file: NAME -->                       write the block to NAME
//	<!-- run -->                              run the block
//	<!-- check -->                            run the block until its output is
//	<!-- output -->                           this block
//	<!-- by hand -->                          not run here (CI does its own)
//
// -replace old=>new changes the page's text before it is run, for what a
// test machine cannot do as a reader's does (an address, a download); one
// that matches nothing in the path followed fails.
//
//	go run ./scripts/installguide -path lan [-replace '192.168.1.20=>127.0.0.1'] [-print]
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

type replaces []string

func (r *replaces) String() string     { return strings.Join(*r, ", ") }
func (r *replaces) Set(v string) error { *r = append(*r, v); return nil }

var marker = regexp.MustCompile(`^<!-- (path|/path|file|run|check|output|by hand)(?:: (\S+))? -->$`)

func main() {
	page := flag.String("page", "docs/install.md", "the guide")
	path := flag.String("path", "", "the path to follow")
	print := flag.Bool("print", false, "print the script instead of running it")
	var rep replaces
	flag.Var(&rep, "replace", "old=>new, applied to the page first (repeatable)")
	flag.Parse()
	b, err := os.ReadFile(*page)
	if err != nil {
		fail(err)
	}
	text, err := replace(string(b), *path, rep)
	if err != nil {
		fail(err)
	}
	script, steps, err := build(text, *path)
	if err != nil {
		fail(err)
	}
	if *print {
		fmt.Print(script)
		return
	}
	// The script is made from the repository's own guide, to be run as
	// its reader would: a shell is the point.
	cmd := exec.Command("bash", "-c", script) //nolint:gosec // G204: the guide's own commands, by design
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fail(fmt.Errorf("the %s path failed: %w", *path, err))
	}
	fmt.Printf("installguide: followed the %s path of %s: %d steps, every check as the page says\n", *path, *page, steps)
}

// replace is page with each of reps (old=>new, \n for a new line) applied
// everywhere, in order. One whose old is not in the path's part of the page,
// as it stands by then, fails: the path would be followed with its text
// unchanged (a download left pointing at GitHub, or at another version), and
// what the replace was for would go unproven.
func replace(page, path string, reps []string) (string, error) {
	for _, r := range reps {
		old, new, ok := strings.Cut(r, "=>")
		if !ok {
			return "", fmt.Errorf("-replace %q: want old=>new", r)
		}
		_, part, found := strings.Cut(page, "<!-- path: "+path+" -->\n")
		if !found {
			return "", fmt.Errorf("no <!-- path: %s --> in the page", path)
		}
		part, _, _ = strings.Cut(part, "<!-- /path -->")
		if !strings.Contains(part, old) {
			return "", fmt.Errorf("-replace %q matches nothing in the %s path", r, path)
		}
		page = strings.ReplaceAll(page, old, strings.ReplaceAll(new, `\n`, "\n"))
	}
	return page, nil
}

// build is the bash script for one path, and how many checks it has.
func build(page, path string) (string, int, error) {
	lines := strings.Split(page, "\n")
	var s strings.Builder
	s.WriteString("set -euo pipefail\n__check_failed() { printf 'check failed: got\\n%s\\nwant\\n%s\\n' \"$1\" \"$2\" >&2; exit 1; }\n")
	in, found, checks := false, false, 0
	var pending, pendingArg, checkCmd string
	for i := 0; i < len(lines); i++ {
		m := marker.FindStringSubmatch(strings.TrimSpace(lines[i]))
		if m == nil {
			continue
		}
		switch kind, arg := m[1], m[2]; {
		case kind == "path":
			in = arg == path
			found = found || in
			continue
		case kind == "/path":
			in = false
			continue
		case !in:
			continue
		default:
			pending, pendingArg = kind, arg
		}
		// The code block after the marker.
		j := i + 1
		for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
			j++
		}
		if j >= len(lines) || !strings.HasPrefix(lines[j], "```") {
			return "", 0, fmt.Errorf("line %d: <!-- %s --> is not followed by a code block", i+1, pending)
		}
		k := j + 1
		for k < len(lines) && !strings.HasPrefix(lines[k], "```") {
			k++
		}
		block := strings.Join(lines[j+1:k], "\n")
		i = k
		switch pending {
		case "file":
			fmt.Fprintf(&s, "echo '== writing %s'\ncat > %q <<'SKIRL_GUIDE_EOF'\n%s\nSKIRL_GUIDE_EOF\n", pendingArg, pendingArg, block)
		case "run":
			fmt.Fprintf(&s, "echo '== running:'; cat <<'SKIRL_GUIDE_EOF'\n%s\nSKIRL_GUIDE_EOF\n%s\n", block, block)
		case "check":
			checkCmd = block
		case "output":
			if checkCmd == "" {
				return "", 0, fmt.Errorf("line %d: <!-- output --> without a <!-- check --> before it", i+1)
			}
			checks++
			fmt.Fprintf(&s, `echo '== checking:'; cat <<'SKIRL_GUIDE_EOF'
%[1]s
SKIRL_GUIDE_EOF
__want=$(cat <<'SKIRL_GUIDE_EOF'
%[2]s
SKIRL_GUIDE_EOF
)
__c%[3]d() {
%[1]s
}
for __i in $(seq 1 30); do __got=$(__c%[3]d 2>/dev/null || true); [ "$__got" = "$__want" ] && break; sleep 2; done
[ "$__got" = "$__want" ] || __check_failed "$__got" "$__want"
echo "$__got"
`, checkCmd, block, checks)
			checkCmd = ""
		case "by hand":
			fmt.Fprintf(&s, "echo '== by hand, not run here:'; cat <<'SKIRL_GUIDE_EOF'\n%s\nSKIRL_GUIDE_EOF\n", block)
		}
	}
	if !found {
		return "", 0, fmt.Errorf("no <!-- path: %s --> in the page", path)
	}
	if checkCmd != "" {
		return "", 0, fmt.Errorf("a <!-- check --> in the %s path has no <!-- output -->", path)
	}
	return s.String(), checks, nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "installguide:", err)
	os.Exit(1)
}
