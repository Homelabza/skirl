// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	webpush "github.com/ergochat/webpush-go/v2"
)

// A push subscription's endpoint is a URL the server will POST to, chosen
// by a client: it is untrusted input (docs/specs/M4.md, section 3).

// pushHosts are the push services' hosts; pushSuffixes their subdomains.
var (
	pushHosts    = []string{"fcm.googleapis.com", "android.googleapis.com", "updates.push.services.mozilla.com"}
	pushSuffixes = []string{".notify.windows.com", ".push.apple.com"}
)

// sendTimeout bounds one request to a push service, connection included.
const sendTimeout = 10 * time.Second

// maxEndpoint bounds what is stored.
const maxEndpoint = 2048

// EndpointError explains why an endpoint is refused, in words for the user.
type EndpointError struct{ Reason string }

func (e *EndpointError) Error() string { return e.Reason }

// ErrKeys: the subscription's keys are not a P-256 point and a 16-byte secret.
var ErrKeys = errors.New("push keys invalid: p256dh must be a 65-byte uncompressed P-256 point and auth 16 bytes, base64url")

// CheckEndpoint accepts an HTTPS URL on a known push service's host and
// default port, without user info.
func CheckEndpoint(raw string) (*url.URL, error) {
	if len(raw) > maxEndpoint {
		return nil, &EndpointError{"push endpoint too long"}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, &EndpointError{"push endpoint is not a URL"}
	}
	switch {
	case u.Scheme != "https":
		return nil, &EndpointError{fmt.Sprintf("push endpoint must use https, not %q", u.Scheme)}
	case u.User != nil:
		return nil, &EndpointError{"push endpoint must not carry a user name or password"}
	case u.Port() != "" && u.Port() != "443":
		return nil, &EndpointError{fmt.Sprintf("push endpoint must use the default port, not %s", u.Port())}
	}
	host := strings.ToLower(u.Hostname())
	if !knownPushHost(host) {
		return nil, &EndpointError{fmt.Sprintf("push endpoint host %q is not a known push service", host)}
	}
	return u, nil
}

func knownPushHost(host string) bool {
	if !hostLabels(host) {
		return false
	}
	for _, h := range pushHosts {
		if host == h {
			return true
		}
	}
	for _, s := range pushSuffixes {
		// A label is needed before the suffix ("push.apple.com" itself is
		// not one); hostLabels has refused empty ones.
		if strings.HasSuffix(host, s) && len(host) > len(s) {
			return true
		}
	}
	return false
}

// hostLabels reports whether host is a DNS name of letters, digits and
// hyphens: at most 253 bytes, every label 1 to 63 of them, none starting or
// ending with a hyphen (RFC 1123, section 2.1, and RFC 952's rules it keeps;
// RFC 1035, section 2.3.4, for the lengths). An empty label ("a..b", ".a",
// a final dot) is refused (SEC1 SSRF2), as is anything else in a name,
// which no push service's host has.
func hostLabels(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	return true
}

// CheckKeys decodes a subscription's keys: p256dh a 65-byte uncompressed
// P-256 point, auth 16 bytes.
func CheckKeys(p256dh, auth string) (webpush.Keys, error) {
	var k webpush.Keys
	pb, err := decodeKey(p256dh)
	if err != nil || len(pb) != 65 || pb[0] != 4 {
		return k, ErrKeys
	}
	if k.P256dh, err = ecdh.P256().NewPublicKey(pb); err != nil {
		return k, ErrKeys
	}
	ab, err := decodeKey(auth)
	if err != nil || len(ab) != 16 {
		return k, ErrKeys
	}
	copy(k.Auth[:], ab)
	return k, nil
}

// decodeKey reads base64url (what browsers send), padded or not; standard
// base64 too, as the push library does.
func decodeKey(s string) ([]byte, error) {
	s = strings.TrimRight(s, "=")
	if strings.ContainsAny(s, "+/") {
		return base64.RawStdEncoding.DecodeString(s)
	}
	return base64.RawURLEncoding.DecodeString(s)
}

// blockedAddr refuses every address but a globally reachable unicast one
// (SEC1 SSRF1): a push service is on the public internet, so nothing else is
// ever dialled. Refused are
//   - multicast, and in IPv6 everything outside global unicast 2000::/3
//     (IANA, IPv6 Address Space: loopback, unspecified, IPv4-compatible
//     ::a.b.c.d, site-local fec0::/10, unique-local, link-local, discard
//     and the rest);
//   - every block of IANA's special-purpose registries (specialV4 and
//     specialV6), the few the registries call globally reachable included:
//     those are protocol anycast services (PCP, TURN, AS112, AMT), never a
//     push service;
//   - an IPv4 address that is IPv4-mapped (::ffff:a.b.c.d), NAT64
//     (64:ff9b::/96, RFC 6052, and 64:ff9b:1::/96 of the local-use block,
//     RFC 8215) or 6to4 (2002::/16, RFC 3056) is judged by that IPv4
//     address, so a DNS64 network's answers for a push service still work
//     while one that hides 127.0.0.1 or 169.254.169.254 inside is refused.
//     The rest of 64:ff9b:1::/48 is refused: where its IPv4 address sits
//     depends on how the network set it up.
func blockedAddr(ip netip.Addr) error {
	if !globalUnicast(ip.WithZone("")) {
		return fmt.Errorf("refusing to connect to %s: not a public address", ip)
	}
	return nil
}

func globalUnicast(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Is4() {
		if ip.IsMulticast() {
			return false
		}
		for _, p := range specialV4 {
			if p.Contains(ip) {
				return false
			}
		}
		return true
	}
	if !ip.Is6() {
		return false
	}
	b := ip.As16()
	switch {
	case nat64.Contains(ip), nat64Local96.Contains(ip):
		return globalUnicast(netip.AddrFrom4([4]byte(b[12:16])))
	case sixToFour.Contains(ip):
		return globalUnicast(netip.AddrFrom4([4]byte(b[2:6])))
	case !globalV6.Contains(ip):
		return false
	}
	for _, p := range specialV6 {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var (
	// IANA IPv4 Special-Purpose Address Registry, as last updated
	// 2025-10-09: https://www.iana.org/assignments/iana-ipv4-special-registry/
	// (RFC 6890). Every block, whatever its "Globally Reachable" column
	// says. 224.0.0.0/4, multicast (IANA IPv4 Multicast Address Space
	// Registry), is refused by IsMulticast.
	specialV4 = prefixes(
		"0.0.0.0/8",          // "this network", RFC 791 and RFC 1122
		"10.0.0.0/8",         // private use, RFC 1918
		"100.64.0.0/10",      // shared address space (carrier-grade NAT, Tailscale), RFC 6598
		"127.0.0.0/8",        // loopback, RFC 1122
		"169.254.0.0/16",     // link local (cloud metadata), RFC 3927
		"172.16.0.0/12",      // private use, RFC 1918
		"192.0.0.0/24",       // IETF protocol assignments (PCP and TURN anycast, NAT64 discovery, ...), RFC 6890
		"192.0.2.0/24",       // documentation, RFC 5737
		"192.31.196.0/24",    // AS112-v4, RFC 7535
		"192.52.193.0/24",    // AMT, RFC 7450
		"192.88.99.0/24",     // deprecated 6to4 relay anycast and the 6a44 relay, RFC 7526 and RFC 6751
		"192.168.0.0/16",     // private use, RFC 1918
		"192.175.48.0/24",    // direct delegation AS112 service, RFC 7534
		"198.18.0.0/15",      // benchmarking, RFC 2544
		"198.51.100.0/24",    // documentation, RFC 5737
		"203.0.113.0/24",     // documentation, RFC 5737
		"240.0.0.0/4",        // reserved, RFC 1112
		"255.255.255.255/32", // limited broadcast, RFC 919 and RFC 8190
	)
	// IANA IPv6 Special-Purpose Address Registry, as last updated
	// 2025-10-09: https://www.iana.org/assignments/iana-ipv6-special-registry/
	// (RFC 6890): the blocks inside global unicast 2000::/3. Those outside it
	// (::1, ::, ::ffff:0:0/96, 64:ff9b::/96, 64:ff9b:1::/48, 100::/64,
	// 100:0:0:1::/64, 5f00::/16, fc00::/7, fe80::/10) are refused by
	// globalV6, the ones that carry an IPv4 address judged by it.
	specialV6 = prefixes(
		"2001::/23",         // IETF protocol assignments: Teredo 2001::/32, benchmarking, ORCHID, PCP/TURN/AMT/AS112 anycast, ..., RFC 2928
		"2001:db8::/32",     // documentation, RFC 3849
		"2620:4f:8000::/48", // direct delegation AS112 service, RFC 7534
		"3fff::/20",         // documentation, RFC 9637
	)
	// Global unicast: IANA, Internet Protocol Version 6 Address Space,
	// https://www.iana.org/assignments/ipv6-address-space/ (RFC 4291,
	// section 2.4).
	globalV6     = netip.MustParsePrefix("2000::/3")
	nat64        = netip.MustParsePrefix("64:ff9b::/96")   // RFC 6052, section 2.1
	nat64Local96 = netip.MustParsePrefix("64:ff9b:1::/96") // RFC 8215, the /96 at the start of 64:ff9b:1::/48
	sixToFour    = netip.MustParsePrefix("2002::/16")      // RFC 3056, section 2
)

func prefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// newClient is the HTTP client for push services: it checks every address
// it dials (after DNS, so a name that resolves to a private address is
// caught too, and before any socket is opened: dial.go), follows no
// redirect, uses no proxy, and gives up after sendTimeout.
func newClient(checkAddr func(netip.Addr) error) *http.Client {
	dialer := newDialer(checkAddr)
	return &http.Client{
		Timeout: sendTimeout,
		Transport: &http.Transport{
			Proxy:               nil,
			DialContext:         dialer.DialContext,
			ForceAttemptHTTP2:   true,
			TLSHandshakeTimeout: sendTimeout,
			MaxIdleConnsPerHost: 4,
			IdleConnTimeout:     90 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
