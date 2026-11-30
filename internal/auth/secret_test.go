// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"strings"
	"testing"
)

// Every character is used, none more than chance allows, and no token
// repeats: the rejection sampling keeps the 36 characters equally likely.
func TestTokenCharacters(t *testing.T) {
	const n = 3000
	counts := map[rune]int{}
	seen := map[string]bool{}
	for range n {
		tok, _, _ := GenerateToken()
		if seen[tok] {
			t.Fatal("a token repeated")
		}
		seen[tok] = true
		for _, c := range tok[len(TokenPrefix):] {
			counts[c]++
		}
	}
	if len(counts) != len(tokenChars) {
		t.Fatalf("%d distinct characters, want %d", len(counts), len(tokenChars))
	}
	want := float64(n*tokenBodyLen) / float64(len(tokenChars)) // 2416.7
	for c, got := range counts {
		if !strings.ContainsRune(tokenChars, c) || float64(got) < want*0.85 || float64(got) > want*1.15 {
			t.Errorf("%q appears %d times, expected about %.0f", c, got, want)
		}
	}
}
