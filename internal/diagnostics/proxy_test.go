// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"net/netip"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/ratelimit"
)

// AUTH2: Diagnostics warns while proxy mode trusts every private network,
// the default an install set up before 1.0.0-test.12 keeps, and says how to
// narrow it: in the app, or where the list was given at start.
func TestTrustedProxiesCheck(t *testing.T) {
	f := newFixture(t)
	r := f.runner()
	check := func() Check {
		t.Helper()
		run, err := r.Run(context.Background(), Asked)
		if err != nil {
			t.Fatal(err)
		}
		return byID(run)["trusted-proxies"]
	}
	f.proxy = ProxyTrust{Enabled: false, Trusted: ratelimit.PrivateRanges()}
	if c := check(); c.Status != Pass || !strings.Contains(c.Found, "Proxy mode is off") {
		t.Errorf("proxy mode off: %+v", c)
	}
	f.now = f.now.Add(10e9) // runs are limited to six a minute
	f.proxy = ProxyTrust{Enabled: true, Trusted: append(ratelimit.DefaultTrusted(), netip.MustParsePrefix("172.18.0.2/32"))}
	if c := check(); c.Status != Pass || c.Found != "Only these proxies are trusted: 127.0.0.0/8, ::1, 172.18.0.2." {
		t.Errorf("the proxy alone: %+v", c)
	}
	f.now = f.now.Add(10e9)
	f.proxy = ProxyTrust{Enabled: true, Trusted: ratelimit.PrivateRanges()}
	c := check()
	if c.Status != Warn || !strings.Contains(c.Found, "Every private network is a trusted proxy") ||
		!strings.Contains(c.Means, "lock anyone out") || !strings.Contains(c.Fix, "Trust only this proxy") {
		t.Errorf("every private network: %+v", c)
	}
	f.now = f.now.Add(10e9)
	f.proxy.LockedBy = "SKIRL_TRUSTED_PROXIES"
	if c := check(); c.Status != Warn || !strings.HasPrefix(c.Fix, "Set SKIRL_TRUSTED_PROXIES to your proxy's address alone") {
		t.Errorf("fixed at start: %+v", c)
	}
}
