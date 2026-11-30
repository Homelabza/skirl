// SPDX-License-Identifier: AGPL-3.0-only

//go:build !e2epush

package server

import "time"

// sessionClock is the clock sessions are timed by: the real one. The
// end-to-end build (clock_e2e.go) can move it forward, so a browser test
// sees a lock without waiting for it.
func sessionClock() func() time.Time { return time.Now }
