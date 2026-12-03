// SPDX-License-Identifier: AGPL-3.0-only

//go:build !e2epush

package server

import (
	"time"

	"github.com/homelabza/skirl/internal/push"
)

// sessionClock is the clock sessions are timed by: the real one. The
// end-to-end build (clock_e2e.go) can move it forward, so a browser test
// sees a lock without waiting for it.
func sessionClock() func() time.Time { return time.Now }

// messageClocks are the API's clock, which stamps messages, and the push
// service's: the real ones (nil is push's own real clock). The end-to-end
// build can move both forward, so a browser test sees a group's quiet time
// pass without waiting for it.
func messageClocks() (func() time.Time, push.Clock) { return time.Now, nil }
