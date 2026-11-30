// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// Token format, from M6a: "tk_" and 29 characters of [a-z0-9], as ntfy
// issues them (checked against ntfy v2.38.2's own tokens). Apprise and
// other clients recognise an ntfy token by "tk_". 29 × log2(36) ≈ 150
// random bits. Tokens are high-entropy, so a plain SHA-256 is the right
// hash for them (unlike passwords).
//
// Tokens made before M6a are "skl_" and 43 base62 characters (32 random
// bytes); they keep working and are not migrated.
const (
	TokenPrefix  = "tk_"
	tokenBodyLen = 29
	TokenLen     = len(TokenPrefix) + tokenBodyLen
	tokenChars   = "abcdefghijklmnopqrstuvwxyz0123456789"

	LegacyTokenPrefix = "skl_"
	legacyBodyLen     = 43
	legacyTokenLen    = len(LegacyTokenPrefix) + legacyBodyLen

	// maskedTail is how many of a token's last characters a list shows.
	maskedTail         = 4
	sessionIDRandBytes = 32
)

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// GenerateToken returns a new token, its hash and its masked display
// (tk_••••••••4f2a), which is what lists show and the only part kept.
func GenerateToken() (token, hash, display string) {
	body := make([]byte, 0, tokenBodyLen)
	var buf [64]byte
	// Rejection sampling: 252 is the largest multiple of 36 below 256, so
	// every character is equally likely.
	for len(body) < tokenBodyLen {
		_, _ = rand.Read(buf[:]) // crypto/rand.Read never fails
		for _, b := range buf {
			if b < 252 && len(body) < tokenBodyLen {
				body = append(body, tokenChars[b%36])
			}
		}
	}
	token = TokenPrefix + string(body)
	return token, HashToken(token), MaskToken(token)
}

// MaskToken is a token as a list shows it: the prefix, dots and the last
// four characters.
func MaskToken(token string) string {
	return TokenPrefix + "••••••••" + token[len(token)-maskedTail:]
}

// DisplayToken is how a stored token is shown, from its display_prefix
// column: the masked form for tk_ tokens, the first eight characters for
// the older skl_ ones.
func DisplayToken(displayPrefix string) string {
	if strings.HasPrefix(displayPrefix, TokenPrefix) {
		return displayPrefix
	}
	return LegacyTokenPrefix + displayPrefix + "…"
}

// HashToken is what the tokens table stores.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// LooksLikeToken checks the shape of a token before any lookup: the
// current tk_ form or the older skl_ one.
func LooksLikeToken(s string) bool {
	switch {
	case len(s) == TokenLen && strings.HasPrefix(s, TokenPrefix):
		return onlyChars(s[len(TokenPrefix):], tokenChars)
	case len(s) == legacyTokenLen && strings.HasPrefix(s, LegacyTokenPrefix):
		return onlyChars(s[len(LegacyTokenPrefix):], base62)
	}
	return false
}

func onlyChars(s, set string) bool {
	for _, c := range s {
		if !strings.ContainsRune(set, c) {
			return false
		}
	}
	return true
}

// NewSessionID returns a session id for the cookie (32 random bytes,
// base64url) and the hash the sessions table stores.
func NewSessionID() (id, hash string) {
	b := make([]byte, sessionIDRandBytes)
	_, _ = rand.Read(b)
	id = base64.RawURLEncoding.EncodeToString(b)
	return id, HashSessionID(id)
}

// HashSessionID hashes a cookie value for lookup.
func HashSessionID(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}
