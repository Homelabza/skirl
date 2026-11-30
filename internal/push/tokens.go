// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// Receipt tokens: 128 random bits, base64url, sent only inside the
// encrypted push; stored as a SHA-256 hash.

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken is what the delivery log stores for a receipt token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func validToken(t string) bool {
	if len(t) != 22 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(t)
	return err == nil && len(b) == 16
}
