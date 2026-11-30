// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

// refusedByTheCheck says whether err is the address check's refusal of ip
// as the dialer reports it: a *net.OpError for the dial around exactly the
// check's own error, not a socket's.
func refusedByTheCheck(err error, ip netip.Addr) bool {
	var op *net.OpError
	want := blockedAddr(ip.Unmap().WithZone("")) // a name's addresses come without a zone
	return want != nil && errors.As(err, &op) && op.Op == "dial" && op.Err != nil && op.Err.Error() == want.Error() &&
		strings.HasSuffix(err.Error(), ": not a public address")
}

// RC1, 1.3: the address check answers before any socket is opened, for an
// address literal and for every answer of a name, so on a machine without
// IPv6 a refusal is the check's and not "address family not supported";
// only the addresses that passed are ever dialled. Played on both kinds of
// machine through the connect seam, so no real socket and no host network.
func TestDialRefusesBeforeAnySocket(t *testing.T) {
	for _, m := range machines {
		for _, addr := range []string{"[::1]:443", "[::ffff:127.0.0.1]:443", "[fe80::1%25en0]:443", "[fd00:ec2::254]:443", "127.0.0.1:443", "169.254.169.254:80"} {
			addr = strings.Replace(addr, "%25", "%", 1)
			var sockets []netip.Addr
			var mu sync.Mutex
			d := newDialer(blockedAddr)
			d.connect = onMachine(m.ipv6, &sockets, &mu)
			_, err := d.DialContext(context.Background(), "tcp", addr)
			host, _, _ := net.SplitHostPort(addr)
			if ip := netip.MustParseAddr(host); len(sockets) > 0 || !refusedByTheCheck(err, ip) {
				t.Errorf("%s, %s: sockets for %v, err %v", m.name, addr, sockets, err)
			}
		}

		// Ways round it: a family of its own, a port by name, IPv4 written as
		// IPv6, another kind of network.
		var sockets []netip.Addr
		var mu sync.Mutex
		for _, c := range []struct{ network, addr string }{{"tcp6", "[::1]:443"}, {"tcp4", "127.0.0.1:443"}, {"tcp", "[::127.0.0.1]:https"}, {"tcp", "[::ffff:a9fe:a9fe]:443"}} {
			d := newDialer(blockedAddr)
			d.connect = onMachine(m.ipv6, &sockets, &mu)
			_, err := d.DialContext(context.Background(), c.network, c.addr)
			host, _, _ := net.SplitHostPort(c.addr)
			if !refusedByTheCheck(err, netip.MustParseAddr(host)) {
				t.Errorf("%s, %s %s: %v", m.name, c.network, c.addr, err)
			}
		}
		d := newDialer(blockedAddr)
		d.connect = onMachine(m.ipv6, &sockets, &mu)
		if _, err := d.DialContext(context.Background(), "unix", "/var/run/docker.sock"); err == nil {
			t.Errorf("%s: a unix socket was dialled", m.name)
		}
		if len(sockets) > 0 {
			t.Errorf("%s: sockets for %v", m.name, sockets)
		}

		// A name with private and public answers: only the public one is dialled.
		dns := &fakeDNS{answers: map[uint16][]netip.Addr{1: {netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("93.184.215.14")}, 28: {netip.MustParseAddr("::1")}}}
		d = newDialer(blockedAddr)
		d.lookup, d.connect = dns.resolver().LookupNetIP, onMachine(m.ipv6, &sockets, &mu)
		if _, err := d.DialContext(context.Background(), "tcp", "fcm.googleapis.com:443"); !errors.Is(err, errWouldConnect) ||
			len(sockets) != 1 || sockets[0] != netip.MustParseAddr("93.184.215.14") {
			t.Errorf("%s, private and public answers: sockets for %v, err %v", m.name, sockets, err)
		}
	}
}

// On a machine without IPv6, a push service with IPv6 and IPv4 addresses is
// still reached, over IPv4, at once: the IPv6 socket fails and the IPv4
// address is tried without waiting for the fallback delay.
func TestDialFallsBackToTheOtherFamily(t *testing.T) {
	v6, v4 := netip.MustParseAddr("2a00:1450:4001:80b::200a"), netip.MustParseAddr("142.250.180.10")
	for _, m := range machines {
		var tried []netip.Addr
		var mu sync.Mutex
		fail := onMachine(m.ipv6, &tried, &mu)
		d := newDialer(blockedAddr)
		// IPv6 first, as the resolver orders them on a host that has it
		// (RFC 6724; the real resolver sorts by this host's own addresses).
		d.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return []netip.Addr{v6, v4}, nil }
		d.connect = func(ctx context.Context, network string, ap netip.AddrPort) (net.Conn, error) {
			if ap.Addr() == v4 {
				mu.Lock()
				tried = append(tried, v4)
				mu.Unlock()
				c, s := net.Pipe()
				_ = s.Close()
				return c, nil
			}
			if m.ipv6 { // an IPv6 path that is broken: it never answers
				mu.Lock()
				tried = append(tried, ap.Addr())
				mu.Unlock()
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return fail(ctx, network, ap)
		}
		start := time.Now()
		c, err := d.DialContext(context.Background(), "tcp", "fcm.googleapis.com:443")
		if err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		_ = c.Close()
		mu.Lock()
		got := append([]netip.Addr(nil), tried...)
		mu.Unlock()
		if len(got) != 2 || !got[0].Is6() || got[1] != v4 {
			t.Errorf("%s: tried %v; want the IPv6 address, then the IPv4 one", m.name, got)
		}
		// Not the whole timeout: the fallback delay at most (generous under load).
		if took := time.Since(start); took > d.timeout/2 {
			t.Errorf("%s: connecting took %s", m.name, took)
		}
	}
}

// Each address of several gets its share of the time, so one that never
// answers does not take all of it from the next.
func TestDialSharesTheTimeBetweenAddresses(t *testing.T) {
	first, second := netip.MustParseAddr("93.184.215.14"), netip.MustParseAddr("93.184.215.15")
	d := newDialer(blockedAddr)
	d.timeout = 6 * time.Second
	d.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return []netip.Addr{first, second}, nil }
	var share time.Duration
	d.connect = func(ctx context.Context, _ string, ap netip.AddrPort) (net.Conn, error) {
		if ap.Addr() == first {
			deadline, _ := ctx.Deadline()
			share = time.Until(deadline)
			return nil, errors.New("dropped") // as a timeout would end, without waiting for it
		}
		c, s := net.Pipe()
		_ = s.Close()
		return c, nil
	}
	c, err := d.DialContext(context.Background(), "tcp", "updates.push.services.mozilla.com:443")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if share > d.timeout/2 || share < partialMinimum {
		t.Errorf("the first of two addresses had %s of %s", share, d.timeout)
	}
}

// The check still runs on the address each socket connects to (net.Dialer's
// Control), the second line behind the one before the socket.
func TestDialChecksAgainAtConnect(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	var calls int
	var mu sync.Mutex
	d := newDialer(func(ip netip.Addr) error {
		mu.Lock()
		defer mu.Unlock()
		if calls++; calls == 1 {
			return nil // before the socket: let through
		}
		return blockedAddr(ip) // at connect: refused
	})
	c, err := d.DialContext(context.Background(), "tcp", ln.Addr().String())
	if c != nil {
		_ = c.Close()
	}
	if calls != 2 || err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("checks %d, err %v", calls, err)
	}
}
