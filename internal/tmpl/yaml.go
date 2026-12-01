// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// A template file is YAML, as ntfy's are. Skirl reads the part of YAML such
// files use, strictly, without a YAML library: top-level keys whose values
// are a block scalar (|, |-, |+), a quoted or plain scalar, or a list of
// one-line flow maps ({id: x, label: "y"}) or of block maps (- label: x).
// Comments are whole lines starting with #. Anything else is an error, so
// a file is never half read.

// blockHeader is a block scalar's header: |, |-, |+ and |2, |2- or |2+.
var blockHeader = regexp.MustCompile(`^\|([1-9]?)([-+]?)$`)

// node is a parsed value: a string, or a list of maps of strings.
type node struct {
	scalar *string
	list   []map[string]string
}

// parseYAML reads the top level of a template file.
func parseYAML(src string) (map[string]node, error) {
	// The line break that ends the file ends its last line: no empty line
	// follows it, which a |+ block at the end would keep as one more.
	// A last line without a line break is read as if it had one, so a |
	// or |+ block that ends the file ends with a line break where YAML's
	// has none. ntfy v2.38.2 loads such a file (yaml.v2, which reads
	// "message: |\n  hi" as "hi"), and both trim what a template renders,
	// so the message is the same: kept on purpose (yaml_test.go,
	// TestLastLineWithoutLineBreak; the golden run's template files).
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(src, "\r\n", "\n"), "\n"), "\n")
	out := map[string]node{}
	for i := 0; i < len(lines); {
		line := lines[i]
		if blank(line) {
			i++
			continue
		}
		if indent(line) != 0 {
			return nil, fmt.Errorf("line %d: expected a key at the start of the line", i+1)
		}
		// The first colon ends the key, with or without a space after it.
		// YAML needs the space, and ntfy v2.38.2 (yaml.v2) refuses a file
		// with "priority:4" (400 40048); Skirl reads it as "priority: 4",
		// on purpose (yaml_test.go, TestKeyValueWithoutSpace; the golden
		// run's template files; docs/ntfy-compat.md).
		key, rest, ok := strings.Cut(line, ":")
		key = strings.TrimSpace(key)
		if !ok || key == "" || strings.ContainsAny(key, " \t\"'{}[]") {
			return nil, fmt.Errorf("line %d: expected key: value", i+1)
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("line %d: %s given twice", i+1, key)
		}
		rest = strings.TrimSpace(rest)
		i++
		switch {
		case blockHeader.MatchString(rest):
			// |, |- or |+, with an optional indentation (|2-).
			m := blockHeader.FindStringSubmatch(rest)
			ind := 0
			if m[1] != "" {
				ind = int(m[1][0] - '0')
			}
			var s string
			s, i = blockScalar(lines, i, m[2], ind)
			out[key] = node{scalar: &s}
		case rest == "":
			var list []map[string]string
			var err error
			list, i, err = blockList(lines, i)
			if err != nil {
				return nil, err
			}
			out[key] = node{list: list}
		default:
			s, err := inlineScalar(rest)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", i, err)
			}
			out[key] = node{scalar: &s}
		}
	}
	return out, nil
}

func blank(line string) bool {
	t := strings.TrimSpace(line)
	return t == "" || strings.HasPrefix(t, "#")
}

func indent(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

// blockScalar reads a literal block: the lines indented under the key,
// with that indentation removed; chomp "" keeps one final newline, "-"
// none, "+" all.
func blockScalar(lines []string, i int, chomp string, given int) (string, int) {
	ind := -1
	if given > 0 {
		ind = given
	}
	var body []string
	for ; i < len(lines); i++ {
		l := lines[i]
		if strings.TrimSpace(l) == "" {
			body = append(body, "")
			continue
		}
		if ind < 0 {
			ind = indent(l)
			if ind == 0 {
				break
			}
		}
		if indent(l) < ind {
			break
		}
		body = append(body, l[ind:])
	}
	// Blank lines after the block belong to what follows.
	n := len(body)
	for n > 0 && body[n-1] == "" {
		n--
	}
	trailing := len(body) - n
	if ind < 0 {
		return "", i - trailing
	}
	text := strings.Join(body[:n], "\n")
	switch chomp {
	case "-":
	case "+":
		text += strings.Repeat("\n", trailing+1)
	default:
		text += "\n"
	}
	return text, i - trailing
}

// blockList reads "- {k: v, …}" items, or "- k: v" items continued by
// further "k: v" lines.
func blockList(lines []string, i int) ([]map[string]string, int, error) {
	var out []map[string]string
	itemIndent := -1
	for i < len(lines) {
		l := lines[i]
		if blank(l) {
			i++
			continue
		}
		ind := indent(l)
		t := strings.TrimSpace(l)
		if ind == 0 {
			break
		}
		if !strings.HasPrefix(t, "- ") && t != "-" {
			return nil, 0, fmt.Errorf("line %d: expected a list item (- …)", i+1)
		}
		if itemIndent < 0 {
			itemIndent = ind
		} else if ind != itemIndent {
			return nil, 0, fmt.Errorf("line %d: list items must line up", i+1)
		}
		item := strings.TrimSpace(strings.TrimPrefix(t, "-"))
		i++
		if strings.HasPrefix(item, "{") {
			m, err := flowMap(item)
			if err != nil {
				return nil, 0, fmt.Errorf("line %d: %w", i, err)
			}
			out = append(out, m)
			continue
		}
		m := map[string]string{}
		if err := mapEntry(m, item); err != nil {
			return nil, 0, fmt.Errorf("line %d: %w", i, err)
		}
		// Continuation lines, indented past the dash.
		for i < len(lines) && (blank(lines[i]) || indent(lines[i]) > itemIndent && !strings.HasPrefix(strings.TrimSpace(lines[i]), "- ")) {
			if !blank(lines[i]) {
				if err := mapEntry(m, strings.TrimSpace(lines[i])); err != nil {
					return nil, 0, fmt.Errorf("line %d: %w", i+1, err)
				}
			}
			i++
		}
		out = append(out, m)
	}
	return out, i, nil
}

func mapEntry(m map[string]string, s string) error {
	k, v, ok := strings.Cut(s, ":")
	k = strings.TrimSpace(k)
	if !ok || k == "" {
		return fmt.Errorf("expected key: value")
	}
	if _, dup := m[k]; dup {
		return fmt.Errorf("%s given twice", k)
	}
	val, err := inlineScalar(strings.TrimSpace(v))
	if err != nil {
		return err
	}
	m[k] = val
	return nil
}

// flowMap reads {k: v, k: "v", …} on one line.
func flowMap(s string) (map[string]string, error) {
	if !strings.HasSuffix(s, "}") {
		return nil, fmt.Errorf("a {…} map must end on its line")
	}
	s = strings.TrimSpace(s[1 : len(s)-1])
	m := map[string]string{}
	for s != "" {
		k, rest, ok := strings.Cut(s, ":")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			return nil, fmt.Errorf("expected key: value in {…}")
		}
		rest = strings.TrimSpace(rest)
		var raw string
		switch {
		case strings.HasPrefix(rest, `"`) || strings.HasPrefix(rest, "'"):
			end := closingQuote(rest)
			if end < 0 {
				return nil, fmt.Errorf("unterminated string in {…}")
			}
			raw, rest = rest[:end+1], rest[end+1:]
		default:
			raw, rest, _ = strings.Cut(rest, ",")
			rest = "," + rest
		}
		v, err := inlineScalar(strings.TrimSpace(raw))
		if err != nil {
			return nil, err
		}
		if _, dup := m[k]; dup {
			return nil, fmt.Errorf("%s given twice", k)
		}
		m[k] = v
		rest = strings.TrimSpace(rest)
		rest = strings.TrimPrefix(rest, ",")
		s = strings.TrimSpace(rest)
	}
	return m, nil
}

// closingQuote is the index of the quote that ends s, or -1.
func closingQuote(s string) int {
	q := s[0]
	for i := 1; i < len(s); i++ {
		switch {
		case q == '\'' && s[i] == '\'' && i+1 < len(s) && s[i+1] == '\'':
			i++ // '' is a quote inside
		case q == '"' && s[i] == '\\':
			i++
		case s[i] == q:
			return i
		}
	}
	return -1
}

// inlineScalar reads a one-line value: 'single' (” is a quote), "double"
// (with backslash escapes), or plain text.
func inlineScalar(s string) (string, error) {
	switch {
	case s == "":
		return "", nil
	case s[0] == '\'':
		if len(s) < 2 || s[len(s)-1] != '\'' || closingQuote(s) != len(s)-1 {
			return "", fmt.Errorf("bad single-quoted string")
		}
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'"), nil
	case s[0] == '"':
		if closingQuote(s) != len(s)-1 {
			return "", fmt.Errorf("bad double-quoted string")
		}
		v, err := strconv.Unquote(s)
		if err != nil {
			return "", fmt.Errorf("bad double-quoted string: %w", err)
		}
		return v, nil
	case s[0] == '|' || s[0] == '>' || s[0] == '{' || s[0] == '[' || s[0] == '&' || s[0] == '*' || s[0] == '!':
		return "", fmt.Errorf("unsupported YAML %q (use | for a block, or quotes)", s[:1])
	}
	if strings.Contains(s, " #") {
		s = strings.TrimSpace(s[:strings.Index(s, " #")])
	}
	return s, nil
}
