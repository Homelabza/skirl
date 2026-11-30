// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"net/netip"
	"strings"
	"testing"
)

// SEC3's attempts to get round the SSRF1 fix: other spellings of the
// refused ranges, the IPv4 address inside the forms that carry one, the
// zone, and the dialer with several answers. And what must keep working: a
// push service's public addresses, also behind DNS64 (NAT64 with a public
// IPv4 address inside).
func TestSSRF1_AttemptsAroundTheAddressCheck(t *testing.T) {
	for _, c := range []struct{ addr, why string }{
		{"::ffff:100.64.0.1", "IPv4-mapped shared address space"},
		{"::ffff:192.0.0.10", "IPv4-mapped TURN anycast"},
		{"::ffff:0:a9fe:a9fe", "IPv4-translated (SIIT, RFC 2765) 169.254.169.254: outside 2000::/3"},
		{"64:ff9b::c000:20a", "NAT64 of a documentation address (192.0.2.10)"},
		{"64:ff9b::6440:1", "NAT64 of 100.64.0.1"},
		{"64:ff9b::e000:1", "NAT64 of multicast 224.0.0.1"},
		{"64:ff9b:1:ffff::a00:1", "local-use NAT64 outside its first /96: where the IPv4 sits is the network's choice"},
		{"64:ff9b:1:0:0:808:808:0", "local-use NAT64, a /64 layout that could carry 8.8.8.8 elsewhere"},
		{"2002:a9fe:a9fe::1", "6to4 of 169.254.169.254"},
		{"2002:6440:1::1", "6to4 of 100.64.0.1"},
		{"2002:e000:1::1", "6to4 of multicast"},
		{"2001:0:4136:e378:8000:63bf:3fff:fdd2", "Teredo (2001::/32): refused whatever it carries"},
		{"2001:2::1", "benchmarking 2001:2::/48"},
		{"2001:1::1", "PCP anycast: globally reachable, but never a push service"},
		{"192.0.0.9", "PCP anycast 192.0.0.9"},
		{"192.31.196.1", "AS112"},
		{"2001:db8::1", "documentation"},
		{"3fff::1", "documentation 3fff::/20 (RFC 9637)"},
		{"100::1", "discard-only 100::/64"},
		{"5f00::1", "SRv6 SIDs"},
		{"4000::1", "outside global unicast"},
		{"fe80::1%en0", "link-local with a zone"},
		{"ff0e::1", "global-scope multicast"},
		{"169.254.169.254", "metadata"},
	} {
		if err := blockedAddr(netip.MustParseAddr(c.addr)); err == nil || !strings.Contains(err.Error(), "not a public address") {
			t.Errorf("blockedAddr(%s) = %v (%s)", c.addr, err, c.why)
		}
	}
	for _, a := range []string{
		"142.250.180.10", "17.57.144.10", "::ffff:142.250.180.10", "2a00:1450:4001:80b::200a", "2620:149:a44::10",
		"64:ff9b::8efa:b40a", // NAT64 of 142.250.180.10: what DNS64 answers for fcm.googleapis.com
		"64:ff9b:1::8efa:b40a", "2002:8efa:b40a::1", "2001:4860:4860::8888", "1.1.1.1", "223.255.255.254",
	} {
		if err := blockedAddr(netip.MustParseAddr(a)); err != nil {
			t.Errorf("blockedAddr(%s) refused a public address: %v", a, err)
		}
	}
	// Through the dialer: of a public answer alongside refused ones, only
	// the public one is let through; one hidden in 6to4 or IPv4-mapped form
	// is refused.
	for _, m := range machines {
		dns := &fakeDNS{answers: map[uint16][]netip.Addr{
			1:  {netip.MustParseAddr("100.100.100.200"), netip.MustParseAddr("142.250.180.10")},
			28: {netip.MustParseAddr("2002:a9fe:a9fe::1"), netip.MustParseAddr("::ffff:127.0.0.1")},
		}}
		passed, _ := dialThroughFakeDNS(t, "fcm.googleapis.com", dns, m.ipv6)
		if len(passed) != 1 || passed[0] != netip.MustParseAddr("142.250.180.10") {
			t.Errorf("%s, mixed answers: the check let %v through, want only 142.250.180.10", m.name, passed)
		}
	}
}

// SEC3's attempts to get round the SSRF2 fix: an empty label spelled
// another way, and names no push service has.
func TestSSRF2_AttemptsAroundTheLabelCheck(t *testing.T) {
	for _, ep := range []string{
		"https://a%2e.push.apple.com/x", "https://a.%2epush.apple.com/x", "https://.web.push.apple.com/x",
		"https://web.push.apple.com../x", "https://-a.push.apple.com/x", "https://a-.push.apple.com/x",
		"https://a_b.push.apple.com/x", "https://xn--80aа.push.apple.com/x", "https://а.push.apple.com/x",
		"https://a.push.apple.com%00/x", "https://" + strings.Repeat("a", 64) + ".push.apple.com/x",
		"https://" + strings.Repeat("a.", 120) + "push.apple.com/x", "https://a b.push.apple.com/x",
	} {
		if _, err := CheckEndpoint(ep); err == nil {
			t.Errorf("CheckEndpoint(%q) accepted", ep)
		}
	}
	for _, ep := range []string{
		"https://web.push.apple.com/x", "https://wns2-par02p.notify.windows.com/w/?token=abc",
		"https://xn--80a.push.apple.com/x", "https://" + strings.Repeat("a", 63) + ".push.apple.com/x",
	} {
		if _, err := CheckEndpoint(ep); err != nil {
			t.Errorf("CheckEndpoint(%q) refused: %v", ep, err)
		}
	}
}
