// SPDX-License-Identifier: AGPL-3.0-only

//go:build !e2epush

package server

import "testing"

// The release build reads neither of the end-to-end clocks' variables:
// only a -tags e2epush build can move a session's, a message's or the push
// service's time (clock_e2e.go).
func TestReleaseBuildIgnoresTheE2EClocks(t *testing.T) {
	f := offsetFile(t, 960)
	t.Setenv("SKIRL_E2E_CLOCK", f)
	t.Setenv("SKIRL_E2E_MESSAGE_CLOCK", f)
	now, pushClock := messageClocks()
	if pushClock != nil {
		t.Fatal("the release build gave the push service a clock of its own")
	}
	near(t, "the API's clock", now(), 0)
	near(t, "the sessions' clock", sessionClock()(), 0)
	near(t, "a message's time", publishedAt(t, newTestServer(t, t.TempDir())), 0)
}
