// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Scheduled delivery (docs.ntfy.sh/publish/#scheduled-delivery;
// docs/specs/M6b.md, section 2).

// near reports a Unix time within a few seconds of want (requests take time).
func near(got any, want time.Time) bool {
	f, ok := got.(float64)
	return ok && math.Abs(f-float64(want.Unix())) <= 3
}

func TestDelayFormats(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	now := time.Now()
	for _, c := range []struct {
		header map[string]string
		want   time.Time
	}{
		{map[string]string{"X-Delay": "30m"}, now.Add(30 * time.Minute)},
		{map[string]string{"Delay": "2 days"}, now.Add(48 * time.Hour)},
		{map[string]string{"X-At": strconv.FormatInt(now.Add(2*time.Minute).Unix(), 10)}, now.Add(2 * time.Minute)},
		{map[string]string{"At": now.Add(time.Hour).UTC().Format(time.RFC3339)}, now.Add(time.Hour)},
		{map[string]string{"X-In": "1h"}, now.Add(time.Hour)},
		{map[string]string{"In": "10s"}, now.Add(10 * time.Second)},
		{map[string]string{"X-Delay": "3 days"}, now.Add(72 * time.Hour)},
	} {
		m := publish(t, tp, "later", c.header)
		if !near(m["time"], c.want) {
			t.Errorf("%v: time %v, want about %d", c.header, m["time"], c.want.Unix())
		}
	}
	// Query parameters and JSON.
	for _, path := range []string{"/" + tp + "?delay=1h&message=q", "/" + tp + "?at=1h&message=q", "/" + tp + "?in=1h&message=q"} {
		if m := do(t, http.MethodPost, path, "", nil).json(t); !near(m["time"], now.Add(time.Hour)) {
			t.Errorf("%s: %v", path, m["time"])
		}
	}
	if m := do(t, http.MethodPost, "/", `{"topic":"`+tp+`","message":"j","delay":"1h"}`, nil).json(t); !near(m["time"], now.Add(time.Hour)) {
		t.Errorf("JSON: %v", m["time"])
	}
}

// Natural language, read in the time zone given (server-local without one).
func TestDelayTimezone(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, tz := range []string{"Europe/Berlin", "Asia/Tokyo", "America/New_York"} {
		loc, _ := time.LoadLocation(tz)
		now := time.Now().In(loc)
		want := time.Date(now.Year(), now.Month(), now.Day()+1, 15, 0, 0, 0, loc)
		for _, h := range []map[string]string{{"X-Delay": "tomorrow, 3pm", "X-Timezone": tz}, {"X-Delay": "tomorrow, 3pm", "Timezone": tz}} {
			if m := publish(t, tp, "x", h); m["time"] != float64(want.Unix()) {
				t.Errorf("%v: %v, want %d", h, m["time"], want.Unix())
			}
		}
		if m := do(t, http.MethodPost, "/", `{"topic":"`+tp+`","message":"j","delay":"tomorrow, 3pm","timezone":"`+tz+`"}`, nil).json(t); m["time"] != float64(want.Unix()) {
			t.Errorf("JSON %s: %v", tz, m["time"])
		}
	}
	wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{"X-Delay": "tomorrow, 3pm", "X-Timezone": "Mars/Olympus"}), 400, 40059)
	wantError(t, do(t, http.MethodPost, "/", `{"topic":"`+tp+`","message":"j","delay":"1h","timezone":"Mars/X"}`, nil), 400, 40059)
	// Without a delay a time zone is not read at all.
	publish(t, tp, "x", map[string]string{"X-Timezone": "Mars/Olympus"})
}

func TestDelayBounds(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, c := range []struct {
		header map[string]string
		code   int
	}{
		{map[string]string{"X-Delay": "9s"}, 40005},
		{map[string]string{"X-Delay": "0"}, 40005},
		{map[string]string{"X-Delay": "73h"}, 40006},
		{map[string]string{"X-Delay": "whenever"}, 40004},
		{map[string]string{"X-At": strconv.FormatInt(time.Now().Add(-100*time.Second).Unix(), 10)}, 40004},
		{map[string]string{"X-Delay": "1h", "Cache": "no"}, 40002},
	} {
		wantError(t, do(t, http.MethodPost, "/"+tp, "x", c.header), 400, c.code)
	}
}

// Skirl refuses a delay over 1024 bytes before reading it (SEC1 INPUT5),
// with ntfy's answer for a delay it cannot read. Both servers answer the
// same: a long sentence with a time in it is read and scheduled, and one
// over the bound that ntfy cannot read either is 40004 on both.
func TestDelayTooLong(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	readable := "tomorrow, 3pm" + strings.Repeat(" please", 20) // 153 bytes
	if m := publish(t, tp, "x", map[string]string{"X-Delay": readable}); m["time"] == nil {
		t.Errorf("a readable %d-byte delay: %v", len(readable), m)
	}
	wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{"X-Delay": strings.Repeat("x", 2000)}), 400, 40004)
}

// Until due it is in no poll, unless the poll asks for scheduled ones.
func TestDelayScheduledVisibility(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	publish(t, tp, "now", nil)
	m := publish(t, tp, "later", map[string]string{"X-Delay": "1h"})
	id := m["id"].(string)
	if r := do(t, http.MethodGet, "/"+tp+"/json?poll=1", "", nil); strings.Contains(r.body, id) {
		t.Fatal("a plain poll shows a scheduled message")
	}
	for _, q := range []string{"&scheduled=1", "&sched=1"} {
		if r := do(t, http.MethodGet, "/"+tp+"/json?poll=1"+q, "", nil); !strings.Contains(r.body, id) {
			t.Errorf("%s: not shown", q)
		}
	}
	for _, h := range []string{"X-Scheduled", "Scheduled"} {
		if r := do(t, http.MethodGet, "/"+tp+"/json?poll=1", "", map[string]string{h: "1"}); !strings.Contains(r.body, id) {
			t.Errorf("%s header: not shown", h)
		}
	}
}

// A 10-second delay reaches an open stream when due, with its time.
func TestDelayDelivered(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	s := subscribe(t, "/"+tp+"/json")
	s.nextJSON() // open
	m := publish(t, tp, "due in ten", map[string]string{"In": "10s"})
	got := s.nextJSONWithin(t, 20*time.Second)
	if got["id"] != m["id"] || got["time"] != m["time"] || got["message"] != "due in ten" {
		t.Fatalf("delivered %v, published %v", got, m)
	}
}

// nextJSONWithin reads the next event that is not a keepalive.
func (s *liveStream) nextJSONWithin(t *testing.T, d time.Duration) map[string]any {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		var m map[string]any
		if err := json.Unmarshal([]byte(s.next(time.Until(deadline))), &m); err != nil {
			t.Fatal(err)
		}
		if m["event"] != "keepalive" {
			return m
		}
	}
}
