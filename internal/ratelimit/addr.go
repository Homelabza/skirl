// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Proxy says whether to trust X-Forwarded-For, and from whom.
type Proxy struct {
	Enabled bool // --behind-proxy
	Trusted []netip.Prefix
}

// DefaultTrusted is the trusted list unless set: this machine (loopback)
// only. A proxy elsewhere is trusted by its own address, which the setup
// wizard's "Trust this proxy" records (docs/specs/SEC2.md, AUTH2): trusting
// every private network let any machine on the LAN or the proxy's Docker
// network choose the address it is counted as.
func DefaultTrusted() []netip.Prefix {
	return mustPrefixes("127.0.0.0/8", "::1/128")
}

// PrivateRanges is loopback and the private networks: the default trusted
// list before 1.0.0-test.12, which an install set up before then keeps
// (store migration 0025), and what counts as a private address.
func PrivateRanges() []netip.Prefix {
	return mustPrefixes("127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7")
}

// CoversPrivateNetworks reports whether list trusts every private IPv4
// network (10/8, 172.16/12 and 192.168/16): the old default, or wider.
// Diagnostics warns about such a list.
func CoversPrivateNetworks(list []netip.Prefix) bool {
	for _, r := range mustPrefixes("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16") {
		covered := false
		for _, p := range list {
			if p.Bits() <= r.Bits() && p.Contains(r.Addr()) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

func mustPrefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// ParsePrefixes reads a comma-separated list of addresses and CIDRs. A bare
// address means just that address.
func ParsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if p, err := netip.ParsePrefix(f); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, fmt.Errorf("%q is neither an address nor a CIDR", f)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

func (p Proxy) trusted(a netip.Addr) bool {
	a = a.Unmap()
	for _, t := range p.Trusted {
		if t.Contains(a) {
			return true
		}
	}
	return false
}

// ClientAddr returns the address a request comes from. Without the proxy
// flag it is RemoteAddr. With it, the hops are the X-Forwarded-For entries
// followed by RemoteAddr itself; walking from the right, the first hop that
// is not a trusted proxy is the client. So X-Forwarded-For counts only when
// the connection comes from a trusted proxy, and a client cannot hide behind
// an address it writes into the header. If every hop is trusted, the
// left-most one is the client.
func ClientAddr(r *http.Request, p Proxy) netip.Addr {
	remote := remoteAddr(r)
	if !p.Enabled || !remote.IsValid() || !p.trusted(remote) {
		return remote
	}
	var hops []netip.Addr
	for _, h := range r.Header.Values("X-Forwarded-For") {
		for _, f := range strings.Split(h, ",") {
			if a, ok := parseHop(f); ok {
				hops = append(hops, a)
			}
		}
	}
	if len(hops) == 0 {
		return remote
	}
	for i := len(hops) - 1; i >= 0; i-- {
		if !p.trusted(hops[i]) {
			return hops[i]
		}
	}
	return hops[0]
}

// ForwardedHTTPS reports whether a trusted proxy says the client used
// HTTPS: --behind-proxy is on, the connection comes from a trusted proxy,
// and the last X-Forwarded-Proto value (the one the nearest proxy set) is
// https, or wss (Traefik's value for a WebSocket upgrade over TLS).
// Anything else is the connection's own scheme.
func (p Proxy) ForwardedHTTPS(r *http.Request) bool {
	if !p.Enabled {
		return false
	}
	if remote := remoteAddr(r); !remote.IsValid() || !p.trusted(remote) {
		return false
	}
	values := r.Header.Values("X-Forwarded-Proto")
	if len(values) == 0 {
		return false
	}
	parts := strings.Split(values[len(values)-1], ",")
	proto := strings.TrimSpace(parts[len(parts)-1])
	return strings.EqualFold(proto, "https") || strings.EqualFold(proto, "wss")
}

// ForwardedHost is the host the client asked for: the last
// X-Forwarded-Host value when a trusted proxy sent one (as for
// ForwardedHTTPS), else the request's Host.
func (p Proxy) ForwardedHost(r *http.Request) string {
	if p.Enabled {
		if remote := remoteAddr(r); remote.IsValid() && p.trusted(remote) {
			if values := r.Header.Values("X-Forwarded-Host"); len(values) > 0 {
				parts := strings.Split(values[len(values)-1], ",")
				if h := strings.TrimSpace(parts[len(parts)-1]); h != "" {
					return h
				}
			}
		}
	}
	return r.Host
}

func remoteAddr(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

// parseHop reads one X-Forwarded-For entry: an address, optionally with a
// port, IPv6 in brackets or not.
func parseHop(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap(), true
	}
	s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}
