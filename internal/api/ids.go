// SPDX-License-Identifier: AGPL-3.0-only

package api

import "crypto/rand"

const (
	idAlphabet     = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	messageIDLen   = 12 // ntfy's message id shape
	actionIDLen    = 10 // ntfy's action id shape
	alphabetCutoff = 256 - 256%len(idAlphabet)
)

// randomID returns n characters from [A-Za-z0-9] drawn from crypto/rand,
// with rejection sampling so every character is equally likely.
func randomID(n int) string {
	out := make([]byte, 0, n)
	buf := make([]byte, n+n/4+4)
	for len(out) < n {
		_, _ = rand.Read(buf) // never fails (Go 1.24+ crashes the program instead)
		for _, b := range buf {
			if int(b) >= alphabetCutoff {
				continue
			}
			out = append(out, idAlphabet[int(b)%len(idAlphabet)])
			if len(out) == n {
				break
			}
		}
	}
	return string(out)
}
