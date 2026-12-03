// SPDX-License-Identifier: AGPL-3.0-only

//go:build e2epush

package server

import (
	"testing"
	"time"
)

// RC7: in the end-to-end build, SKIRL_E2E_MESSAGE_CLOCK's seconds move the
// time messages are stamped with and the push service's clock together,
// and nothing of the sessions'; SKIRL_E2E_CLOCK moves the sessions' and
// nothing of the messages'. web/e2e/groups.spec.ts lets a group's quiet
// time pass this way.
func TestE2EMessageClockMovesMessagesAndThePushService(t *testing.T) {
	const ahead = 960 * time.Second
	f := offsetFile(t, 960)
	t.Setenv("SKIRL_E2E_CLOCK", "")
	t.Setenv("SKIRL_E2E_MESSAGE_CLOCK", f)
	now, pushClock := messageClocks()
	if pushClock == nil {
		t.Fatal("the push service keeps the real clock")
	}
	near(t, "the API's clock", now(), ahead)
	near(t, "the push service's clock", pushClock.Now(), ahead)
	near(t, "the sessions' clock", sessionClock()(), 0)
	select {
	case <-pushClock.After(10 * time.Millisecond):
	case <-time.After(5 * time.Second):
		t.Fatal("the push service's timers do not wait real time")
	}
	near(t, "a message's time", publishedAt(t, newTestServer(t, t.TempDir())), ahead)

	// Written back to 0: the real time again once the file is read again.
	writeOffset(t, f, 0)
	time.Sleep(150 * time.Millisecond)
	near(t, "the API's clock, back", now(), 0)
	near(t, "the push service's clock, back", pushClock.Now(), 0)

	// The sessions' file moves only the sessions.
	t.Setenv("SKIRL_E2E_CLOCK", offsetFile(t, 960))
	t.Setenv("SKIRL_E2E_MESSAGE_CLOCK", "")
	near(t, "the sessions' clock", sessionClock()(), ahead)
	now, pushClock = messageClocks()
	if pushClock != nil {
		t.Fatal("SKIRL_E2E_CLOCK gave the push service a clock")
	}
	near(t, "the API's clock with the sessions' file", now(), 0)
}
