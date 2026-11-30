// SPDX-License-Identifier: AGPL-3.0-only

// Command linkcheck checks the links between the repository's Markdown files
// without the network (docs/specs/R1.md, section 6): every relative link must
// name a file or directory that exists, and every #fragment a heading (as
// GitHub makes its anchors) or an explicit anchor in the target. Links to
// other sites are left to the weekly check (.github/workflows/security.yml).
//
//	go run ./scripts/linkcheck [DIR]     (default: the current directory)
package main

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Directories not checked: dependencies, build output, and the dated work
// orders and design references, which link to the state of their day.
var skipDirs = []string{".git", "node_modules", "dist", "e2e-results", "release", "specs", "design"}

var (
	inlineLink = regexp.MustCompile(`!?\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	refLink    = regexp.MustCompile(`(?m)^\s*\[[^\]]+\]:\s*(\S+)`)
	htmlHref   = regexp.MustCompile(`(?:href|src)="([^"]+)"`)
	heading    = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	htmlAnchor = regexp.MustCompile(`<a\s+(?:name|id)="([^"]+)"`)
	inlineCode = regexp.MustCompile("`[^`]*`")
)

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	problems, files, err := check(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "linkcheck:", err)
		os.Exit(2)
	}
	for _, p := range problems {
		fmt.Println(p)
	}
	if len(problems) > 0 {
		fmt.Fprintf(os.Stderr, "linkcheck: %d broken links in %d Markdown files\n", len(problems), files)
		os.Exit(1)
	}
	fmt.Printf("linkcheck: %d Markdown files, every relative link and anchor resolves\n", files)
}

func check(root string) (problems []string, files int, err error) {
	anchors := map[string]map[string]bool{}
	var mds []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error { //nolint:gosec // G703: the directory the caller names
		if err != nil {
			return err
		}
		if d.IsDir() && p != root && slices.Contains(skipDirs, d.Name()) {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".md") {
			mds = append(mds, p)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	slices.Sort(mds)
	for _, md := range mds {
		b, err := os.ReadFile(md) //nolint:gosec // G304: the repository's own files
		if err != nil {
			return nil, 0, err
		}
		for _, link := range links(string(b)) {
			if p := checkLink(md, link, anchors); p != "" {
				problems = append(problems, fmt.Sprintf("%s: %s: %s", md, link, p))
			}
		}
	}
	return problems, len(mds), nil
}

// links are a Markdown file's link targets, outside code.
func links(text string) []string {
	var out []string
	fenced := false
	for line := range strings.SplitSeq(text, "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		line = inlineCode.ReplaceAllString(line, "")
		for _, re := range []*regexp.Regexp{inlineLink, refLink, htmlHref} {
			for _, m := range re.FindAllStringSubmatch(line, -1) {
				out = append(out, m[1])
			}
		}
	}
	return out
}

func checkLink(from, link string, anchors map[string]map[string]bool) string {
	if strings.Contains(link, "://") || strings.HasPrefix(link, "mailto:") || strings.HasPrefix(link, "tel:") {
		return "" // elsewhere: the weekly check
	}
	target, frag, _ := strings.Cut(link, "#")
	if t, err := url.PathUnescape(target); err == nil {
		target = t
	}
	path := from
	if target != "" {
		if strings.HasPrefix(target, "/") {
			path = filepath.Join(".", target)
		} else {
			path = filepath.Join(filepath.Dir(from), target)
		}
		info, err := os.Stat(path)
		if err != nil {
			return "no such file"
		}
		if info.IsDir() {
			if frag != "" {
				return "an anchor into a directory"
			}
			return ""
		}
	}
	if frag == "" || !strings.HasSuffix(path, ".md") {
		return ""
	}
	set, ok := anchors[path]
	if !ok {
		b, err := os.ReadFile(path) //nolint:gosec // G304: the repository's own files
		if err != nil {
			return err.Error()
		}
		set = anchorsOf(string(b))
		anchors[path] = set
	}
	if !set[strings.ToLower(frag)] {
		return "no heading for #" + frag
	}
	return ""
}

// anchorsOf is the anchors GitHub makes for a file's headings: lower case,
// punctuation dropped, spaces as hyphens, repeats numbered -1, -2, …; plus
// explicit <a name> / <a id> anchors.
func anchorsOf(text string) map[string]bool {
	set := map[string]bool{}
	count := map[string]int{}
	fenced := false
	for line := range strings.SplitSeq(text, "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		for _, m := range htmlAnchor.FindAllStringSubmatch(line, -1) {
			set[strings.ToLower(m[1])] = true
		}
		m := heading.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		slug := Slug(m[2])
		n := count[slug]
		count[slug]++
		if n > 0 {
			slug = fmt.Sprintf("%s-%d", slug, n)
		}
		set[slug] = true
	}
	return set
}

// Slug is GitHub's anchor for a heading's text.
func Slug(h string) string {
	h = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`).ReplaceAllString(h, "$1") // links: their text
	h = strings.ToLower(h)
	var b strings.Builder
	for _, r := range h {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_':
			b.WriteRune(r)
		case unicode.IsLetter(r), unicode.IsNumber(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}
