// SPDX-License-Identifier: MIT

// Ported from Masterminds/sprig v3.3.0: regex.go. Changed for Skirl: patterns
// are bounded in length and compiled size, the replacements are bounded in
// result length, and every search goes through regexrun.go, which checks
// the deadline at every character.
//
// Copyright (C) 2013-2020 Masterminds

package funcs

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
)

// Bounds on a regular expression: its source length and the number of
// instructions it compiles to, which bounds the matcher's memory per input
// byte. "x{1000}{1000}" is short but compiles to a million instructions.
const (
	regexMaxLength = 1024
	regexMaxInsts  = 5000
)

// compileRegex compiles regex if it is within the bounds, and gives its
// parsed form too.
func compileRegex(regex string) (*syntax.Regexp, *regexp.Regexp, error) {
	if len(regex) > regexMaxLength {
		return nil, nil, fmt.Errorf("regex pattern length %d exceeds limit of %d", len(regex), regexMaxLength)
	}
	tree, err := syntax.Parse(regex, syntax.Perl)
	if err != nil {
		return nil, nil, err
	}
	prog, err := syntax.Compile(tree.Simplify())
	if err != nil {
		return nil, nil, err
	}
	if len(prog.Inst) > regexMaxInsts {
		return nil, nil, fmt.Errorf("regex program size %d exceeds limit of %d", len(prog.Inst), regexMaxInsts)
	}
	re, err := regexp.Compile(regex)
	return tree, re, err
}

// replacedLength bounds the length of replacing every match of p in s with
// repl: each $ in an expanding repl can insert up to all of s. It counts
// matches only as far as the bound needs.
func replacedLength(p *pattern, s, repl string, literal bool) int {
	perMatch := len(repl)
	if !literal {
		perMatch += strings.Count(repl, "$") * len(s)
	}
	limit := 1 << 30
	if perMatch > 0 {
		limit = (stringLimit-len(s))/perMatch + 1
	}
	if limit <= 0 {
		limit = 1
	}
	return len(s) + p.count(s, limit)*perMatch
}

// regexMatch reports whether s matches regex; false for an invalid regex.
func (m *Meter) regexMatch(regex string, s string) bool {
	p, err := m.compilePattern(regex)
	if err != nil {
		return false
	}
	return p.match(s)
}

func (m *Meter) mustRegexMatch(regex string, s string) (bool, error) {
	p, err := m.compilePattern(regex)
	if err != nil {
		return false, err
	}
	return p.match(s), nil
}

// findAll is the matches of p in s, at most n (all for n < 0); nil for
// none, as regexp's FindAllString.
func (m *Meter) findAll(p *pattern, s string, n int) []string {
	var out []string
	p.all(s, n, func(a []int) bool {
		if len(out) == cap(out) {
			m.reserve(int64(2*cap(out)+1) * 16)
		}
		out = append(out, s[a[0]:a[1]])
		return true
	})
	return out
}

func (m *Meter) regexFindAll(regex string, s string, n int) []string {
	return m.findAll(m.mustPattern(regex), s, n)
}

func (m *Meter) mustRegexFindAll(regex string, s string, n int) ([]string, error) {
	p, err := m.compilePattern(regex)
	if err != nil {
		return []string{}, err
	}
	return m.findAll(p, s, n), nil
}

// first is the first match of p in s, or "".
func (p *pattern) first(s string) string {
	if a := p.find(s, 0); a != nil {
		return s[a[0]:a[1]]
	}
	return ""
}

func (m *Meter) regexFind(regex string, s string) string {
	return m.mustPattern(regex).first(s)
}

func (m *Meter) mustRegexFind(regex string, s string) (string, error) {
	p, err := m.compilePattern(regex)
	if err != nil {
		return "", err
	}
	return p.first(s), nil
}

// replaceAll replaces every match, expanding $1 and ${name} in repl unless
// literal. A result that could be over the length limit fails the call by
// panicking, as in ntfy, before it is built.
func (m *Meter) replaceAll(p *pattern, s, repl string, literal bool) string {
	n := replacedLength(p, s, repl, literal)
	checkResultLength(n)
	m.reserve(int64(n))
	return p.replace(s, func(dst []byte, a []int) []byte {
		if literal {
			return append(dst, repl...)
		}
		return p.re.ExpandString(dst, repl, s, a)
	})
}

// regexReplaceAll replaces every match, expanding $1 and ${name} in repl.
func (m *Meter) regexReplaceAll(regex string, s string, repl string) string {
	return m.replaceAll(m.mustPattern(regex), s, repl, false)
}

// mustRegexReplaceAll returns an error for an invalid regex; a result too
// long still fails the call by panicking, as in ntfy.
func (m *Meter) mustRegexReplaceAll(regex string, s string, repl string) (string, error) {
	p, err := m.compilePattern(regex)
	if err != nil {
		return "", err
	}
	return m.replaceAll(p, s, repl, false), nil
}

func (m *Meter) regexReplaceAllLiteral(regex string, s string, repl string) string {
	return m.replaceAll(m.mustPattern(regex), s, repl, true)
}

func (m *Meter) mustRegexReplaceAllLiteral(regex string, s string, repl string) (string, error) {
	p, err := m.compilePattern(regex)
	if err != nil {
		return "", err
	}
	return m.replaceAll(p, s, repl, true), nil
}

// splitBy is regexp's Split of s by p.
func (m *Meter) splitBy(p *pattern, s string, n int) []string {
	var out []string
	p.split(s, n, func(part string) {
		if len(out) == cap(out) {
			m.reserve(int64(2*cap(out)+1) * 16)
		}
		out = append(out, part)
	})
	if out == nil && n != 0 {
		out = []string{} // regexp's Split makes its list before it adds to it
	}
	return out
}

func (m *Meter) regexSplit(regex string, s string, n int) []string {
	return m.splitBy(m.mustPattern(regex), s, n)
}

func (m *Meter) mustRegexSplit(regex string, s string, n int) ([]string, error) {
	p, err := m.compilePattern(regex)
	if err != nil {
		return []string{}, err
	}
	return m.splitBy(p, s, n), nil
}

func (m *Meter) regexQuoteMeta(s string) string {
	m.reserve(2 * int64(len(s)))
	return regexp.QuoteMeta(s)
}
