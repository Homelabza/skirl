// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"encoding/binary"
	"hash/maphash"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// Failures behind a proxy Skirl does not believe (docs/specs/SEC3.md,
// AUTH8). With proxy mode off, or the proxy not on the trusted list,
// every visitor seems to come from the proxy's address. Counted by that
// address alone, one stranger's bad tokens refused every token for
// everyone, and ten wrong admin passwords refused the admin's right one,
// from anywhere behind the proxy.
//
// Such a request still says whom it is for: the proxy wrote the address
// it saw into X-Forwarded-For, as its last entry. Skirl does not believe
// it enough to count anything else by it (request limits, the addresses
// shown), but failed credentials can be kept apart by it: each claimed
// client gets a stand-in address, and signin.go counts its failures twice,
// against the stand-in and against the connecting address.
//
//   - Tokens: only the stand-in's own count refuses. A bad token stops the
//     client that sent it, nobody else; tokens cannot be guessed (about 150
//     random bits), so there is nothing to bound across clients. They
//     still count toward the connecting address's passwords (SprayFactor).
//   - Passwords: the stand-in's own counts refuse it, and so do the
//     connecting address's, as before, except for a stand-in that
//     presented a right credential (a password or a token) in the last
//     KnownFor: someone who used Skirl from there before goes on, bounded
//     by their own counts. So a client that writes the header itself, a
//     new address every time, gets no more guesses than one address, and
//     strangers' guesses behind a real proxy refuse only those who never
//     signed in from where they are, until the window ends.
//
// The account allowance (AUTH3) counts each claimed client as a place of
// its own.
//
// A stand-in is an IPv6 address in 3fff::/20, which RFC 9637 reserves for
// documentation: no client ever has one. Its bits 20 to 39 are a keyed
// hash of the connecting address's /64 or /32, and bits 40 to 63 one of
// that and the claimed address, so a /64 is one claimed client and the /40
// is the connecting address. It is only counted, never shown or stored.

var (
	standInRange = netip.MustParsePrefix("3fff::/20")
	standInSeed  = maphash.MakeSeed()
)

// standInPeerBits is the prefix all stand-ins of one connecting address share.
const standInPeerBits = 40

// FailureAddr is the address failed credentials of r are counted against:
// ClientAddr, unless r carries X-Forwarded-For that p does not believe
// (proxy mode off, or the connection not from a trusted proxy); then the
// stand-in of the client its last entry names (see above).
func FailureAddr(r *http.Request, p Proxy) netip.Addr {
	remote := remoteAddr(r)
	if !remote.IsValid() || (p.Enabled && p.trusted(remote)) {
		return ClientAddr(r, p)
	}
	values := r.Header.Values("X-Forwarded-For")
	if len(values) == 0 {
		return remote
	}
	parts := strings.Split(values[len(values)-1], ",")
	claimed, ok := parseHop(parts[len(parts)-1])
	if !ok {
		return remote
	}
	return standIn(remote, claimed)
}

// standIn makes the stand-in address of claimed behind remote.
func standIn(remote, claimed netip.Addr) netip.Addr {
	var h maphash.Hash
	h.SetSeed(standInSeed)
	b, _ := addrKey(remote).MarshalBinary()
	_, _ = h.Write(b)
	peer := h.Sum64()
	_, _ = h.Write([]byte{0})
	b, _ = addrKey(claimed).MarshalBinary()
	_, _ = h.Write(b)
	own := h.Sum64()
	// 20 bits of the range, 20 of the peer, 24 of the claimed client, zeros.
	hi := uint64(0x3fff0)<<44 | (peer&0xfffff)<<24 | own&0xffffff
	var a [16]byte
	binary.BigEndian.PutUint64(a[:8], hi)
	return netip.AddrFrom16(a)
}

// peerOf is the connecting address of stand-in p, as a key of the counts,
// and whether p is a stand-in.
func peerOf(p netip.Prefix) (netip.Prefix, bool) {
	if !standInRange.Contains(p.Addr()) {
		return netip.Prefix{}, false
	}
	g, err := p.Addr().Prefix(standInPeerBits)
	return g, err == nil
}

// heardKey is one stand-in of one connecting address.
type heardKey struct{ peer, standIn netip.Prefix }

// maxHeard bounds the stand-ins remembered (the oldest go first).
const maxHeard = 4096

// wasHeard reports whether stand-in p presented a right credential within
// KnownFor; l.mu must be held.
func (l *Limiter) wasHeard(peer, p netip.Prefix, now time.Time) bool {
	t, ok := l.heard[heardKey{peer, p}]
	return ok && now.Sub(t) < KnownFor
}

// hear remembers that stand-in p presented a right credential; l.mu must
// be held.
func (l *Limiter) hear(peer, p netip.Prefix, now time.Time) {
	l.heard[heardKey{peer, p}] = now
	for len(l.heard) > maxHeard {
		var oldest heardKey
		first := true
		for k, t := range l.heard {
			if first || t.Before(l.heard[oldest]) {
				oldest, first = k, false
			}
		}
		delete(l.heard, oldest)
	}
}

// sweepHeard forgets the stand-ins not heard within KnownFor; l.mu must
// be held.
func (l *Limiter) sweepHeard(now time.Time) {
	for k, t := range l.heard {
		if now.Sub(t) >= KnownFor {
			delete(l.heard, k)
		}
	}
}
