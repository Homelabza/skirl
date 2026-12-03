// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"net/netip"
	"testing"
	"time"
)

// RC6: a signed-in person's session reads (AllowAppRead) have a bucket of
// their own with the signed-in numbers; it takes nothing from the person's
// other bucket, nor that one from it, and gives an address nothing.
func TestAppReadsHaveTheirOwnBucket(t *testing.T) {
	l, c := newTest(DefaultConfig())
	drain := func(allow func(Visitor) (bool, time.Duration), v Visitor) int {
		n := 0
		for n < 10_000 {
			if ok, _ := allow(v); !ok {
				break
			}
			n++
		}
		return n
	}
	if n := drain(l.AllowRequest, userA); n != 600 {
		t.Fatalf("the person's requests: %d, want 600", n)
	}
	// The person's requests are used up: their reads are untouched.
	if n := drain(l.AllowAppRead, userA); n != 600 {
		t.Fatalf("the person's reads after their requests: %d, want 600", n)
	}
	ok, wait := l.AllowAppRead(userA)
	if ok || wait <= 0 || wait > 500*time.Millisecond {
		t.Fatalf("read 601: ok %v, retry after %v; want refused, at most 500 ms", ok, wait)
	}
	// Both fill up again at the signed-in pace, each on its own.
	c.add(500 * time.Millisecond)
	if ok, _ := l.AllowAppRead(userA); !ok {
		t.Fatal("no read back after 500 ms")
	}
	if ok, _ := l.AllowAppRead(userA); ok {
		t.Fatal("two reads back after 500 ms")
	}
	if ok, _ := l.AllowRequest(userA); !ok {
		t.Fatal("the read took the request that came back")
	}
	// One bucket per person, whatever address they come from.
	elsewhere := Visitor{UserID: userA.UserID, Addr: netip.MustParseAddr("198.51.100.7")}
	if ok, _ := l.AllowAppRead(elsewhere); ok {
		t.Fatal("another address of the same person has reads of its own")
	}
	// Signed out there is no second bucket: a read is a request of the address.
	if n := drain(l.AllowAppRead, anonA); n != 60 {
		t.Fatalf("an address's reads: %d, want its 60", n)
	}
	if ok, _ := l.AllowRequest(anonA); ok {
		t.Fatal("an address got requests beside its reads")
	}
}

// The reads bucket has the signed-in numbers, changes with them, and is
// off where every request limit is.
func TestAppReadsFollowTheSignedInNumbers(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Authenticated.RequestBurst, cfg.Authenticated.RequestEvery = 2, time.Hour
	l, _ := newTest(cfg)
	for i := range 2 {
		if ok, _ := l.AllowAppRead(userA); !ok {
			t.Fatalf("read %d of a burst of 2 refused", i+1)
		}
	}
	if ok, _ := l.AllowAppRead(userA); ok {
		t.Fatal("a third read in a burst of 2")
	}
	next := cfg
	next.Authenticated.RequestBurst = 3
	l.SetConfig(next)
	for i := range 3 {
		if ok, _ := l.AllowAppRead(userA); !ok {
			t.Fatalf("read %d under the new burst of 3 refused: saving starts every allowance full", i+1)
		}
	}
	if ok, _ := l.AllowAppRead(userA); ok {
		t.Fatal("a fourth read under a burst of 3")
	}
	next.Authenticated.RequestBurst = 0
	l.SetConfig(next)
	for range 100 {
		if ok, _ := l.AllowAppRead(userA); !ok {
			t.Fatal("burst 0 should mean no limit for reads too")
		}
	}

	cfg.Exempt = []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}
	l, _ = newTest(cfg)
	for range 5 {
		if ok, _ := l.AllowAppRead(userA); !ok {
			t.Fatal("an address without limits had its reads limited")
		}
	}
	cfg.Exempt, cfg.Disabled = nil, true
	l, _ = newTest(cfg)
	for range 5 {
		if ok, _ := l.AllowAppRead(userA); !ok {
			t.Fatal("--no-rate-limit still limits reads")
		}
	}
}

// Subscriptions stay one count per person: reads add none.
func TestAppReadsAddNoSubscriptions(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Authenticated.Subscriptions = 1
	l, _ := newTest(cfg)
	if ok, _ := l.AllowAppRead(userA); !ok {
		t.Fatal("read refused")
	}
	release, ok := l.AcquireSubscription(userA)
	if !ok {
		t.Fatal("first subscription refused")
	}
	defer release()
	if _, ok := l.AcquireSubscription(userA); ok {
		t.Fatal("a second subscription under a cap of 1")
	}
}
