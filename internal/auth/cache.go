// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"sync"
	"time"
)

// CacheTTL is how long a successful password check is remembered.
const CacheTTL = 5 * time.Minute

// verifyCache remembers recent successful password checks, because Basic
// auth sends the password with every request and Argon2id is slow on
// purpose. Entries are keyed by user id and an HMAC of the password under a
// per-process random key, so the cache never holds a password or anything
// that can be checked offline against one. Each entry also records the
// stored hash it was verified against: a password changed by another
// process (the CLI) no longer matches, so the old password stops working
// at once. Failures are never cached.
type verifyCache struct {
	mu      sync.Mutex
	key     [32]byte
	ttl     time.Duration
	entries map[int64]map[[32]byte]cacheEntry
}

type cacheEntry struct {
	storedHash string
	expires    time.Time
}

func newVerifyCache(ttl time.Duration) *verifyCache {
	c := &verifyCache{ttl: ttl, entries: make(map[int64]map[[32]byte]cacheEntry)}
	_, _ = rand.Read(c.key[:])
	return c
}

func (c *verifyCache) mac(password string) [32]byte {
	m := hmac.New(sha256.New, c.key[:])
	m.Write([]byte(password))
	var out [32]byte
	copy(out[:], m.Sum(nil))
	return out
}

// check reports whether password was verified against storedHash for this
// user within the TTL.
func (c *verifyCache) check(userID int64, storedHash, password string, now time.Time) bool {
	k := c.mac(password)
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[userID][k]
	return ok && e.storedHash == storedHash && now.Before(e.expires)
}

// add remembers a successful check, dropping the user's stale entries.
func (c *verifyCache) add(userID int64, storedHash, password string, now time.Time) {
	k := c.mac(password)
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.entries[userID]
	if m == nil {
		m = make(map[[32]byte]cacheEntry)
		c.entries[userID] = m
	}
	for mk, e := range m {
		if e.storedHash != storedHash || !now.Before(e.expires) {
			delete(m, mk)
		}
	}
	m[k] = cacheEntry{storedHash: storedHash, expires: now.Add(c.ttl)}
}

// drop forgets every entry of a user: their password changed, or they were
// disabled or deleted.
func (c *verifyCache) drop(userID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, userID)
}

// sweep removes expired entries.
func (c *verifyCache) sweep(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, m := range c.entries {
		for k, e := range m {
			if !now.Before(e.expires) {
				delete(m, k)
			}
		}
		if len(m) == 0 {
			delete(c.entries, id)
		}
	}
}
