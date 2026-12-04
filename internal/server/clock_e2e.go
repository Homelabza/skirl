// SPDX-License-Identifier: AGPL-3.0-only

//go:build e2epush

package server

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/homelabza/skirl/internal/push"
)

// The end-to-end build's clocks (./skirl-e2e, -tags e2epush; release
// builds have clock.go instead and cannot do this). Each is moved by a file
// of its own, named by an environment variable and holding whole seconds
// that are added to the real time; the file is read again at most every
// 100 ms. Neither moves the rate limiter, the change events' windows or
// the pruner, which keep the real clock, and with neither variable set
// both are the real clock, as in a release build.

// sessionClock: when SKIRL_E2E_CLOCK names a file, its seconds are added
// to the time sessions are judged by, so web/e2e/sessions.spec.ts can make
// a session lock or end without waiting 15 minutes.
func sessionClock() func() time.Time { return fileClock(os.Getenv("SKIRL_E2E_CLOCK")) }

// messageClocks: when SKIRL_E2E_MESSAGE_CLOCK names a file, its seconds
// are added to the API's clock, which stamps every message (and judges a
// scheduled one due), and to the push service's, one offset for both, so
// web/e2e/groups.spec.ts can let a group's quiet time pass in a jump. The
// push service's timers still wait real time. Its own file, not
// SKIRL_E2E_CLOCK's: the specs that lock sessions move only sessions, and
// this jump ages no session. Without it: time.Now and nil, the real clocks.
func messageClocks() (func() time.Time, push.Clock) {
	path := os.Getenv("SKIRL_E2E_MESSAGE_CLOCK")
	if path == "" {
		return time.Now, nil
	}
	now := fileClock(path)
	return now, movedClock{now}
}

// movedClock is the push service's clock moved with the messages'.
type movedClock struct{ now func() time.Time }

func (c movedClock) Now() time.Time                       { return c.now() }
func (movedClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// fileClock is the real time plus the whole seconds written in path (none
// while it is missing or not a number); time.Now when path is "".
func fileClock(path string) func() time.Time {
	if path == "" {
		return time.Now
	}
	var (
		mu     sync.Mutex
		read   time.Time
		offset time.Duration
	)
	return func() time.Time {
		now := time.Now()
		mu.Lock()
		defer mu.Unlock()
		if now.Sub(read) >= 100*time.Millisecond {
			read = now
			offset = 0
			if b, err := os.ReadFile(path); err == nil { //nolint:gosec // G304: the file the test named, in the e2e build only
				if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
					offset = time.Duration(n) * time.Second
				}
			}
		}
		return now.Add(offset)
	}
}
