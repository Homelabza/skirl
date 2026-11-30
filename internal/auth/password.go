// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Params are Argon2id cost parameters. Memory is in KiB.
type Params struct {
	Memory  uint32
	Time    uint32
	Threads uint8
	SaltLen uint32
	KeyLen  uint32
}

// DefaultParams is the OWASP minimum for Argon2id: 19 MiB, 2 passes, one
// lane. This is the one place the parameters live; hashes made with weaker
// ones are upgraded on the next successful login.
var DefaultParams = Params{Memory: 19456, Time: 2, Threads: 1, SaltLen: 16, KeyLen: 32}

// Password length limits, in bytes. No composition rules.
const (
	MinPasswordLen = 8
	MaxPasswordLen = 1024
)

// MaxConcurrentHashes bounds memory: each hash takes about 19 MiB.
const MaxConcurrentHashes = 4

// ErrPasswordInvalid is returned for a password outside the length limits.
var ErrPasswordInvalid = fmt.Errorf("password must be %d to %d bytes", MinPasswordLen, MaxPasswordLen)

// CheckPassword applies the length rule.
func CheckPassword(pw string) error {
	if len(pw) < MinPasswordLen || len(pw) > MaxPasswordLen {
		return ErrPasswordInvalid
	}
	return nil
}

// Hasher hashes and verifies passwords, at most MaxConcurrentHashes at once.
type Hasher struct {
	params Params
	sem    chan struct{}
	// dummy is a hash of nothing anyone knows, in the current parameters:
	// what an unknown user name is checked against (VerifyDummy).
	dummy string
}

// NewHasher returns a Hasher using p.
func NewHasher(p Params) *Hasher {
	return &Hasher{params: p, sem: make(chan struct{}, MaxConcurrentHashes), dummy: dummyHash(p)}
}

// dummyHash is a PHC string in p of random bytes: no password matches it,
// and verifying one against it costs what a real hash in p costs. Made
// without hashing, so that the first unknown user name a server sees is no
// slower than the next (SEC3: the same time for a name that exists and one
// that does not).
func dummyHash(p Params) string {
	salt := make([]byte, p.SaltLen)
	key := make([]byte, p.KeyLen)
	_, _ = rand.Read(salt)
	_, _ = rand.Read(key)
	return encodePHC(p, salt, key)
}

func (h *Hasher) acquire(ctx context.Context) error {
	select {
	case h.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hasher) release() { <-h.sem }

// Hash returns the PHC string for password.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, h.params.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()
	key := argon2.IDKey([]byte(password), salt, h.params.Time, h.params.Memory, h.params.Threads, h.params.KeyLen)
	return encodePHC(h.params, salt, key), nil
}

// Verify reports whether password matches encoded, and whether encoded was
// made with weaker parameters than the current ones (so it should be
// replaced). The comparison is constant-time.
func (h *Hasher) Verify(ctx context.Context, encoded, password string) (ok, rehash bool, err error) {
	p, salt, want, err := decodePHC(encoded)
	if err != nil {
		return false, false, err
	}
	if err := h.acquire(ctx); err != nil {
		return false, false, err
	}
	defer h.release()
	got := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Threads, p.KeyLen)
	ok = subtle.ConstantTimeCompare(got, want) == 1
	return ok, ok && weaker(p, h.params), nil
}

// VerifyDummy does the work of a verification against a fixed hash and
// throws the result away, so an unknown username takes as long as a wrong
// password. Its error is Verify's: the request ended before a hash slot
// was free, as it can for a real one.
func (h *Hasher) VerifyDummy(ctx context.Context, password string) error {
	_, _, err := h.Verify(ctx, h.dummy, password)
	return err
}

func weaker(p Params, cur Params) bool {
	return p.Memory < cur.Memory || p.Time < cur.Time || p.Threads < cur.Threads || p.KeyLen < cur.KeyLen
}

var b64 = base64.RawStdEncoding

func encodePHC(p Params, salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.Memory, p.Time, p.Threads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

var errBadHash = errors.New("auth: stored password hash is not an argon2id PHC string")

// maxPHCPart bounds the salt and key read from a stored hash.
const maxPHCPart = 1024

func decodePHC(s string) (Params, []byte, []byte, error) {
	parts := strings.Split(s, "$")
	// "", "argon2id", "v=19", "m=..,t=..,p=..", salt, key
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return Params{}, nil, nil, errBadHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return Params{}, nil, nil, errBadHash
	}
	var p Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil ||
		p.Memory == 0 || p.Time == 0 || p.Threads == 0 {
		return Params{}, nil, nil, errBadHash
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) == 0 || len(salt) > maxPHCPart {
		return Params{}, nil, nil, errBadHash
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil || len(key) == 0 || len(key) > maxPHCPart {
		return Params{}, nil, nil, errBadHash
	}
	p.SaltLen, p.KeyLen = uint32(len(salt)), uint32(len(key)) //nolint:gosec // G115: both at most maxPHCPart
	return p, salt, key, nil
}
