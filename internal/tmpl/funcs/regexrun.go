// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"io"
	"regexp"
	"regexp/syntax"
	"unicode/utf8"
)

// The regex functions search through a reader that checks the deadline at
// every character. Go's regexp (RE2) takes time in proportion to the pattern
// times the text for one search, which no bound on either alone keeps
// short (a 5,000-instruction pattern over 100 KB ran for seconds), and
// finding every match can take the square of that: a pattern such as
// "[^z]*z|a" reads to the end of the text before each match it gives back.
// Through a reader, no search outlives the deadline by more than one
// character's step.
//
// regexp searches a reader only from its start, so every search after the
// first runs on the rest of the text. A pattern that looks at the character
// before a match (^, \A, \b, \B) is given that character as well: the
// search is for "(?s:.)(?:pattern)" from the character before, and the
// match is what follows it. The loops that find every match, replace and
// split are regexp's own (matches, replaceAll and Split in Go 1.27), so the
// answers are the same; regexrun_test.go compares them with regexp's.

// pattern is a compiled pattern searched under a meter.
type pattern struct {
	m    *Meter
	re   *regexp.Regexp
	tree *syntax.Regexp // as parsed, for after
	// before: the pattern looks at the character before a match.
	before bool
	after  *regexp.Regexp // "(?s:.)(?:pattern)", made on first use
}

// compilePattern compiles regex if it is within the bounds (regex.go).
func (m *Meter) compilePattern(regex string) (*pattern, error) {
	tree, re, err := compileRegex(regex)
	if err != nil {
		return nil, err
	}
	return &pattern{m: m, re: re, tree: tree, before: looksBefore(tree)}, nil
}

func (m *Meter) mustPattern(regex string) *pattern { return must(m.compilePattern(regex)) }

// looksBefore reports a pattern with ^, \A, \b or \B anywhere in it.
func looksBefore(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpBeginLine, syntax.OpBeginText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return true
	}
	for _, s := range re.Sub {
		if looksBefore(s) {
			return true
		}
	}
	return false
}

// reader reads a text one character at a time, as regexp's string input
// steps through it, checking the deadline at each.
type reader struct {
	s string
	i int
	m *Meter
}

func (r *reader) ReadRune() (rune, int, error) {
	if r.i >= len(r.s) {
		return 0, 0, io.EOF
	}
	r.m.check()
	if c := r.s[r.i]; c < utf8.RuneSelf {
		r.i++
		return rune(c), 1, nil
	}
	c, n := utf8.DecodeRuneInString(r.s[r.i:])
	r.i += n
	return c, n, nil
}

// match reports whether s holds a match.
func (p *pattern) match(s string) bool {
	return p.re.MatchReader(&reader{s: s, m: p.m})
}

// find is the leftmost match in s that starts at pos or later, with its
// groups, as regexp's own search from pos finds it; nil for none.
func (p *pattern) find(s string, pos int) []int {
	if pos == 0 || !p.before {
		a := p.re.FindReaderSubmatchIndex(&reader{s: s[pos:], m: p.m})
		for i := range a {
			if a[i] >= 0 {
				a[i] += pos
			}
		}
		return a
	}
	// From the character before pos, which "(?s:.)" takes.
	_, w := utf8.DecodeLastRuneInString(s[:pos])
	from := pos - w
	a := p.afterRe().FindReaderSubmatchIndex(&reader{s: s[from:], m: p.m})
	if a == nil {
		return nil
	}
	_, cw := utf8.DecodeRuneInString(s[from+a[0]:])
	a[0] += cw
	for i := range a {
		if a[i] >= 0 {
			a[i] += from
		}
	}
	return a
}

// afterRe is "(?s:.)(?:pattern)". A pattern that cannot be wrapped as it is
// written (an \Q without its \E quotes the closing parenthesis too) is
// wrapped as regexp/syntax writes it back.
func (p *pattern) afterRe() *regexp.Regexp {
	if p.after == nil {
		re, err := regexp.Compile(`(?s:.)(?:` + p.re.String() + `)`)
		if err != nil || re.NumSubexp() != p.re.NumSubexp() {
			re = regexp.MustCompile(`(?s:.)(?:` + p.tree.String() + `)`)
		}
		p.after = re
	}
	return p.after
}

// all calls yield with each match of s (at most n; all for n < 0), as
// regexp's FindAll functions find them.
func (p *pattern) all(s string, n int, yield func(a []int) bool) {
	if n == 0 {
		return
	}
	end := len(s)
	for pos, prevMatchEnd := 0, -1; pos <= end; {
		p.m.check()
		a := p.find(s, pos)
		if len(a) == 0 {
			break
		}
		accept := true
		if a[1] == pos {
			// An empty match: none right after a previous match.
			if a[0] == prevMatchEnd {
				accept = false
			}
			width := 0
			if pos < len(s) {
				width = 1
				if s[pos] >= utf8.RuneSelf {
					_, width = utf8.DecodeRuneInString(s[pos:])
				}
			}
			if width > 0 {
				pos += width
			} else {
				pos = end + 1
			}
		} else {
			pos = a[1]
		}
		prevMatchEnd = a[1]
		if accept {
			if !yield(a) {
				return
			}
			if n > 0 {
				if n--; n == 0 {
					return
				}
			}
		}
	}
}

// count is the number of matches all gives, counting no further than limit.
func (p *pattern) count(s string, limit int) int {
	n := 0
	p.all(s, -1, func([]int) bool {
		n++
		return n < limit
	})
	return n
}

// replace replaces each match of src with what repl appends, as regexp's
// ReplaceAllString does (whose matches differ from FindAll's in where the
// next search starts after an empty match).
func (p *pattern) replace(src string, repl func(dst []byte, a []int) []byte) string {
	lastMatchEnd, searchPos := 0, 0
	var buf []byte
	for searchPos <= len(src) {
		p.m.check()
		a := p.find(src, searchPos)
		if len(a) == 0 {
			break
		}
		buf = append(buf, src[lastMatchEnd:a[0]]...)
		// Not for an empty match right after another match.
		if a[1] > lastMatchEnd || a[0] == 0 {
			buf = repl(buf, a)
		}
		lastMatchEnd = a[1]
		_, width := utf8.DecodeRuneInString(src[searchPos:])
		switch {
		case searchPos+width > a[1]:
			searchPos += width
		case searchPos+1 > a[1]:
			searchPos++ // only at the end of the text, where width is 0
		default:
			searchPos = a[1]
		}
	}
	buf = append(buf, src[lastMatchEnd:]...)
	return string(buf)
}

// split is regexp's Split.
func (p *pattern) split(s string, n int, add func(string)) {
	if n == 0 {
		return
	}
	if len(p.re.String()) > 0 && len(s) == 0 {
		add("")
		return
	}
	beg, end, parts := 0, 0, 0
	p.all(s, n, func(a []int) bool {
		if n > 0 && parts >= n-1 {
			return false
		}
		end = a[0]
		if a[1] != 0 {
			add(s[beg:end])
			parts++
		}
		beg = a[1]
		return true
	})
	if end != len(s) {
		add(s[beg:])
	}
}
