// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fastParams keeps tests quick; DefaultParams is checked separately.
var fastParams = Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

func TestHashAndVerify(t *testing.T) {
	ctx := context.Background()
	h := NewHasher(fastParams)
	enc, err := h.Hash(ctx, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=64,t=1,p=1$") || strings.Count(enc, "$") != 5 {
		t.Fatalf("PHC string %q", enc)
	}
	if again, _ := h.Hash(ctx, "correct horse"); again == enc {
		t.Fatal("two hashes of one password are equal: salt missing")
	}
	if ok, rehash, err := h.Verify(ctx, enc, "correct horse"); !ok || rehash || err != nil {
		t.Fatalf("Verify(right) = %v %v %v", ok, rehash, err)
	}
	if ok, _, err := h.Verify(ctx, enc, "correct horsE"); ok || err != nil {
		t.Fatalf("Verify(wrong) = %v %v", ok, err)
	}
	for _, bad := range []string{"", "$2a$10$abc", "$argon2id$v=18$m=64,t=1,p=1$AAAA$AAAA", "$argon2id$v=19$m=0,t=1,p=1$AAAA$AAAA", "$argon2id$v=19$m=64,t=1,p=1$$AAAA"} {
		if _, _, err := h.Verify(ctx, bad, "x"); err == nil {
			t.Errorf("Verify accepted hash %q", bad)
		}
	}
}

func TestDefaultParamsAreOWASPMinimum(t *testing.T) {
	p := DefaultParams
	if p.Memory != 19456 || p.Time != 2 || p.Threads != 1 || p.SaltLen != 16 || p.KeyLen != 32 {
		t.Fatalf("DefaultParams = %+v", p)
	}
	enc, err := NewHasher(p).Hash(context.Background(), "password")
	if err != nil || !strings.HasPrefix(enc, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("%q %v", enc, err)
	}
}

func TestVerifyAsksForRehashOfWeakerHashes(t *testing.T) {
	ctx := context.Background()
	old, _ := NewHasher(fastParams).Hash(ctx, "password1")
	stronger := fastParams
	stronger.Time = 2
	ok, rehash, err := NewHasher(stronger).Verify(ctx, old, "password1")
	if !ok || !rehash || err != nil {
		t.Fatalf("weaker hash: ok=%v rehash=%v err=%v; want a rehash", ok, rehash, err)
	}
	if _, rehash, _ := NewHasher(stronger).Verify(ctx, old, "wrong-password"); rehash {
		t.Fatal("rehash suggested for a wrong password")
	}
}

func TestCheckPassword(t *testing.T) {
	for pw, ok := range map[string]bool{
		"1234567": false, "12345678": true, strings.Repeat("x", 1024): true, strings.Repeat("x", 1025): false,
		"no rules at all": true,
	} {
		if err := CheckPassword(pw); (err == nil) != ok {
			t.Errorf("CheckPassword(len %d) = %v", len(pw), err)
		}
	}
}

func TestAtMostFourHashesAtOnce(t *testing.T) {
	h := NewHasher(Params{Memory: 1024, Time: 3, Threads: 1, SaltLen: 16, KeyLen: 32})
	var running, peak atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if err := h.acquire(context.Background()); err != nil {
				t.Error(err)
				return
			}
			n := running.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			running.Add(-1)
			h.release()
		})
	}
	wg.Wait()
	if peak.Load() != MaxConcurrentHashes {
		t.Fatalf("peak %d concurrent hashes, want %d", peak.Load(), MaxConcurrentHashes)
	}
	// A waiting caller gives up with its context.
	for range MaxConcurrentHashes {
		_ = h.acquire(context.Background())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := h.Hash(ctx, "password"); err == nil {
		t.Fatal("Hash ran with every slot taken")
	}
}

func TestVerifyCache(t *testing.T) {
	c := newVerifyCache(time.Minute)
	now := time.Unix(1000, 0)
	c.add(1, "hashA", "secret-1", now)
	if !c.check(1, "hashA", "secret-1", now.Add(30*time.Second)) {
		t.Fatal("fresh entry missed")
	}
	if c.check(1, "hashA", "secret-2", now) || c.check(2, "hashA", "secret-1", now) {
		t.Fatal("hit for another password or user")
	}
	if c.check(1, "hashB", "secret-1", now) {
		t.Fatal("hit after the stored hash changed (password changed elsewhere)")
	}
	if c.check(1, "hashA", "secret-1", now.Add(time.Minute)) {
		t.Fatal("hit after the TTL")
	}
	c.drop(1)
	if c.check(1, "hashA", "secret-1", now) {
		t.Fatal("hit after drop")
	}
	c.add(1, "hashA", "secret-1", now)
	c.add(1, "hashB", "secret-3", now) // new password: the old entry goes
	if len(c.entries[1]) != 1 {
		t.Fatalf("%d entries; stale ones should be dropped on add", len(c.entries[1]))
	}
	c.sweep(now.Add(2 * time.Minute))
	if len(c.entries) != 0 {
		t.Fatal("sweep left expired entries")
	}
	for k := range c.entries[1] {
		if strings.Contains(string(k[:]), "secret") {
			t.Fatal("password stored in the clear")
		}
	}
}

// SEC3 C: an unknown user name is checked against a hash in the current
// parameters, there from the start: the first unknown name a server sees
// costs one hash, as a wrong password does, not two (the dummy used to be
// made by hashing at that first call), and no password matches it.
func TestDummyHashIsReadyAndMatchesNothing(t *testing.T) {
	p := Params{Memory: 1024, Time: 2, Threads: 1, SaltLen: 16, KeyLen: 32}
	h := NewHasher(p)
	got, salt, key, err := decodePHC(h.dummy)
	if err != nil || got != p || len(salt) != int(p.SaltLen) || len(key) != int(p.KeyLen) {
		t.Fatalf("dummy %q: %v %v", h.dummy, got, err)
	}
	if other := NewHasher(p); other.dummy == h.dummy {
		t.Error("two servers share a dummy hash")
	}
	for _, pw := range []string{"", "password", h.dummy} {
		if ok, _, err := h.Verify(context.Background(), h.dummy, pw); ok || err != nil {
			t.Errorf("%q matches the dummy: %v %v", pw, ok, err)
		}
	}
}
