// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"errors"
	"strings"
	"testing"
)

// AUTH4: SKIRL_SETUP_TOKEN must be a secret: the examples' placeholders and
// short or repetitive values are refused.
func TestCheckSetupToken(t *testing.T) {
	for _, c := range []struct {
		token string
		want  error
	}{
		{"replace-with-a-long-random-value", ErrSetupTokenPlaceholder},
		{"REPLACE-WITH-a-long-random-value-of-mine", ErrSetupTokenPlaceholder},
		{"<64 random hex characters>", ErrSetupTokenPlaceholder},
		{"<output of: openssl rand -hex 32>", ErrSetupTokenPlaceholder},
		{"changeme-changeme-changeme", ErrSetupTokenPlaceholder},
		{"let-me-in", ErrSetupTokenShort},
		{"0123456789abcdef0123456", ErrSetupTokenShort}, // 23
		{strings.Repeat("ab", 20), ErrSetupTokenShort},  // two characters
		{"0123456789abcdef01234567", nil},               // 24
		{NewSetupToken(), nil},
		{"correct horse battery staple, twice over", nil},
	} {
		if err := CheckSetupToken(c.token); !errors.Is(err, c.want) {
			t.Errorf("CheckSetupToken(%q) = %v, want %v", c.token, err, c.want)
		}
	}
}

func TestSetupTokenMatches(t *testing.T) {
	tok := NewSetupToken()
	if len(tok) != 64 || tok == NewSetupToken() {
		t.Fatalf("NewSetupToken %q", tok)
	}
	h := HashSetupToken(tok)
	if !SetupTokenMatches(h, tok) || SetupTokenMatches(h, tok[:63]) || SetupTokenMatches(h, "") || SetupTokenMatches(nil, "") {
		t.Fatal("SetupTokenMatches")
	}
}
