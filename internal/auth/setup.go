// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
)

// The setup token (docs/specs/SEC2.md, AUTH4): while nobody has an account,
// the first admin is made only by someone who shows it, so a fresh server
// belongs to whoever runs it, not to whoever reaches it first. It is
// SKIRL_SETUP_TOKEN, or else one the server makes at its first start,
// prints once to its log and keeps only the hash of.

// MinSetupToken is the shortest SKIRL_SETUP_TOKEN accepted, in bytes.
const MinSetupToken = 24

var (
	// ErrSetupTokenShort: SKIRL_SETUP_TOKEN is too short to be a secret.
	ErrSetupTokenShort = errors.New("SKIRL_SETUP_TOKEN is too short: use at least 24 random characters (openssl rand -hex 32 makes one), or leave it unset and Skirl makes one at its first start")
	// ErrSetupTokenPlaceholder: SKIRL_SETUP_TOKEN is an example's value.
	ErrSetupTokenPlaceholder = errors.New("SKIRL_SETUP_TOKEN is an example value, not a secret: put a long random value of your own (openssl rand -hex 32 makes one), or leave it unset and Skirl makes one at its first start")
)

// placeholders are the stand-ins the documentation and old examples show
// for SKIRL_SETUP_TOKEN, compared without case.
var placeholders = []string{"replace-with", "change-me", "changeme", "your-setup-token", "setup-token-here"}

// CheckSetupToken refuses a SKIRL_SETUP_TOKEN that is no secret: shorter
// than MinSetupToken, made of a few characters repeated, or one of the
// examples' placeholders (such as replace-with-a-long-random-value, or a
// <description in angle brackets>).
func CheckSetupToken(token string) error {
	lower := strings.ToLower(strings.TrimSpace(token))
	if strings.HasPrefix(lower, "<") && strings.HasSuffix(lower, ">") {
		return ErrSetupTokenPlaceholder
	}
	for _, p := range placeholders {
		if strings.Contains(lower, p) {
			return ErrSetupTokenPlaceholder
		}
	}
	if len(token) < MinSetupToken {
		return ErrSetupTokenShort
	}
	distinct := map[rune]bool{}
	for _, r := range token {
		distinct[r] = true
	}
	if len(distinct) < 8 {
		return ErrSetupTokenShort
	}
	return nil
}

// NewSetupToken makes a setup token: 32 random bytes, in hex.
func NewSetupToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// HashSetupToken is what the server keeps of a setup token.
func HashSetupToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// SetupTokenMatches reports whether presented is the token hash was made
// from. The time it takes does not depend on how much of it is right.
func SetupTokenMatches(hash []byte, presented string) bool {
	got := sha256.Sum256([]byte(presented))
	return len(hash) == sha256.Size && subtle.ConstantTimeCompare(got[:], hash) == 1
}
