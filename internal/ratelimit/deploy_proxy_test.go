// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// SEC1 DEPLOY2 (= AUTH2, INPUT2; docs/specs/SEC2.md). Attacker 6 (a LAN
// host or another container on the Docker network Skirl shares with its
// proxy). Before 1.0.0-test.12 the default trusted list was every private
// range, so any client whose own address is private was a trusted proxy
// and picked its own client address with X-Forwarded-For: the per-address
// sign-in limits then never bit, and it could lock another address out.
// Passing means: with the default list, and with the list the setup
// wizard's "Trust this proxy" records for the proxy it saw, a host that is
// not the proxy cannot choose the address its requests are counted against.
func TestSEC1_DEPLOY2_PrivateNeighbourChoosesItsAddress(t *testing.T) {
	const proxy = "172.18.0.2"
	lists := map[string][]netip.Prefix{
		"the default":                       DefaultTrusted(),
		"the proxy the wizard saw":          append(DefaultTrusted(), netip.MustParsePrefix(proxy+"/32")),
		"a LAN proxy the wizard saw":        append(DefaultTrusted(), netip.MustParsePrefix("192.168.1.2/32")),
		"the proxy's network, in a LAN /24": append(DefaultTrusted(), netip.MustParsePrefix("192.168.1.0/24")),
	}
	for name, list := range lists {
		p := Proxy{Enabled: true, Trusted: list}
		for _, remote := range []string{"192.168.1.50:51000", "172.18.0.6:51000", "10.0.0.23:51000", "[fd00::23]:51000"} {
			if name == "the proxy's network, in a LAN /24" && remote == "192.168.1.50:51000" {
				continue // on the network the admin chose to trust: the wizard says so (TrustProxy.tsx)
			}
			r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
			r.RemoteAddr = remote
			r.Header.Set("X-Forwarded-For", "198.51.100.99")
			if got := ClientAddr(r, p); got == netip.MustParseAddr("198.51.100.99") {
				t.Errorf("%s: a client at %s (not the proxy) is counted as %s, the address it wrote", name, remote, got)
			}
		}
	}
	// The proxy itself is believed, and a visitor through it who wrote a
	// header of its own is counted by its own address, the one the proxy
	// appended (nginx's $proxy_add_x_forwarded_for).
	p := Proxy{Enabled: true, Trusted: lists["the proxy the wizard saw"]}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	r.RemoteAddr = proxy + ":40000"
	r.Header.Set("X-Forwarded-For", "198.51.100.99, 192.168.1.50")
	if got := ClientAddr(r, p); got != netip.MustParseAddr("192.168.1.50") {
		t.Errorf("a LAN visitor through the proxy is counted as %s, want its own 192.168.1.50", got)
	}
}

// The default list is this machine only; the old one, kept by installs set
// up before 1.0.0-test.12, is what Diagnostics warns about.
func TestDefaultTrustedIsThisMachine(t *testing.T) {
	want := []string{"127.0.0.0/8", "::1/128"}
	got := DefaultTrusted()
	if len(got) != len(want) {
		t.Fatalf("DefaultTrusted() = %v", got)
	}
	for i := range want {
		if got[i].String() != want[i] {
			t.Fatalf("DefaultTrusted() = %v, want %v", got, want)
		}
	}
	for _, c := range []struct {
		list string
		want bool
	}{
		{"127.0.0.0/8,::1", false},
		{"127.0.0.0/8,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7", true},
		{"10.0.0.0/8,172.16.0.0/12,192.168.0.0/16", true},
		{"0.0.0.0/0", true},
		{"10.0.0.0/8,172.16.0.0/12", false},
		{"172.16.0.0/12", false},
		{"172.18.0.0/16,192.168.1.2", false},
		{"10.0.0.0/8,172.16.0.0/16,192.168.0.0/16", false}, // a part of 172.16/12 only
	} {
		list, err := ParsePrefixes(c.list)
		if err != nil {
			t.Fatal(err)
		}
		if got := CoversPrivateNetworks(list); got != c.want {
			t.Errorf("CoversPrivateNetworks(%s) = %v", c.list, got)
		}
	}
	if !CoversPrivateNetworks(PrivateRanges()) {
		t.Error("the old default does not count as covering every private network")
	}
}
