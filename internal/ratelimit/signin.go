// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"hash/maphash"
	"net/netip"
	"sync"
	"time"
)

// Failed sign-ins (docs/specs/T3.md, item 1; docs/specs/SEC2.md, AUTH1 and
// AUTH3; docs/help/rate-limits.md).
//
// Every credential check is reserved before it is made: ReserveToken and
// ReservePassword count it as a failure at once, under the limiter's lock,
// and only a check that proves right (Attempt.Right), or that could not be
// made (Attempt.Undecided), is taken back. So however many requests arrive
// at the same moment, no more of them are checked than the limits allow:
// the tenth reservation is the last, whatever the first nine turn out to be.
//
// Three counts, each over FailedLoginWindow from its first failure, fixed:
//
//   - per address, every failure from it: a bad token, a wrong password,
//     credentials that cannot be read, a wrong setup token. At FailedLogins
//     the address's tokens are refused; at SprayFactor times that, its
//     passwords too.
//   - per address and user name, the wrong passwords for that name. At
//     FailedLogins that name's passwords from that address are refused.
//
// So a script with a bad token pauses only the tokens from its address,
// and one account under attack does not lock out another: a right
// password for any other name still works. A wrong password counts
// toward the address's tokens as well, as in ntfy, which refuses every
// credential from an address once it failed too often (the golden run's
// TestAuthFailureLimit checks that a token is refused after wrong
// passwords).
//
// And one per account, the user name from every address together (AUTH3),
// which slows guessing down and never locks anyone out (OWASP's
// Authentication Cheat Sheet: count failed sign-ins per account, not per
// address, and do not let the count become a way to lock people out; its
// device-cookie protocol: clients the account already used stay out of
// what strangers cause). Each account has an allowance of AccountFactor
// times FailedLogins wrong passwords, which fills again at FailedLogins per
// FailedLoginWindow (one a minute with the defaults); a password for it
// takes one before it is checked, and a right one gives it back. Once it is
// used up, a password from a place the account has not signed in from
// waits until one is back. So from every address together an account gets
// about what one address may try on its own, and one address alone, a
// stranger's or the owner's forgotten script, never uses it up: its own
// limit stops it first.
//
// A place is an address as visitors count it (IPv4 /32, IPv6 /64); an
// account's places are those a right password for it came from in the last
// KnownFor. They are never held back by the account's allowance, only by
// their own per-address limits, and take from it only what is there, so a
// stranger guessing from anywhere cannot keep the owner out of the places
// they sign in from, however long it goes on.
//
// The account counts live in a table of at most AccountSlots, by a keyed
// hash of the user name with a key of each server's own: names nobody has
// (a spray of made-up ones) cannot fill the memory, and they are counted
// exactly as real ones, so the slowdown says nothing about which names
// exist. Two names share a slot by chance, 1 in AccountSlots, and nobody
// can pick a name that shares one on purpose; a flood of names wide enough
// to drain every slot slows every account for new places, and still keeps
// nobody out of the places they use.
//
// Behind a proxy Skirl does not believe, each client the proxy names
// counts on its own as well, by a stand-in address (standin.go, AUTH8).
//
// These limits apply even with Disabled set and to exempt addresses.
// FailedLogins 0 turns them all off.

// AccountFactor: an account's allowance, from all addresses together, is
// this many times FailedLogins wrong passwords at once. More than one
// address's worth, so a single address never uses it up for anyone else.
const AccountFactor = 2

// KnownFor is how long a place stays the account's after a right password
// came from it; maxKnown, how many it keeps (the oldest goes first).
const (
	KnownFor = 30 * 24 * time.Hour
	maxKnown = 32
)

// AccountSlots bounds the per-account counts held.
const AccountSlots = 1 << 16

// An Attempt is a credential check the limiter has already counted as a
// failure. Right takes it back once the credential proved right (and, for a
// password, makes the address one of the account's places). Undecided takes
// it back when the check could not be made, so nothing was learned (the
// database failed, the request ended first). A wrong credential is left
// counted: no call is needed. Only the first call counts.
type Attempt interface {
	Right()
	Undecided()
}

// account is the per-account allowance (AUTH3), kept as the time it will
// be full again (full: zero, or not after now): each password taken moves
// it one accountEvery later, and none may be taken that would move it more
// than the whole allowance's worth past now. Times, not counts, so no
// rounding creeps in.
type account struct {
	full   time.Time
	places map[netip.Prefix]time.Time // where right passwords came from, and when
}

type attempt struct {
	l       *Limiter
	addr    *loginWindow
	name    *loginWindow
	account *account // set when it took one from the account's allowance
	acc     *account // the account, for Right to remember the place
	place   netip.Prefix
	// For a stand-in (standin.go): its connecting address, and that
	// address's counts, which this attempt was counted in too.
	peer               netip.Prefix
	peerAddr, peerName *loginWindow
	once               sync.Once
}

// noAttempt is what an Attempt is with the limit off.
type noAttempt struct{}

func (noAttempt) Right()     {}
func (noAttempt) Undecided() {}

func (a *attempt) Right() { a.settle(true) }

func (a *attempt) Undecided() { a.settle(false) }

func (a *attempt) settle(right bool) {
	a.once.Do(func() {
		l := a.l
		l.mu.Lock()
		defer l.mu.Unlock()
		uncount(a.addr)
		uncount(a.name)
		uncount(a.peerAddr)
		uncount(a.peerName)
		now := l.now()
		if right && a.peer.IsValid() {
			l.hear(a.peer, a.place, now)
		}
		if a.account != nil {
			a.account.full = a.account.full.Add(-l.accountEvery())
		}
		if right && a.acc != nil {
			remember(a.acc, a.place, now)
		}
	})
}

// remember makes place one of acc's places, dropping the oldest beyond
// maxKnown.
func remember(acc *account, place netip.Prefix, now time.Time) {
	if acc.places == nil {
		acc.places = make(map[netip.Prefix]time.Time)
	}
	acc.places[place] = now
	for len(acc.places) > maxKnown {
		var oldest netip.Prefix
		first := true
		for p, t := range acc.places {
			if first || t.Before(acc.places[oldest]) {
				oldest, first = p, false
			}
		}
		delete(acc.places, oldest)
	}
}

// ReserveToken counts a token from addr, or another secret that names
// nobody (the setup token, credentials that cannot be read), before it is
// checked. When addr may not present one now, the Attempt is nil and
// retryAfter says how long until it may.
func (l *Limiter) ReserveToken(addr netip.Addr) (Attempt, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cfg.FailedLogins <= 0 {
		return noAttempt{}, 0
	}
	now := l.now()
	k := addrKey(addr)
	if wait := l.refused(l.addrs[k], l.cfg.FailedLogins, now); wait > 0 {
		return nil, wait
	}
	at := &attempt{l: l, place: k}
	// A stand-in's bad token refuses only the stand-in, and counts toward
	// its connecting address's passwords (standin.go).
	if peer, ok := peerOf(k); ok {
		at.peer, at.peerAddr = peer, count(l, l.addrs, peer, now)
	}
	at.addr = count(l, l.addrs, k, now)
	return at, 0
}

// ReservePassword counts a password for name from addr before it is
// checked: against the name at that address, the address, and the
// account. name is the user name as the account has it (lower case). When
// it may not be tried now, the Attempt is nil, retryAfter says how long
// until it may, and account says it is the account's allowance that holds
// it (the address's own limits would let it through).
func (l *Limiter) ReservePassword(addr netip.Addr, name string) (a Attempt, retryAfter time.Duration, account bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cfg.FailedLogins <= 0 {
		return noAttempt{}, 0, false
	}
	now := l.now()
	p := addrKey(addr)
	acc := l.accountOf(name)
	own := max(l.refused(l.names[nameKey{p, name}], l.cfg.FailedLogins, now),
		l.refused(l.addrs[p], SprayFactor*l.cfg.FailedLogins, now))
	if own > 0 {
		return nil, own, false
	}
	// A stand-in is held by its connecting address's counts too, unless it
	// presented a right credential before (standin.go).
	peer, standIn := peerOf(p)
	if standIn && !l.wasHeard(peer, p, now) {
		if wait := max(l.refused(l.names[nameKey{peer, name}], l.cfg.FailedLogins, now),
			l.refused(l.addrs[peer], SprayFactor*l.cfg.FailedLogins, now)); wait > 0 {
			return nil, wait, false
		}
	}
	at := &attempt{l: l, acc: acc, place: p}
	if next, wait := l.takeOne(acc, now); wait == 0 {
		acc.full = next
		at.account = acc
	} else if !known(acc, p, now) {
		return nil, wait, true
	}
	// A place of the account's own goes on with the allowance used up,
	// taking nothing: its own limits above bound it.
	if standIn {
		at.peer = peer
		at.peerAddr, at.peerName = count(l, l.addrs, peer, now), count(l, l.names, nameKey{peer, name}, now)
	}
	at.addr, at.name = count(l, l.addrs, p, now), count(l, l.names, nameKey{p, name}, now)
	return at, 0, false
}

// accountEvery is how often one comes back to an account's allowance:
// FailedLogins per FailedLoginWindow.
func (l *Limiter) accountEvery() time.Duration {
	return l.cfg.FailedLoginWindow / time.Duration(l.cfg.FailedLogins)
}

// takeOne says when acc would be full again after one more password, and
// 0; or, when the allowance is used up, how long until one is back.
// l.mu must be held.
func (l *Limiter) takeOne(acc *account, now time.Time) (time.Time, time.Duration) {
	every := l.accountEvery()
	next := now.Add(every)
	if acc.full.After(now) {
		next = acc.full.Add(every)
	}
	if over := next.Sub(now) - time.Duration(AccountFactor*l.cfg.FailedLogins)*every; over > 0 {
		return time.Time{}, over
	}
	return next, 0
}

// accountSlot is name's slot in the account table.
func (l *Limiter) accountSlot(name string) uint32 {
	return uint32(maphash.String(l.seed, name) % AccountSlots)
}

// accountOf returns name's account allowance, made (full) if there was
// none; l.mu must be held.
func (l *Limiter) accountOf(name string) *account {
	slot := l.accountSlot(name)
	acc := l.accounts[slot]
	if acc == nil {
		acc = &account{}
		l.accounts[slot] = acc
	}
	return acc
}

// known reports whether place is one of acc's places.
func known(acc *account, place netip.Prefix, now time.Time) bool {
	t, ok := acc.places[place]
	return ok && now.Sub(t) < KnownFor
}

// refused is how long w still refuses at limit failures, 0 if it does
// not; l.mu must be held.
func (l *Limiter) refused(w *loginWindow, limit int, now time.Time) time.Duration {
	if w == nil || w.failures < limit {
		return 0
	}
	if end := w.start.Add(l.cfg.FailedLoginWindow); now.Before(end) {
		return end.Sub(now)
	}
	return 0
}

// count adds a failure to k's window, starting one if there is none or it
// ended, and returns the window; l.mu must be held.
func count[K comparable](l *Limiter, m map[K]*loginWindow, k K, now time.Time) *loginWindow {
	if w := m[k]; w != nil && now.Before(w.start.Add(l.cfg.FailedLoginWindow)) {
		w.failures++
		return w
	}
	w := &loginWindow{start: now, failures: 1}
	m[k] = w
	return w
}

// uncount takes back a failure count added; l.mu must be held. A window
// that has ended since, or was replaced, is changed harmlessly.
func uncount(w *loginWindow) {
	if w != nil && w.failures > 0 {
		w.failures--
	}
}

// sweepWindows forgets the windows that have ended.
func sweepWindows[K comparable](m map[K]*loginWindow, now time.Time, window time.Duration) {
	for k, w := range m {
		if !now.Before(w.start.Add(window)) {
			delete(m, k)
		}
	}
}

// sweepAccounts forgets old places, and the accounts whose allowance is
// full again with no place left to remember; l.mu must be held.
func (l *Limiter) sweepAccounts(now time.Time) {
	for slot, acc := range l.accounts {
		for p, t := range acc.places {
			if now.Sub(t) >= KnownFor {
				delete(acc.places, p)
			}
		}
		if !acc.full.After(now) && len(acc.places) == 0 {
			delete(l.accounts, slot)
		}
	}
}
