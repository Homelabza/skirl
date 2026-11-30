// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// dialer opens the connections of the push client and of the push check
// (SEC1 SSRF0 and SSRF1; RC1, 1.3). It resolves the name itself and puts
// every address through the address check before any socket is opened,
// then connects only to the addresses that passed, so what is dialled is
// what was checked and a refusal is always the check's own error. With the
// check in net.Dialer's Control alone, it ran once the socket was made: on
// a host without IPv6, ::1 failed first with "address family not
// supported" and the check was never asked. Control still checks the
// address each socket connects to.
//
// The addresses are tried as net.Dialer tries a name's: in the resolver's
// order, those of the first family one after another, each with its share
// of the time left, and the other family fallbackDelay later, or as soon as
// the first has failed (RFC 8305, "Happy Eyeballs"); the first connection
// made wins.
type dialer struct {
	check   func(netip.Addr) error
	timeout time.Duration // the whole dial, the lookup and every address
	// lookup is a name's addresses, in the order to try them ("ip", "ip4"
	// or "ip6"): the default resolver's, which sorts them by RFC 6724 for
	// this host. Tests give another resolver, or a fixed answer.
	lookup func(ctx context.Context, family, host string) ([]netip.Addr, error)
	// connect opens one connection to an address that passed: net.Dialer's,
	// whose Control checks it again. Tests replace it to see which
	// sockets would be opened, or to play a host without IPv6.
	connect func(ctx context.Context, network string, addr netip.AddrPort) (net.Conn, error)
}

// fallbackDelay is net.Dialer's: how long the first family has before the
// other one starts.
const fallbackDelay = 300 * time.Millisecond

// partialMinimum is net.Dialer's least time for one address of several.
const partialMinimum = 2 * time.Second

// newDialer checks every address it dials, after DNS and before the socket.
func newDialer(check func(netip.Addr) error) *dialer {
	nd := &net.Dialer{
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return fmt.Errorf("refusing to connect to %q: %w", address, err)
			}
			return check(ap.Addr())
		},
	}
	return &dialer{
		check:   check,
		timeout: sendTimeout,
		lookup:  lookupHost,
		connect: func(ctx context.Context, network string, addr netip.AddrPort) (net.Conn, error) {
			// The tests' guard (offline.go): nothing outside this machine.
			if err := guard.addr(addr); err != nil {
				return nil, &net.OpError{Op: "dial", Net: network, Addr: net.TCPAddrFromAddrPort(addr), Err: err}
			}
			return nd.DialContext(ctx, network, addr.String())
		},
	}
}

// lookupHost is the default resolver's, after the tests' guard (offline.go)
// has let the name through.
func lookupHost(ctx context.Context, family, host string) ([]netip.Addr, error) {
	if err := guard.lookup(host); err != nil {
		return nil, err
	}
	return net.DefaultResolver.LookupNetIP(ctx, family, host)
}

// DialContext connects to address (host:port) over network ("tcp", "tcp4"
// or "tcp6"). Its errors are net.Dialer's: a *net.OpError with Op "dial",
// around the lookup's *net.DNSError, the address check's refusal or the
// connection's own error.
func (d *dialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if d.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d.timeout)
		defer cancel()
	}
	fail := func(addr net.Addr, err error) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: network, Addr: addr, Err: err}
	}
	host, service, err := net.SplitHostPort(address)
	if err != nil {
		return fail(nil, err)
	}
	family := map[string]string{"tcp": "ip", "tcp4": "ip4", "tcp6": "ip6"}[network]
	if family == "" {
		return fail(nil, net.UnknownNetworkError(network))
	}
	port, err := net.DefaultResolver.LookupPort(ctx, network, service)
	if err != nil {
		return fail(nil, err)
	}
	ips, err := d.lookup(ctx, family, host)
	if err != nil {
		return fail(nil, err)
	}
	var passed []netip.AddrPort
	var refused error
	var refusedAddr net.Addr
	for _, ip := range ips {
		ap := netip.AddrPortFrom(ip.Unmap(), uint16(port)) //nolint:gosec // G115: LookupPort answers 0 to 65535
		if err := d.check(ap.Addr()); err != nil {
			if refused == nil {
				refused, refusedAddr = err, net.TCPAddrFromAddrPort(ap)
			}
			continue
		}
		passed = append(passed, ap)
	}
	if len(passed) == 0 {
		if refused == nil {
			refused = &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		return fail(refusedAddr, refused)
	}
	primaries, fallbacks := passed, []netip.AddrPort(nil)
	if network == "tcp" {
		primaries, fallbacks = partition(passed)
	}
	return d.parallel(ctx, network, primaries, fallbacks)
}

// partition splits addrs into those of the first one's family and the rest,
// each in order.
func partition(addrs []netip.AddrPort) (primaries, fallbacks []netip.AddrPort) {
	for _, a := range addrs {
		if a.Addr().Is4() == addrs[0].Addr().Is4() {
			primaries = append(primaries, a)
		} else {
			fallbacks = append(fallbacks, a)
		}
	}
	return primaries, fallbacks
}

// parallel races primaries against fallbacks, the fallbacks starting
// fallbackDelay later or when the primaries have failed. The error is the
// primaries' when both fail.
func (d *dialer) parallel(ctx context.Context, network string, primaries, fallbacks []netip.AddrPort) (net.Conn, error) {
	if len(fallbacks) == 0 {
		return d.serial(ctx, network, primaries)
	}
	type result struct {
		conn    net.Conn
		err     error
		primary bool
	}
	results := make(chan result)
	returned := make(chan struct{})
	defer close(returned)
	race := func(ctx context.Context, addrs []netip.AddrPort, primary bool) {
		c, err := d.serial(ctx, network, addrs)
		select {
		case results <- result{c, err, primary}:
		case <-returned: // the other won: this one is not wanted
			if c != nil {
				_ = c.Close()
			}
		}
	}
	primaryCtx, cancelPrimary := context.WithCancel(ctx)
	defer cancelPrimary()
	go race(primaryCtx, primaries, true)
	fallback := time.NewTimer(fallbackDelay)
	defer fallback.Stop()
	fallbackCtx, cancelFallback := context.WithCancel(ctx)
	defer cancelFallback()
	var primaryErr error
	pending := 1
	started := false
	for {
		select {
		case <-fallback.C:
			if !started {
				started = true
				pending++
				go race(fallbackCtx, fallbacks, false)
			}
		case r := <-results:
			pending--
			if r.err == nil {
				return r.conn, nil
			}
			if r.primary {
				primaryErr = r.err
				if !started {
					fallback.Reset(0) // the primaries failed: no reason to wait
				}
			} else if primaryErr == nil {
				primaryErr = r.err // reported only if the primaries have none
			}
			if pending == 0 && started {
				return nil, primaryErr
			}
		}
	}
}

// serial tries addrs in order, each with its share of the time left (at
// least partialMinimum while there is that much), and gives the first
// address's error when none connects.
func (d *dialer) serial(ctx context.Context, network string, addrs []netip.AddrPort) (net.Conn, error) {
	var first error
	for i, a := range addrs {
		if err := ctx.Err(); err != nil {
			if first == nil {
				first = &net.OpError{Op: "dial", Net: network, Addr: net.TCPAddrFromAddrPort(a), Err: err}
			}
			break
		}
		c, err := d.connectBy(ctx, network, a, len(addrs)-i)
		if err == nil {
			return c, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, first
}

// connectBy connects to a with its share of the time left when left
// addresses remain.
func (d *dialer) connectBy(ctx context.Context, network string, a netip.AddrPort, left int) (net.Conn, error) {
	if deadline, ok := ctx.Deadline(); ok && left > 1 {
		share := time.Until(deadline) / time.Duration(left)
		share = max(share, min(partialMinimum, time.Until(deadline)))
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, share)
		defer cancel()
	}
	return d.connect(ctx, network, a)
}

// dialTLS opens a TLS connection to address through d, the handshake bound
// by ctx; the push check's (Reach).
func (d *dialer) dialTLS(ctx context.Context, address string, cfg *tls.Config) (*tls.Conn, error) {
	raw, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	conn := tls.Client(raw, cfg)
	if err := conn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return conn, nil
}
