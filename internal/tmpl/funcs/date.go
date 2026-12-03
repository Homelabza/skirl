// SPDX-License-Identifier: MIT

// Ported from Masterminds/sprig v3.3.0: date.go. Changed for Skirl: zone
// names are looked up in an embedded copy of the time zone database instead
// of the file system (see zones.go); durationRound takes the absolute value
// through float64, as ntfy does; the formatting functions count the text
// they make against the render's Meter (meter.go) before making it; a
// number written in a template beyond a 32-bit int (gotext.WideInt) is Unix
// seconds, as the int it is on 64 bits.
//
// Copyright (C) 2013-2020 Masterminds

package funcs

import (
	"math"
	"strconv"
	"time"

	"github.com/homelabza/skirl/internal/tmpl/gotext"
	"github.com/homelabza/skirl/internal/tz"
)

// asTime returns date as a time: a time, a pointer to one or Unix seconds
// (int, int32 or int64, or a WideInt: an int on 64 bits); anything else,
// such as a JSON number, is now.
func asTime(date any) time.Time {
	switch d := date.(type) {
	case time.Time:
		return d
	case *time.Time:
		return *d
	case int64:
		return time.Unix(d, 0)
	case int:
		return time.Unix(int64(d), 0)
	case gotext.WideInt:
		return time.Unix(int64(d), 0)
	case int32:
		return time.Unix(int64(d), 0)
	}
	return time.Now()
}

// date formats date (see asTime) with layout fmt in the server's zone.
func (m *Meter) date(fmt string, date any) string {
	return m.dateInZone(fmt, date, "Local")
}

func (m *Meter) htmlDate(date any) string {
	return m.dateInZone("2006-01-02", date, "Local")
}

func (m *Meter) htmlDateInZone(date any, zone string) string {
	return m.dateInZone("2006-01-02", date, zone)
}

// dateInZone formats date (see asTime) with layout fmt in the named zone; an
// unknown zone is UTC. The text can be three times the layout (a year of
// twelve digits for "2006").
func (m *Meter) dateInZone(fmt string, date any, zone string) string {
	m.reserve(3*int64(len(fmt)) + 64)
	loc, err := tz.Load(zone)
	if err != nil {
		loc = time.UTC
	}
	return asTime(date).In(loc).Format(fmt)
}

// dateModify adds the duration fmt to date; date itself if fmt is not one.
func dateModify(fmt string, date time.Time) time.Time {
	d, err := time.ParseDuration(fmt)
	if err != nil {
		return date
	}
	return date.Add(d)
}

func mustDateModify(fmt string, date time.Time) (time.Time, error) {
	d, err := time.ParseDuration(fmt)
	if err != nil {
		return time.Time{}, err
	}
	return date.Add(d), nil
}

// ago is the time since date, to the second. Unlike asTime it takes no
// pointer or int32.
func ago(date any) string {
	var t time.Time
	switch d := date.(type) {
	case time.Time:
		t = d
	case int64:
		t = time.Unix(d, 0)
	case int:
		t = time.Unix(int64(d), 0)
	case gotext.WideInt:
		t = time.Unix(int64(d), 0)
	default:
		t = time.Now()
	}
	return time.Since(t).Round(time.Second).String()
}

// duration formats sec seconds, given as a string or an int64 (other types,
// including template constants and JSON numbers, count as 0).
func duration(sec any) string {
	var n int64
	switch v := sec.(type) {
	case string:
		n, _ = strconv.ParseInt(v, 10, 64)
	case int64:
		n = v
	}
	return (time.Duration(n) * time.Second).String()
}

// durationRound formats a duration (a string such as "2h30m", int64
// nanoseconds, or the time since a time) in its largest whole unit: "2h".
func durationRound(duration any) string {
	var d time.Duration
	switch v := duration.(type) {
	case string:
		d, _ = time.ParseDuration(v)
	case int64:
		d = time.Duration(v)
	case time.Time:
		d = time.Since(v)
	}
	u := uint64(math.Abs(float64(d)))
	const (
		second = uint64(time.Second)
		minute = uint64(time.Minute)
		hour   = uint64(time.Hour)
		day    = 24 * hour
		month  = 30 * day
		year   = 365 * day
	)
	for _, unit := range []struct {
		size uint64
		name string
	}{{year, "y"}, {month, "mo"}, {day, "d"}, {hour, "h"}, {minute, "m"}, {second, "s"}} {
		if u > unit.size {
			return strconv.FormatUint(u/unit.size, 10) + unit.name
		}
	}
	return "0s"
}

// toDate parses str with layout fmt in the server's zone; the zero time if it
// does not parse.
func toDate(fmt, str string) time.Time {
	t, _ := time.ParseInLocation(fmt, str, time.Local)
	return t
}

func mustToDate(fmt, str string) (time.Time, error) {
	return time.ParseInLocation(fmt, str, time.Local)
}

func unixEpoch(date time.Time) string {
	return strconv.FormatInt(date.Unix(), 10)
}
