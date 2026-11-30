// SPDX-License-Identifier: AGPL-3.0-only

//go:build e2epush

package push

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"slices"
)

// The browser tests hold this build to the tests' guard (offline.go):
// SKIRL_TEST_OFFLINE names the file every attempt to contact anything
// outside this machine is written to, and the attempt fails.
func init() {
	if p := os.Getenv("SKIRL_TEST_OFFLINE"); p != "" {
		guard.mu.Lock()
		guard.on, guard.path = true, p
		guard.mu.Unlock()
	}
}

// buildUnsafe, in a binary built with -tags e2epush for the browser tests
// only, lets pushes go to the fake push service at SKIRL_E2E_PUSH_HOST
// (host:port on loopback) besides the real push services, and makes it
// the stand-in for each push service Diagnostics tries (ReachHosts), so
// the reach check contacts nothing outside: it passes while the fake
// listens, and fails when the test has stopped it. Release builds do not
// have this file.
func buildUnsafe() *Unsafe {
	host := os.Getenv("SKIRL_E2E_PUSH_HOST")
	if host == "" {
		return nil
	}
	return &Unsafe{
		ReachAt: func(h string) string {
			if slices.Contains(ReachHosts, h) {
				return host
			}
			return ""
		},
		CheckEndpoint: func(u *url.URL) error {
			if u.Host == host && u.Scheme == "http" {
				return nil
			}
			_, err := CheckEndpoint(u.String())
			return err
		},
		CheckAddr: func(ip netip.Addr) error {
			if ip.IsLoopback() {
				return nil
			}
			if err := blockedAddr(ip); err != nil {
				return fmt.Errorf("e2e build: %w", err)
			}
			return nil
		},
	}
}
