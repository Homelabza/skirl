// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"testing"
	"time"
)

func TestParseDelay(t *testing.T) {
	// Wednesday 2026-11-25 10:00 UTC.
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	berlin, _ := time.LoadLocation("Europe/Berlin")
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	max := 72 * time.Hour
	for _, c := range []struct {
		in, tz string
		want   time.Time
	}{
		{"30m", "", now.Add(30 * time.Minute)},
		{"1h", "", now.Add(time.Hour)},
		{"10s", "", now.Add(10 * time.Second)},
		{"2 days", "", now.Add(48 * time.Hour)},
		{"3 days", "", now.Add(72 * time.Hour)},
		{"2d", "", now.Add(48 * time.Hour)},
		{"90 mins", "", now.Add(90 * time.Minute)},
		{"1795660000", "", time.Unix(1795660000, 0)},
		{"2026-11-25T12:00:00Z", "", now.Add(2 * time.Hour)},
		{"2026-11-25T12:00:00+01:00", "", now.Add(time.Hour)},
		{"tomorrow, 3pm", "", time.Date(2026, 11, 26, 15, 0, 0, 0, time.UTC)},
		{"tomorrow, 3pm", "Europe/Berlin", time.Date(2026, 11, 26, 15, 0, 0, 0, berlin)},
		{"tomorrow, 3pm", "Asia/Tokyo", time.Date(2026, 11, 26, 15, 0, 0, 0, tokyo)},
		// 9am has passed today in UTC: tomorrow, as in ntfy.
		{"9am", "", time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)},
		{"Friday, 7am", "", time.Date(2026, 11, 27, 7, 0, 0, 0, time.UTC)},
		// A time zone changes only natural language, not a duration.
		{"30m", "Asia/Tokyo", now.Add(30 * time.Minute)},
	} {
		got, err := parseDelay(c.in, c.tz, now, max)
		if err != nil || !got.Equal(c.want) {
			t.Errorf("%q in %q: %v %v, want %v", c.in, c.tz, got, err, c.want)
		}
	}
	for _, c := range []struct {
		in, tz string
		want   error
	}{
		{"9s", "", errDelayTooSmall},
		{"0", "", errDelayTooSmall},
		{"73h", "", errDelayTooLarge},
		{"4 days", "", errDelayTooLarge},
		{"whenever", "", errDelayParse},
		{"1795000000", "", errDelayParse}, // a Unix time in the past
		// A past RFC 3339 time is refused, never read again as language.
		{"2026-11-25T09:00:00Z", "", errDelayParse},
		{"30m", "Mars/Olympus", errTimezoneInvalid},
	} {
		if _, err := parseDelay(c.in, c.tz, now, max); !errors.Is(err, c.want) {
			t.Errorf("%q in %q: %v, want %v", c.in, c.tz, err, c.want)
		}
	}
	// The longest delay is a setting.
	if _, err := parseDelay("5 days", "", now, 7*24*time.Hour); err != nil {
		t.Errorf("5 days within 7: %v", err)
	}
}
