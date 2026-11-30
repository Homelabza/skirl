// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"net/netip"
	"strings"

	"github.com/homelabza/skirl/internal/ratelimit"
)

// ProxyTrust is the proxy setting as the trusted-proxies check reads it.
type ProxyTrust struct {
	Enabled bool
	Trusted []netip.Prefix
	// LockedBy is where the trusted list was fixed when Skirl was started
	// ("--trusted-proxies", "SKIRL_TRUSTED_PROXIES"); "" when the app may
	// change it.
	LockedBy string
}

// trustedProxies warns while proxy mode trusts every private network
// (docs/specs/SEC2.md, AUTH2): the default before 1.0.0-test.12, which an
// install set up before then keeps (store migration 0025). Then anything
// on the LAN or the proxy's Docker network can claim any visitor's
// address. Diagnostics offers the proxy it sees instead.
func (r *Runner) trustedProxies(context.Context) Check {
	c := Check{ID: "trusted-proxies"}
	if r.cfg.Proxy == nil {
		c.Status, c.Found = Skipped, "The proxy settings are not known here."
		return c
	}
	p := r.cfg.Proxy()
	list := formatList(p.Trusted)
	switch {
	case !p.Enabled:
		c.Status, c.Found = Pass, "Proxy mode is off: every visitor counts by the address it connects from."
	case !ratelimit.CoversPrivateNetworks(p.Trusted):
		c.Status, c.Found = Pass, "Only these proxies are trusted: "+list+"."
	default:
		c.Status, c.Found = Warn, "Every private network is a trusted proxy: "+list+"."
		c.Means = "Any machine on your network, or any container on the proxy's Docker network, can claim to be any visitor: it can try passwords without limit and lock anyone out of signing in."
		if p.LockedBy != "" {
			c.Fix = "Set " + p.LockedBy + " to your proxy's address alone, then start Skirl again. Opened through the proxy, this page shows the address it comes from."
		} else {
			c.Fix = "Trust only your proxy: open this page through it and choose Trust only this proxy, or leave only its address under Trusted proxy addresses."
		}
	}
	return c
}

// formatList writes a trusted list as the settings show it: a bare address
// for a single host.
func formatList(list []netip.Prefix) string {
	if len(list) == 0 {
		return "none"
	}
	parts := make([]string, len(list))
	for i, p := range list {
		if p.IsSingleIP() {
			parts[i] = p.Addr().String()
		} else {
			parts[i] = p.String()
		}
	}
	return strings.Join(parts, ", ")
}
