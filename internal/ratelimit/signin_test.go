// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"fmt"
	"net/netip"
	"strconv"
	"sync"
	"testing"
	"time"
)

// tokenAllowed reports whether a token from a may be tried now, counting
// nothing: the reservation is taken back as undecided.
func tokenAllowed(l *Limiter, a netip.Addr) (bool, time.Duration) {
	at, wait := l.ReserveToken(a)
	if at != nil {
		at.Undecided()
	}
	return at != nil, wait
}

// passwordAllowed is tokenAllowed for a password for name.
func passwordAllowed(l *Limiter, a netip.Addr, name string) (bool, time.Duration) {
	at, wait, _ := l.ReservePassword(a, name)
	if at != nil {
		at.Undecided()
	}
	return at != nil, wait
}

// tokenFailed and passwordFailed are a check that turned out wrong: the
// reservation stays counted.
func tokenFailed(l *Limiter, a netip.Addr) bool {
	at, _ := l.ReserveToken(a)
	return at != nil
}

func passwordFailed(l *Limiter, a netip.Addr, name string) bool {
	at, _, _ := l.ReservePassword(a, name)
	return at != nil
}

// Bad tokens and wrong passwords count apart (docs/specs/T3.md, item 1).
func TestFailedSignInsCountApart(t *testing.T) {
	l, _ := newTest(DefaultConfig())
	a := anonA.Addr
	for range 50 {
		tokenFailed(l, a)
	}
	if ok, _ := tokenAllowed(l, a); ok {
		t.Fatal("tokens allowed after 50 bad ones")
	}
	if ok, _ := passwordAllowed(l, a, "ops"); !ok {
		t.Fatal("bad tokens refused a password")
	}

	// Ten wrong passwords for one name: that name waits at that address;
	// another name, or the same name elsewhere, does not.
	l, c := newTest(DefaultConfig())
	for range 10 {
		passwordFailed(l, a, "ops")
		c.add(time.Second)
	}
	if ok, wait := passwordAllowed(l, a, "ops"); ok || wait != 10*time.Minute-10*time.Second {
		t.Fatalf("ops after 10 wrong passwords: ok=%v wait=%v", ok, wait)
	}
	if ok, _ := passwordAllowed(l, a, "ann"); !ok {
		t.Fatal("another name is refused")
	}
	if ok, _ := passwordAllowed(l, anonB.Addr, "ops"); !ok {
		t.Fatal("the name at another address is refused")
	}
	// As in ntfy, the address's tokens wait too.
	if ok, wait := tokenAllowed(l, a); ok || wait != 10*time.Minute-10*time.Second {
		t.Fatalf("tokens after 10 wrong passwords: ok=%v wait=%v", ok, wait)
	}
	c.add(10 * time.Minute)
	if ok, _ := passwordAllowed(l, a, "ops"); !ok {
		t.Fatal("still refused after the window")
	}
}

// An address trying a few passwords on every name there is gets its
// passwords refused once it reaches SprayFactor times the limit.
func TestPasswordSpray(t *testing.T) {
	l, _ := newTest(DefaultConfig())
	a := anonA.Addr
	for i := range SprayFactor*10 - 1 {
		passwordFailed(l, a, "name"+strconv.Itoa(i))
	}
	if ok, _ := passwordAllowed(l, a, "ops"); !ok {
		t.Fatal("refused before the spray limit")
	}
	passwordFailed(l, a, "one-more")
	if ok, wait := passwordAllowed(l, a, "ops"); ok || wait != 10*time.Minute {
		t.Fatalf("after %d wrong passwords: ok=%v wait=%v", SprayFactor*10, ok, wait)
	}
	if ok, _ := passwordAllowed(l, anonB.Addr, "ops"); !ok {
		t.Fatal("another address is refused")
	}
	l.Sweep()
	// Both addresses, their 100 names and ops at each (the probes' windows,
	// at 0 until they end), and the 100 names' account slots (ops's, left
	// empty by the probes, is swept; two names may share a slot).
	slots := map[uint32]bool{}
	for i := range SprayFactor*10 - 1 {
		slots[l.accountSlot("name"+strconv.Itoa(i))] = true
	}
	slots[l.accountSlot("one-more")] = true
	if _, n := l.Len(); n != 2+(SprayFactor*10+2)+len(slots) {
		t.Fatalf("%d windows and accounts", n)
	}
}

// 0 turns the failed sign-in limit off.
func TestFailedSignInsOff(t *testing.T) {
	cfg := DefaultConfig()
	cfg.FailedLogins = 0
	l, _ := newTest(cfg)
	for range 100 {
		tokenFailed(l, anonA.Addr)
		passwordFailed(l, anonA.Addr, "ops")
	}
	tok, _ := tokenAllowed(l, anonA.Addr)
	pw, _ := passwordAllowed(l, anonA.Addr, "ops")
	if _, n := l.Len(); !tok || !pw || n != 0 {
		t.Fatalf("tokens %v, passwords %v, %d windows", tok, pw, n)
	}
}

// AUTH1: a check is counted when it is reserved, before its credential is
// looked at, so checks in flight together see each other. Of 40
// reservations made at once for one name at one address, exactly the limit
// get through; a right one among them gives its place back.
func TestReservationsCountBeforeTheCheck(t *testing.T) {
	l, _ := newTest(DefaultConfig())
	a := anonA.Addr
	var mu sync.Mutex
	var got []Attempt
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			if at, _, _ := l.ReservePassword(a, "ops"); at != nil {
				mu.Lock()
				got = append(got, at)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(got) != 10 {
		t.Fatalf("%d of 40 concurrent reservations got through, want 10", len(got))
	}
	if ok, _ := passwordAllowed(l, a, "ops"); ok {
		t.Fatal("an eleventh while ten are in flight")
	}
	got[0].Right()
	got[0].Right() // only the first call counts
	if !passwordFailed(l, a, "ops") {
		t.Fatal("a right password did not give its place back")
	}
	if ok, _ := passwordAllowed(l, a, "ops"); ok {
		t.Fatal("a second call to Right gave back a second place")
	}
	// Tokens alike, and Undecided gives the place back too.
	l, _ = newTest(DefaultConfig())
	var toks []Attempt
	for range 12 {
		if at, _ := l.ReserveToken(a); at != nil {
			toks = append(toks, at)
		}
	}
	if len(toks) != 10 {
		t.Fatalf("%d token reservations, want 10", len(toks))
	}
	toks[3].Undecided()
	if ok, _ := tokenAllowed(l, a); !ok {
		t.Fatal("an undecided check kept its place")
	}
}

// AUTH3: from many addresses together, an account takes AccountFactor
// times the limit of wrong passwords at once, then one more each time one
// comes back (FailedLogins per FailedLoginWindow: a minute): about what
// one address may try alone. Never a lock: a wait of at most a minute.
func TestAccountSlowsDownAcrossAddresses(t *testing.T) {
	l, c := newTest(DefaultConfig())
	free := AccountFactor * 10
	from := func(i int) netip.Addr { return netip.MustParseAddr(fmt.Sprintf("2001:db8:77:%x::1", i)) }
	for i := range free {
		if !passwordFailed(l, from(i), "ops") {
			t.Fatalf("wrong password %d refused, before the account's %d", i+1, free)
		}
	}
	ok, wait := passwordAllowed(l, from(free), "ops")
	if ok || wait != time.Minute {
		t.Fatalf("past the allowance: ok=%v wait=%v, want a minute's wait", ok, wait)
	}
	// From then on one a minute, from whatever address: an hour of guessing
	// from a fresh address each time gets 60 more, not 60 × 10.
	checked := 0
	for i := range 600 {
		c.add(6 * time.Second)
		if passwordFailed(l, from(1000+i), "ops") {
			checked++
		}
	}
	if checked != 60 {
		t.Fatalf("%d wrong passwords checked in an hour past the allowance, want 60", checked)
	}
	// Other accounts are not slowed.
	if ok, _ := passwordAllowed(l, from(5000), "ann"); !ok {
		t.Fatal("another account is slowed")
	}
	// Left alone, the allowance fills up again, and is forgotten.
	c.add(time.Duration(free) * time.Minute)
	for i := range free {
		if !passwordFailed(l, from(6000+i), "ops") {
			t.Fatalf("wrong password %d refused after the allowance filled again", i+1)
		}
	}
	c.add(time.Duration(free) * time.Minute)
	l.Sweep()
	if len(l.accounts) != 0 {
		t.Fatalf("%d account counts kept with nothing to remember", len(l.accounts))
	}
}

// One address alone never uses up an account's allowance, a stranger's or
// the owner's own forgotten script: its own limit stops it first, window
// after window.
func TestOneAddressNeverSlowsTheAccount(t *testing.T) {
	l, c := newTest(DefaultConfig())
	script := netip.MustParseAddr("198.51.100.20")
	for range 24 * 6 { // a day of ten-minute windows
		for range 10 {
			passwordFailed(l, script, "ops")
		}
		c.add(10 * time.Minute)
		if ok, wait := passwordAllowed(l, netip.MustParseAddr("192.0.2.200"), "ops"); !ok {
			t.Fatalf("one address slowed the account for a new place: wait %v", wait)
		}
	}
}

// AUTH3, the other half: a stranger using up the account's allowance does
// not keep its owner out of the places they signed in from, however long it
// goes on, and the owner's right passwords do not hand the stranger a new
// allowance.
func TestAccountSlowdownSparesKnownPlaces(t *testing.T) {
	l, c := newTest(DefaultConfig())
	home := netip.MustParseAddr("198.51.100.7")
	phone := netip.MustParseAddr("2001:db8:1:2:aaaa::1") // the same /64 later, another address
	for _, a := range []netip.Addr{home, phone} {
		at, _, _ := l.ReservePassword(a, "ops")
		at.Right()
	}
	stranger := func(i int) netip.Addr { return netip.MustParseAddr(fmt.Sprintf("2001:db8:66:%x::1", i)) }
	n := 0
	for passwordFailed(l, stranger(n), "ops") {
		n++
	}
	if n != AccountFactor*10 {
		t.Fatalf("the stranger had %d guesses before being slowed, want %d", n, AccountFactor*10)
	}
	if ok, _ := passwordAllowed(l, netip.MustParseAddr("192.0.2.200"), "ops"); ok {
		t.Fatal("a new place is not slowed")
	}
	// An hour on: the stranger takes every one that comes back, and the
	// owner signs in from home and the phone's /64 whenever they like.
	for minute := range 60 {
		c.add(time.Minute)
		passwordFailed(l, stranger(n), "ops")
		n++
		for _, a := range []netip.Addr{home, netip.MustParseAddr("2001:db8:1:2:bbbb::9")} {
			at, wait, _ := l.ReservePassword(a, "ops")
			if at == nil {
				t.Fatalf("minute %d: the owner at %s is kept out by a stranger: wait %v", minute, a, wait)
			}
			at.Right()
		}
		if ok, _ := passwordAllowed(l, stranger(n), "ops"); ok {
			t.Fatalf("minute %d: the owner's right passwords gave the stranger another guess", minute)
		}
	}
	// The owner's own wrong passwords at home still meet their own limit.
	for range 10 {
		passwordFailed(l, home, "ops")
	}
	if ok, _ := passwordAllowed(l, home, "ops"); ok {
		t.Fatal("ten wrong passwords at home did not pause that name there")
	}
	// Places are forgotten after KnownFor without a right password.
	c.add(KnownFor)
	l.Sweep()
	for passwordFailed(l, stranger(n), "ops") {
		n++
	}
	if ok, _ := passwordAllowed(l, netip.MustParseAddr("2001:db8:1:2:cccc::1"), "ops"); ok {
		t.Fatal("a place kept past KnownFor")
	}
}

// Undecided and Right give back what the check took, so a check that could
// not be made costs nothing.
func TestUndecidedLeavesTheAccountAsItWas(t *testing.T) {
	l, _ := newTest(DefaultConfig())
	for i := range AccountFactor*10 - 1 {
		passwordFailed(l, netip.AddrFrom4([4]byte{203, 0, 113, byte(i)}), "ops")
	}
	for range 5 {
		if ok, _ := passwordAllowed(l, netip.MustParseAddr("192.0.2.9"), "ops"); !ok {
			t.Fatal("undecided checks used up the account's allowance")
		}
	}
}

// SEC2 bypass attempt: made-up names, sprayed from many /64s, cannot grow
// the per-account counts without bound (they are kept a day). The table
// stops at AccountSlots, and a real account in it is still counted.
func TestAccountCountsAreBounded(t *testing.T) {
	l, _ := newTest(DefaultConfig())
	n := 0
	for net := 0; n < 2*AccountSlots; net++ {
		a := netip.MustParseAddr(fmt.Sprintf("2001:db8:%x:%x::1", net>>16, net&0xffff))
		for range SprayFactor * 10 {
			passwordFailed(l, a, "made-up-"+strconv.Itoa(n))
			n++
		}
	}
	if len(l.accounts) > AccountSlots {
		t.Fatalf("%d account counts held for %d names, want at most %d", len(l.accounts), n, AccountSlots)
	}
	// Every slot now holds about two names' failures, under the free count:
	// the flood slowed nobody by itself, and ops still counts as before.
	for i := range AccountFactor*10 + 1 {
		passwordFailed(l, netip.AddrFrom4([4]byte{203, 0, 113, byte(i)}), "ops")
	}
	if ok, _ := passwordAllowed(l, netip.MustParseAddr("192.0.2.77"), "ops"); ok {
		t.Fatal("ops is not slowed after the flood")
	}
}
