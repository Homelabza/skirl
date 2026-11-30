// SPDX-License-Identifier: AGPL-3.0-only

//go:build !e2epush

package push

import "testing"

// The release build reads no environment variable that relaxes the
// endpoint checks: only a -tags e2epush build has that.
func TestReleaseBuildIgnoresTheE2EHost(t *testing.T) {
	t.Setenv("SKIRL_E2E_PUSH_HOST", "127.0.0.1:9")
	if buildUnsafe() != nil {
		t.Fatal("the release build relaxed the endpoint checks")
	}
	s := New(Config{})
	if err := s.CheckEndpoint("http://127.0.0.1:9/push/x"); err == nil {
		t.Fatal("loopback endpoint accepted")
	}
}
