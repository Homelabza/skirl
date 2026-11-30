// SPDX-License-Identifier: AGPL-3.0-only

// Package shorten cuts text to a limit the way every place in Skirl that
// shortens text does (docs/specs/T3.md, D12): never inside a character, and
// with "…" where it was cut, counted within the limit.
package shorten

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Ellipsis marks a cut.
const Ellipsis = "…"

// Runes is s in at most n characters: when it is longer, its first n-1
// and "…", without the spaces the cut left at its end.
func Runes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i, kept := 0, 0
	for kept < n-1 {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
		kept++
	}
	return strings.TrimRightFunc(s[:i], unicode.IsSpace) + Ellipsis
}

// Bytes is s in at most n bytes: when it is longer, as much of it as fits
// with "…", cut where a character starts.
func Bytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n < len(Ellipsis) {
		return ""
	}
	cut := n - len(Ellipsis)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + Ellipsis
}
