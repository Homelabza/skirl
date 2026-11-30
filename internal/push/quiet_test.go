// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

func at(t *testing.T, zone, local string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	v, err := time.ParseInLocation("2006-01-02 15:04", local, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

const (
	weekdays = 1<<time.Monday | 1<<time.Tuesday | 1<<time.Wednesday | 1<<time.Thursday | 1<<time.Friday
	everyDay = 0x7f
)

func quiet(zone string, start, end string, days int) store.QuietHours {
	m := func(s string) int {
		v, _ := time.Parse("15:04", s)
		return v.Hour()*60 + v.Minute()
	}
	return store.QuietHours{Enabled: true, Start: m(start), End: m(end), Days: days, Timezone: zone, MinPriority: 5}
}

func TestQuietHours(t *testing.T) {
	for _, c := range []struct {
		name  string
		q     store.QuietHours
		zone  string // where the clock is read, for the instant
		local string
		want  bool
	}{
		// Across midnight, in several zones (2026-11-27 is a Friday).
		{"before", quiet("Europe/Berlin", "22:00", "07:00", everyDay), "Europe/Berlin", "2026-11-27 21:59", false},
		{"start", quiet("Europe/Berlin", "22:00", "07:00", everyDay), "Europe/Berlin", "2026-11-27 22:00", true},
		{"midnight", quiet("Europe/Berlin", "22:00", "07:00", everyDay), "Europe/Berlin", "2026-11-28 00:00", true},
		{"last minute", quiet("Europe/Berlin", "22:00", "07:00", everyDay), "Europe/Berlin", "2026-11-28 06:59", true},
		{"end", quiet("Europe/Berlin", "22:00", "07:00", everyDay), "Europe/Berlin", "2026-11-28 07:00", false},
		// The zone is the user's, whatever the server's: 22:30 in Tokyo is
		// 14:30 in Berlin.
		{"other zone", quiet("Asia/Tokyo", "22:00", "07:00", everyDay), "Europe/Berlin", "2026-11-27 14:30", true},
		{"other zone, day", quiet("Asia/Tokyo", "22:00", "07:00", everyDay), "Europe/Berlin", "2026-11-27 09:30", false},
		{"half-hour zone", quiet("Asia/Kolkata", "23:30", "06:00", everyDay), "UTC", "2026-11-27 18:15", true},
		// Days are the days a period begins: Friday night covers Saturday
		// morning; Sunday night is off with weekdays only.
		{"friday night", quiet("America/New_York", "22:00", "07:00", weekdays), "America/New_York", "2026-11-28 03:00", true},
		{"saturday night", quiet("America/New_York", "22:00", "07:00", weekdays), "America/New_York", "2026-11-28 23:00", false},
		{"sunday night", quiet("America/New_York", "22:00", "07:00", weekdays), "America/New_York", "2026-11-30 03:00", false},
		{"monday night", quiet("America/New_York", "22:00", "07:00", weekdays), "America/New_York", "2026-11-30 22:30", true},
		// Within one day, and the whole day.
		{"lunch", quiet("UTC", "12:00", "13:00", everyDay), "UTC", "2026-11-27 12:30", true},
		{"after lunch", quiet("UTC", "12:00", "13:00", everyDay), "UTC", "2026-11-27 13:00", false},
		{"all day", quiet("UTC", "00:00", "00:00", 1<<time.Saturday), "UTC", "2026-11-28 18:00", true},
		{"all day, not friday", quiet("UTC", "00:00", "00:00", 1<<time.Saturday), "UTC", "2026-11-27 18:00", false},
		// Daylight saving, by the wall clock. Europe springs forward on
		// 2026-03-29 at 02:00 and falls back on 2026-10-25 at 03:00; the
		// US on 2026-03-08 and 2026-11-01 at 02:00.
		{"spring night", quiet("Europe/Berlin", "22:00", "07:00", everyDay), "Europe/Berlin", "2026-03-29 06:30", true},
		{"spring morning", quiet("Europe/Berlin", "22:00", "07:00", everyDay), "Europe/Berlin", "2026-03-29 07:00", false},
		{"spring, into the gap", quiet("Europe/Berlin", "02:30", "04:00", everyDay), "Europe/Berlin", "2026-03-29 03:10", true},
		{"autumn, first 02:30", quiet("Europe/Berlin", "02:00", "03:00", everyDay), "UTC", "2026-10-25 00:30", true},
		{"autumn, second 02:30", quiet("Europe/Berlin", "02:00", "03:00", everyDay), "UTC", "2026-10-25 01:30", true},
		{"autumn, after", quiet("Europe/Berlin", "02:00", "03:00", everyDay), "UTC", "2026-10-25 02:00", false},
		{"us spring", quiet("America/New_York", "22:00", "07:00", everyDay), "America/New_York", "2026-03-08 06:59", true},
		{"us autumn", quiet("America/New_York", "22:00", "07:00", everyDay), "America/New_York", "2026-11-01 07:00", false},
		// Southern hemisphere: Sydney's daylight saving begins 2026-10-04.
		{"sydney spring", quiet("Australia/Sydney", "22:00", "07:00", everyDay), "Australia/Sydney", "2026-10-04 02:30", true},
	} {
		if got := InQuietHours(c.q, at(t, c.zone, c.local)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// Off, no days, or a zone that does not load: never quiet.
	now := at(t, "UTC", "2026-11-27 23:00")
	for _, q := range []store.QuietHours{
		{Start: 22 * 60, End: 7 * 60, Days: everyDay, Timezone: "UTC"},
		{Enabled: true, Start: 22 * 60, End: 7 * 60, Days: 0, Timezone: "UTC"},
		{Enabled: true, Start: 22 * 60, End: 7 * 60, Days: everyDay, Timezone: "Mars/Olympus"},
		{Enabled: true, Start: 22 * 60, End: 7 * 60, Days: everyDay, Timezone: ""},
	} {
		if InQuietHours(q, now) {
			t.Errorf("%+v is quiet", q)
		}
	}
}

func TestDecideQuietHours(t *testing.T) {
	now := at(t, "UTC", "2026-11-27 23:00").Unix()
	tg := store.PushTarget{User: store.User{ID: 1}, MinPriority: 1, Quiet: quiet("UTC", "22:00", "07:00", everyDay)}
	tg.Quiet.MinPriority = 4
	for p, want := range map[int]string{0: ReasonQuietHours, 3: ReasonQuietHours, 4: "", 5: ""} {
		if _, reason := decide(tg, store.Device{}, p, now); reason != want {
			t.Errorf("priority %d: %q, want %q", p, reason, want)
		}
	}
	// Mute and the topic minimum are said first.
	tg.MinPriority = 4
	if _, reason := decide(tg, store.Device{}, 3, now); reason != ReasonBelowMinimum {
		t.Errorf("%q", reason)
	}
}
