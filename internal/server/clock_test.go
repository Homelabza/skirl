// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Without the end-to-end variables every clock is the real one, in either
// build: the browser tests that set neither (RC6's burst runs among them,
// whose rate limits run on the real clock) run on the clocks a release
// build has.
func TestClocksAreRealWithoutTheE2EVariables(t *testing.T) {
	t.Setenv("SKIRL_E2E_CLOCK", "")
	t.Setenv("SKIRL_E2E_MESSAGE_CLOCK", "")
	now, pushClock := messageClocks()
	if pushClock != nil {
		t.Fatal("the push service was given a clock of its own")
	}
	near(t, "the API's clock", now(), 0)
	near(t, "the sessions' clock", sessionClock()(), 0)
	near(t, "a message's time", publishedAt(t, newTestServer(t, t.TempDir())), 0)
}

// offsetFile is a clock file holding seconds, as the browser tests write it.
func offsetFile(t *testing.T, seconds int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "offset")
	writeOffset(t, p, seconds)
	return p
}

func writeOffset(t *testing.T, path string, seconds int) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strconv.Itoa(seconds)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// near fails unless got is the real time plus ahead, give or take 5 s.
func near(t *testing.T, what string, got time.Time, ahead time.Duration) {
	t.Helper()
	if d := got.Sub(time.Now().Add(ahead)); d < -5*time.Second || d > 5*time.Second {
		t.Fatalf("%s is %v from the real time plus %v", what, d.Round(time.Second), ahead)
	}
}

// publishedAt publishes a message to s as its first admin (made here) and
// returns the time the answer gives it.
func publishedAt(t *testing.T, s *Server) time.Time {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/clock", strings.NewReader("what time is it"))
	req.Header.Set("Authorization", "Bearer "+adminToken(t, s))
	s.http.Handler.ServeHTTP(rec, req)
	var m struct {
		Time int64 `json:"time"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &m) != nil || m.Time == 0 {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	return time.Unix(m.Time, 0)
}
