// SPDX-License-Identifier: AGPL-3.0-only

// Package durations writes lengths of time as people write them ("1 minute",
// "10 minutes", "500 ms", "2 hours", "1 day") and reads them back, Go's own
// forms ("1m0s", "500ms", "1h30m") and days ("30d") too. The API, the
// commands and the Docker companion use it. The web app's
// web/src/lib/duration.ts is the same in TypeScript; both are held to the
// cases in web/src/api/fixtures/durations.json, so the two never disagree.
package durations

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const day = 24 * time.Hour

// written are the units Format writes, largest first; what is left under
// a second is written in ms.
var written = []struct {
	size      time.Duration
	one, many string
}{
	{day, "day", "days"},
	{time.Hour, "hour", "hours"},
	{time.Minute, "minute", "minutes"},
	{time.Second, "second", "seconds"},
}

// Format writes d exactly, largest unit first: "1 minute", "10 minutes",
// "1 hour 30 minutes", "500 ms", "1 second 500 ms", "1 day". 0 is
// "0 seconds".
func Format(d time.Duration) string {
	if d < 0 {
		if d == math.MinInt64 {
			d++ // -d would overflow; a nanosecond less is no difference anyone reads
		}
		return "-" + Format(-d)
	}
	if d == 0 {
		return "0 seconds"
	}
	var parts []string
	for _, u := range written {
		if n := d / u.size; n > 0 {
			parts = append(parts, count(int64(n), u.one, u.many))
			d -= n * u.size
		}
	}
	if d > 0 {
		parts = append(parts, millis(d)+" ms")
	}
	return strings.Join(parts, " ")
}

// Approx writes d to the second and to its two largest units, for how long
// something has been running: "4 seconds", "3 minutes 12 seconds",
// "2 hours 5 minutes", "3 days 4 hours".
func Approx(d time.Duration) string {
	if d < 0 {
		return "-" + Approx(-max(d, -math.MaxInt64))
	}
	d = d.Round(time.Second)
	for i, u := range written {
		if d >= u.size {
			if i+1 < len(written) {
				d = d.Truncate(written[i+1].size)
			}
			break
		}
	}
	return Format(d)
}

func count(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.FormatInt(n, 10) + " " + many
}

// millis is d (under a second) in milliseconds, to the nanosecond: "500",
// "1.5", "0.000001".
func millis(d time.Duration) string {
	whole, ns := d/time.Millisecond, d%time.Millisecond
	if ns == 0 {
		return strconv.FormatInt(int64(whole), 10)
	}
	return strings.TrimRight(fmt.Sprintf("%d.%06d", whole, ns), "0")
}

// ErrInvalid is what Parse refuses: the error says what it wants.
var ErrInvalid = errors.New("want a length of time such as 500 ms, 5 seconds, 10 minutes, 2 hours or 1 day")

// units are the names Parse reads, with Go's own (ns, us, µs, ms, s, m, h).
var units = map[string]time.Duration{
	"ns": time.Nanosecond, "nanosecond": time.Nanosecond, "nanoseconds": time.Nanosecond,
	"us": time.Microsecond, "µs": time.Microsecond, "μs": time.Microsecond, "microsecond": time.Microsecond, "microseconds": time.Microsecond,
	"ms": time.Millisecond, "msec": time.Millisecond, "msecs": time.Millisecond, "millisecond": time.Millisecond, "milliseconds": time.Millisecond,
	"s": time.Second, "sec": time.Second, "secs": time.Second, "second": time.Second, "seconds": time.Second,
	"m": time.Minute, "min": time.Minute, "mins": time.Minute, "minute": time.Minute, "minutes": time.Minute,
	"h": time.Hour, "hr": time.Hour, "hrs": time.Hour, "hour": time.Hour, "hours": time.Hour,
	"d": day, "day": day, "days": day,
	"w": 7 * day, "week": 7 * day, "weeks": 7 * day,
}

// Parse reads a length of time: one or more amounts, each with its unit,
// such as "1 minute", "10 minutes", "500 ms", "2 hours", "1 day",
// "1.5 hours", "1 hour 30 minutes" or "1 hour, and 30 minutes", and Go's
// "1m0s", "1h30m" and "500ms", with days and weeks ("30d", "2 weeks").
// Capitals and spaces do not matter, and "0" alone is 0. A number without
// a unit, a sign, and a time longer than Go can hold (about 292 years)
// are refused.
func Parse(s string) (time.Duration, error) {
	fail := func() (time.Duration, error) { return 0, fmt.Errorf("%q: %w", s, ErrInvalid) }
	rest := strings.ToLower(strings.TrimSpace(s))
	if rest == "0" {
		return 0, nil
	}
	var total time.Duration
	parts := 0
	for {
		if parts > 0 {
			// Between amounts: spaces, then a comma, "and" or both.
			rest = strings.TrimLeft(rest, " \t")
			if rest == "" {
				break
			}
			sep := false
			if after, ok := strings.CutPrefix(rest, ","); ok {
				rest, sep = strings.TrimLeft(after, " \t"), true
			}
			if after, ok := strings.CutPrefix(rest, "and "); ok {
				rest, sep = strings.TrimLeft(after, " \t"), true
			}
			if sep && rest == "" {
				return fail()
			}
		}
		i := 0
		for i < len(rest) && (isDigit(rest[i]) || rest[i] == '.') {
			i++
		}
		number := rest[:i]
		rest = strings.TrimLeft(rest[i:], " \t")
		j := strings.IndexFunc(rest, func(r rune) bool { return !unicode.IsLetter(r) })
		if j < 0 {
			j = len(rest)
		}
		size, ok := units[rest[:j]]
		if !ok {
			return fail()
		}
		rest = rest[j:]
		v, ok := amount(number, size)
		if !ok || v > math.MaxInt64-total {
			return fail()
		}
		total += v
		parts++
	}
	if parts == 0 {
		return fail()
	}
	return total, nil
}

// amount is number (digits with at most one point, at least one digit)
// times size, or false when it is not a number or overflows.
func amount(number string, size time.Duration) (time.Duration, bool) {
	whole, frac, _ := strings.Cut(number, ".")
	if whole == "" && frac == "" || strings.Contains(frac, ".") {
		return 0, false
	}
	var v time.Duration
	if whole != "" {
		n, err := strconv.ParseInt(whole, 10, 64)
		if err != nil || n > math.MaxInt64/int64(size) {
			return 0, false
		}
		v = time.Duration(n) * size
	}
	if frac != "" {
		// As Go's time.ParseDuration does it: the digits that fit, scaled.
		var f, scale float64 = 0, 1
		for _, c := range frac[:min(len(frac), 18)] {
			f, scale = f*10+float64(c-'0'), scale*10
		}
		add := time.Duration(f * (float64(size) / scale))
		if add < 0 || v > math.MaxInt64-add {
			return 0, false
		}
		v += add
	}
	return v, true
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// Value is a command-line flag that is a length of time: it takes what
// Parse reads ("--timeout 5 seconds", "--timeout 5s") and shows its
// default as Format writes it ("5 seconds").
type Value time.Duration

// Var defines such a flag on fs, with default value, stored in p.
func Var(fs *flag.FlagSet, p *time.Duration, name string, value time.Duration, usage string) {
	*p = value
	fs.Var((*Value)(p), name, usage)
}

func (v *Value) String() string {
	if v == nil {
		return ""
	}
	return Format(time.Duration(*v))
}

// Set reads s, as Parse does.
func (v *Value) Set(s string) error {
	d, err := Parse(s)
	if err != nil {
		return err
	}
	*v = Value(d)
	return nil
}
