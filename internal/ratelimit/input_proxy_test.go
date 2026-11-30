// SPDX-License-Identifier: AGPL-3.0-only

package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// INPUT2 (attackers 6, and 1/2 on a proxied public server; = AUTH2,
// DEPLOY2): with --behind-proxy, a connection that arrives from a trusted
// address may set X-Forwarded-For to any value, and ClientAddr believes the
// right-most untrusted entry. Because every per-visitor limit (requests,
// subscriptions, topic creation) and the attachment quota are keyed on that
// address, a peer that can rotate the header is a fresh visitor on every
// request. Before 1.0.0-test.12 every private address was trusted by
// default, so any LAN host or container could do it (the review proved it
// live: 50 held SSE streams against a cap of 30).
//
// SEC1's version of this test sent from a loopback peer. Loopback stays
// trusted by design: it is the reverse proxy on the same machine (the
// shipped nginx, Caddy and systemd setups), and whatever runs on Skirl's
// own machine, or in its own container, is already past every network
// limit. So this version is the attacker the finding names, a LAN or
// Docker neighbour that connects to Skirl's port itself, against the
// default list and against the list "Trust this proxy" records for the
// real proxy. It is at least as strong: the cap must hold for every such
// peer, and the header must not even be believed.
//
// Passing means a single network peer that is not the proxy cannot mint
// distinct rate-limit identities by varying a header it fully controls.
func TestSEC1_INPUT2_ForwardedForRotationMintsVisitors(t *testing.T) {
	lists := map[string][]netip.Prefix{
		"the default":              DefaultTrusted(),
		"the proxy the wizard saw": append(DefaultTrusted(), netip.MustParsePrefix("172.18.0.2/32")),
	}
	for name, list := range lists {
		proxy := Proxy{Enabled: true, Trusted: list}
		for _, peer := range []string{"192.168.1.50:50000", "172.18.0.6:50000", "10.0.0.23:50000", "[fd00::23]:50000"} {
			req := func(xff string) *http.Request {
				r := httptest.NewRequest(http.MethodPost, "/pub", nil)
				r.RemoteAddr = peer
				r.Header.Set("X-Forwarded-For", xff)
				return r
			}
			// The forged header is not believed at all.
			if a := ClientAddr(req("198.51.100.1"), proxy); a == netip.MustParseAddr("198.51.100.1") {
				t.Errorf("%s: a peer at %s chose its address with X-Forwarded-For", name, peer)
			}
			// A limiter with a tiny anonymous subscription cap: rotating the
			// header must not get round it.
			cfg := DefaultConfig()
			cfg.Anonymous.Subscriptions = 2
			l := New(cfg, nil)
			const forged = 20
			opened := 0
			for i := range forged {
				addr := ClientAddr(req(netip.AddrFrom4([4]byte{198, 51, 100, byte(i)}).String()), proxy)
				if _, ok := l.AcquireSubscription(Visitor{Addr: addr}); ok {
					opened++
				}
			}
			if opened > cfg.Anonymous.Subscriptions {
				t.Errorf("%s: one peer at %s opened %d streams against a cap of %d, by rotating X-Forwarded-For",
					name, peer, opened, cfg.Anonymous.Subscriptions)
			}
		}
	}
}
