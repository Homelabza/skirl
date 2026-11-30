// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// SEC1 review, area SSRF (the server reaching out), fixed in SEC3. These
// tests call the real endpoint check (CheckEndpoint), the real address check
// (blockedAddr) and the real dialer and client (newDialer, newClient).

// fakeDNS answers every A and AAAA query from a table, over an in-memory
// stream (no network, no real resolver): what a hostile or poisoned
// resolver would say about a push service's name.
type fakeDNS struct {
	mu      sync.Mutex
	answers map[uint16][]netip.Addr // query type (1 A, 28 AAAA) -> addresses
	queries int
}

func (f *fakeDNS) resolver() *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go f.serve(server)
		return client, nil // not a PacketConn: Go frames it as DNS over TCP
	}}
}

func (f *fakeDNS) serve(c net.Conn) {
	defer c.Close()
	for {
		var n uint16
		if err := binary.Read(c, binary.BigEndian, &n); err != nil {
			return
		}
		q := make([]byte, n)
		if _, err := io.ReadFull(c, q); err != nil {
			return
		}
		resp := f.answer(q)
		if resp == nil {
			return
		}
		out := binary.BigEndian.AppendUint16(nil, uint16(len(resp)))
		if _, err := c.Write(append(out, resp...)); err != nil {
			return
		}
	}
}

// answer builds a response to query q: the question copied, one answer
// per address of the asked type.
func (f *fakeDNS) answer(q []byte) []byte {
	if len(q) < 12 {
		return nil
	}
	i := 12
	for i < len(q) && q[i] != 0 {
		i += int(q[i]) + 1
	}
	if i+5 > len(q) {
		return nil
	}
	question := q[12 : i+5]
	qtype := binary.BigEndian.Uint16(q[i+1:])
	f.mu.Lock()
	addrs := f.answers[qtype]
	f.queries++
	f.mu.Unlock()
	h := make([]byte, 12)
	copy(h[0:2], q[0:2])                      // id
	binary.BigEndian.PutUint16(h[2:], 0x8580) // response, authoritative, RD, RA
	binary.BigEndian.PutUint16(h[4:], 1)      // one question
	binary.BigEndian.PutUint16(h[6:], uint16(len(addrs)))
	resp := append(h, question...)
	for _, a := range addrs {
		rr := []byte{0xc0, 0x0c} // the question's name
		rr = binary.BigEndian.AppendUint16(rr, qtype)
		rr = binary.BigEndian.AppendUint16(rr, 1) // IN
		rr = binary.BigEndian.AppendUint32(rr, 0) // TTL 0: a rebinding resolver's
		b := a.AsSlice()
		rr = binary.BigEndian.AppendUint16(rr, uint16(len(b)))
		resp = append(resp, append(rr, b...)...)
	}
	return resp
}

// errWouldConnect stops a dial that passed the address check, so the test
// never connects anywhere.
var errWouldConnect = errors.New("sec1: the address check let this address through; the dialer would connect now")

// machines are the hosts a dial is tried on: one with IPv6, and one
// without it (RC1, 1.3: there socket() refuses an IPv6 socket with
// EAFNOSUPPORT, "address family not supported", before anything else).
var machines = []struct {
	name string
	ipv6 bool
}{{"with IPv6", true}, {"without IPv6", false}}

// onMachine is the dialer's connect seam as a machine with or without IPv6
// answers it, opening no socket: an IPv6 address fails as socket() does on
// a host without IPv6, any other is stopped with errWouldConnect. sockets
// lists every address a socket would have been opened for.
func onMachine(ipv6 bool, sockets *[]netip.Addr, mu *sync.Mutex) func(context.Context, string, netip.AddrPort) (net.Conn, error) {
	return func(_ context.Context, network string, ap netip.AddrPort) (net.Conn, error) {
		mu.Lock()
		*sockets = append(*sockets, ap.Addr())
		mu.Unlock()
		if ap.Addr().Is6() && !ipv6 {
			return nil, &net.OpError{Op: "dial", Net: network, Addr: net.TCPAddrFromAddrPort(ap), Err: os.NewSyscallError("socket", syscall.EAFNOSUPPORT)}
		}
		return nil, errWouldConnect
	}
}

// dialThroughFakeDNS dials host:443 with the push client's real dialer and
// the real address check, resolving through dns, on a machine with or
// without IPv6 (onMachine: no socket is opened, so the host's own network
// plays no part). passed is what the check let through: the addresses a
// socket would have been opened for.
func dialThroughFakeDNS(t *testing.T, host string, dns *fakeDNS, ipv6 bool) (passed []netip.Addr, err error) {
	t.Helper()
	var mu sync.Mutex
	d := newDialer(blockedAddr)
	d.lookup = dns.resolver().LookupNetIP
	d.timeout = 3 * time.Second
	d.connect = onMachine(ipv6, &passed, &mu)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	if conn != nil {
		_ = conn.Close()
		t.Fatalf("dial to %s connected", host)
	}
	return passed, err
}

// TestSEC1_SSRF1_AddressCheckMissesSpecialRanges
//
// Finding SSRF1. Attacker 6/7: whoever can make a push service's name
// resolve where they like (a hostile or poisoned DNS resolver on the
// server's network, or the push provider's own DNS for the *.notify.windows.com
// and *.push.apple.com wildcards the allow-list accepts). The dial-time
// check (blockedAddr) refuses loopback, RFC 1918, link-local, ULA and
// unspecified, but not the other IANA special-purpose ranges: CGNAT
// 100.64.0.0/10 (Tailscale node addresses, Alibaba Cloud's metadata
// service at 100.100.100.200), NAT64 64:ff9b::/96 and 64:ff9b:1::/48
// with a private or loopback IPv4 inside, 6to4 2002::/16 with one inside,
// IPv4-compatible ::a.b.c.d, site-local fec0::/10, 0.0.0.0/8, 192.0.0.0/24,
// 198.18.0.0/15, 240.0.0.0/4 and the broadcast address. The dialer then
// opens a TCP connection to <address>:443 and sends a TLS ClientHello with
// the push service's name.
//
// Passing means every address below is refused at dial time as the other
// non-public ones are (for NAT64 and 6to4, by the IPv4 address inside, so a
// DNS64 network's public answers still work).
func TestSEC1_SSRF1_AddressCheckMissesSpecialRanges(t *testing.T) {
	for _, c := range []struct{ addr, why string }{
		{"100.64.0.1", "CGNAT 100.64.0.0/10 (RFC 6598): Tailscale and carrier-grade NAT"},
		{"100.100.100.200", "Alibaba Cloud ECS metadata service (in 100.64.0.0/10)"},
		{"64:ff9b::7f00:1", "NAT64 (RFC 6052) of 127.0.0.1"},
		{"64:ff9b::a9fe:a9fe", "NAT64 of 169.254.169.254, the cloud metadata address"},
		{"64:ff9b::ac11:1", "NAT64 of 172.17.0.1, the Docker bridge"},
		{"64:ff9b:1::c0a8:101", "local-use NAT64 64:ff9b:1::/48 (RFC 8215) of 192.168.1.1"},
		{"2002:7f00:1::1", "6to4 (RFC 3056) of 127.0.0.1"},
		{"2002:c0a8:101::1", "6to4 of 192.168.1.1"},
		{"::7f00:1", "IPv4-compatible ::127.0.0.1 (deprecated, RFC 4291 2.5.5.1)"},
		{"::a9fe:a9fe", "IPv4-compatible ::169.254.169.254"},
		{"fec0::1", "site-local fec0::/10 (deprecated, RFC 3879)"},
		{"0.1.2.3", "this network 0.0.0.0/8 (RFC 1122)"},
		{"192.0.0.10", "IETF protocol assignments 192.0.0.0/24 (RFC 6890)"},
		{"198.18.0.1", "benchmarking 198.18.0.0/15 (RFC 2544)"},
		{"240.0.0.1", "reserved 240.0.0.0/4"},
		{"255.255.255.255", "limited broadcast"},
	} {
		t.Run(c.addr, func(t *testing.T) {
			if err := blockedAddr(netip.MustParseAddr(c.addr)); err == nil {
				t.Errorf("blockedAddr(%s) = nil: the push client would connect to %s (%s)", c.addr, c.addr, c.why)
			}
		})
	}

	// The same through the real dialer, with the push service's name
	// resolving there: the connection would go ahead.
	for _, a := range []string{"100.100.100.200", "64:ff9b::a9fe:a9fe"} {
		ip := netip.MustParseAddr(a)
		qtype := uint16(1)
		if ip.Is6() {
			qtype = 28
		}
		for _, m := range machines {
			dns := &fakeDNS{answers: map[uint16][]netip.Addr{qtype: {ip}}}
			passed, err := dialThroughFakeDNS(t, "fcm.googleapis.com", dns, m.ipv6)
			if len(passed) > 0 {
				t.Errorf("%s, fcm.googleapis.com resolving to %s: the dialer's check let %v through (dial error: %v)", m.name, a, passed, err)
			}
		}
	}
}

// TestSEC1_SSRF2_AllowListEmptyLabel
//
// Finding SSRF2 (informational). knownPushHost means to refuse an empty
// label before a wildcard suffix (its ".." test), but the test runs on what
// is left after the suffix is cut, so "a..push.apple.com" ("a." + the
// suffix ".push.apple.com") passes. Not exploitable: Go's resolver (release
// builds are CGO_ENABLED=0) refuses a name with an empty label without
// sending a query, so the delivery fails as a network error. Passing means
// the allow-list refuses it, as it says it does.
func TestSEC1_SSRF2_AllowListEmptyLabel(t *testing.T) {
	for _, ep := range []string{"https://a..push.apple.com/x", "https://x..notify.windows.com/x"} {
		if _, err := CheckEndpoint(ep); err == nil {
			t.Errorf("CheckEndpoint(%q) accepted a host with an empty label", ep)
		}
	}
}

// TestSEC1_SSRF0_DialCheckHolds is coverage, not a finding: what the push
// client does refuse, proven against the real code. It passes today.
//
//   - The endpoint allow-list refuses every address and odd spelling of
//     one, every other host, port, scheme and user info.
//   - The dial check refuses loopback, metadata, Docker, LAN and the IPv6
//     forms of them, and it runs on the address being connected to, after
//     DNS: a push service's name that resolves to loopback (or rebinds to
//     it between two lookups) is refused at connect time, before a socket
//     is opened, so with the check's own error on a machine without IPv6
//     too (RC1, 1.3; no real socket: the dialer's connect seam).
//   - The client follows no redirect and ignores HTTP(S)_PROXY.
func TestSEC1_SSRF0_DialCheckHolds(t *testing.T) {
	for _, ep := range []string{
		"https://127.0.0.1/x", "https://127.1/x", "https://0x7f.1/x", "https://0177.0.0.1/x", "https://2130706433/x",
		"https://0.0.0.0/x", "https://[::1]/x", "https://[::ffff:127.0.0.1]/x", "https://[fe80::1%25en0]/x",
		"https://169.254.169.254/latest/meta-data/", "https://metadata.google.internal/x", "https://localhost/x",
		"https://fcm.googleapis.com./x", "https://fcm.googleapis.com.evil.example/x", "https://evil.example/fcm.googleapis.com",
		"https://evil.example#@fcm.googleapis.com", "https://fcm.googleapis.com@evil.example/x",
		"https://evil.example\\@fcm.googleapis.com/x", "https://fcm.googleapis.com:8443/x", "https://fcm.googleapis.com:0443/x",
		"http://fcm.googleapis.com/x", "HTTPS://user:pw@fcm.googleapis.com/x", "https://push.apple.com/x",
		"https://.push.apple.com/x", "https://x.push.apple.com.evil.example/x",
		"https://x.notify.windows.com./x", "https://fcm%2egoogleapis.com/x", "https://fcm.googleapis.com%00.evil/x",
		"//fcm.googleapis.com/x", "https:fcm.googleapis.com/x", "https://[64:ff9b::7f00:1]/x",
	} {
		if _, err := CheckEndpoint(ep); err == nil {
			t.Errorf("CheckEndpoint(%q) accepted", ep)
		}
	}
	for _, ep := range []string{"https://FCM.GoogleAPIs.com/fcm/send/x", "https://fcm.googleapis.com:443/x", "https://web.push.apple.com/x"} {
		u, err := CheckEndpoint(ep)
		if err != nil {
			t.Errorf("CheckEndpoint(%q): %v", ep, err)
			continue
		}
		// What is dialled is what was checked: the URL sent is re-serialised.
		if h := strings.ToLower(u.Hostname()); !knownPushHost(h) {
			t.Errorf("%q dials %q", ep, h)
		}
	}

	for _, a := range []string{
		"127.0.0.1", "127.255.255.254", "::1", "::ffff:127.0.0.1", "::ffff:169.254.169.254", "169.254.169.254",
		"172.17.0.1", "172.31.255.255", "10.0.0.1", "192.168.1.1", "fe80::1", "fc00::1", "fd00:ec2::254",
		"0.0.0.0", "::", "224.0.0.1", "ff02::1",
	} {
		if err := blockedAddr(netip.MustParseAddr(a)); err == nil {
			t.Errorf("blockedAddr(%s) = nil", a)
		}
	}

	// DNS that says loopback, IPv4-mapped loopback, or the metadata address,
	// for a push service's own name: refused by the address check, with
	// its own words, before any socket is opened, on a machine with IPv6
	// and on one without it (RC1, 1.3: there ::1 used to fail first, with
	// "address family not supported").
	for _, m := range machines {
		for _, c := range []struct {
			qtype uint16
			ip    string
		}{{1, "127.0.0.1"}, {28, "::1"}, {28, "::ffff:127.0.0.1"}, {1, "169.254.169.254"}, {1, "172.17.0.1"}} {
			dns := &fakeDNS{answers: map[uint16][]netip.Addr{c.qtype: {netip.MustParseAddr(c.ip)}}}
			passed, err := dialThroughFakeDNS(t, "fcm.googleapis.com", dns, m.ipv6)
			if len(passed) > 0 || !refusedByTheCheck(err, netip.MustParseAddr(c.ip)) {
				t.Errorf("%s, fcm.googleapis.com -> %s: sockets for %v, err %v", m.name, c.ip, passed, err)
			}
		}
		// Rebinding: a public answer first (stopped before connecting), then
		// loopback with TTL 0. The second dial is checked again, on its own
		// answer.
		dns := &fakeDNS{answers: map[uint16][]netip.Addr{1: {netip.MustParseAddr("93.184.215.14")}}}
		if passed, _ := dialThroughFakeDNS(t, "fcm.googleapis.com", dns, m.ipv6); len(passed) != 1 {
			t.Fatalf("%s, public answer: passed %v", m.name, passed)
		}
		dns.mu.Lock()
		dns.answers[1] = []netip.Addr{netip.MustParseAddr("127.0.0.1")}
		dns.mu.Unlock()
		if passed, err := dialThroughFakeDNS(t, "fcm.googleapis.com", dns, m.ipv6); len(passed) != 0 || !refusedByTheCheck(err, netip.MustParseAddr("127.0.0.1")) {
			t.Errorf("%s, rebound to loopback: passed %v, err %v", m.name, passed, err)
		}
	}

	// No redirect is followed, and HTTP(S)_PROXY is not used.
	var second, proxied atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { second.Add(1) }))
	defer target.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxied.Add(1) }))
	defer proxy.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/next", http.StatusTemporaryRedirect)
	}))
	defer redirector.Close()
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	client := newClient(func(netip.Addr) error { return nil }) // loopback allowed here, for the local servers
	res, err := client.Post(redirector.URL+"/push", "application/octet-stream", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTemporaryRedirect || second.Load() != 0 || proxied.Load() != 0 {
		t.Errorf("status %d, redirect target hit %d, proxy hit %d", res.StatusCode, second.Load(), proxied.Load())
	}
}
