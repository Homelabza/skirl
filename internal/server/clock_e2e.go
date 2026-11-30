// SPDX-License-Identifier: AGPL-3.0-only

//go:build e2epush

package server

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// sessionClock, in the end-to-end build only (./skirl-e2e, -tags e2epush;
// release builds cannot do this): when SKIRL_E2E_CLOCK names a file, the
// whole seconds written in it are added to the time sessions are judged by,
// so web/e2e/sessions.spec.ts can make a session lock or end without
// waiting 15 minutes. The file is read again at most every 100 ms.
func sessionClock() func() time.Time {
	path := os.Getenv("SKIRL_E2E_CLOCK")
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
			if b, err := os.ReadFile(path); err == nil {
				if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
					offset = time.Duration(n) * time.Second
				}
			}
		}
		return now.Add(offset)
	}
}
