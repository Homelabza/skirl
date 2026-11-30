// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/olebedev/when"

	"github.com/homelabza/skirl/internal/tz"
)

// Scheduled delivery (docs/specs/M6b.md, section 2): X-Delay and its
// aliases, read as ntfy v2.38.2 reads them (util.ParseFutureTime and
// server.parseParams): a Unix time, a duration ("30m", "2 days"), an RFC
// 3339 time or natural language ("tomorrow, 3pm"), in that order; at least
// 10 seconds and at most the stored maximum (default 3 days) ahead. A time
// zone, when given with a delay, is where natural language is read; without
// one, the server's local zone.

// minDelay is ntfy's message-delay-min.
const minDelay = 10 * time.Second

// maxDelayBytes bounds a delay parameter before anything reads it (SEC1
// INPUT5): the natural-language reader's cost grows with the text, so a
// header near the 1 MB limit cost half a second of CPU. The longest real
// delay is an RFC 3339 time with nanoseconds and an offset (35 bytes) or a
// few words ("next tuesday at 10:30 in the morning"), and ntfy reads a time
// out of a whole sentence, so the bound is far above any delay a person or
// a tool writes: reading 1024 bytes costs about half a millisecond. Anything
// longer is refused as ntfy refuses a delay it cannot read (40004).
const maxDelayBytes = 1024

var (
	errDelayCannotParse = errors.New("unable to parse delay")
	errTimeInPast       = errors.New("time is in the past")
	durationWords       = regexp.MustCompile(`(?i)^(\d+)\s*(d|days?|h|hours?|m|mins?|minutes?|s|secs?|seconds?)$`)
)

// parseDelay turns a delay parameter into the time it comes due.
func parseDelay(s, timezone string, now time.Time, maxDelay time.Duration) (time.Time, error) {
	if s = strings.TrimSpace(s); len(s) > maxDelayBytes {
		return time.Time{}, errDelayParse
	}
	local := now
	if timezone != "" {
		loc, err := tz.Load(timezone)
		if err != nil {
			return time.Time{}, errTimezoneInvalid
		}
		local = now.In(loc)
	}
	due, err := parseFutureTime(s, local)
	switch {
	case err != nil:
		return time.Time{}, errDelayParse
	case due.Unix() < now.Add(minDelay).Unix():
		return time.Time{}, errDelayTooSmall
	case due.Unix() > now.Add(maxDelay).Unix():
		return time.Time{}, errDelayTooLarge
	}
	return due, nil
}

func parseFutureTime(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	// A Unix time in the past is not refused here: like ntfy, the next
	// parsers have a go, so "0" is a duration of 0 (and too small), while a
	// past timestamp parses as nothing at all.
	if t, err := strconv.Atoi(s); err == nil && int64(t) >= now.Unix() {
		return time.Unix(int64(t), 0).UTC(), nil
	}
	if d, err := parseDuration(s); err == nil {
		return now.Add(d), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		if !t.After(now) {
			// Well formed but past: natural language must not read it again.
			return time.Time{}, errTimeInPast
		}
		return t, nil
	}
	return parseNaturalTime(s, now)
}

// parseDuration is time.ParseDuration plus days and words ("2 days").
func parseDuration(s string) (time.Duration, error) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, nil
	}
	m := durationWords.FindStringSubmatch(s)
	if m == nil {
		return 0, errDelayCannotParse
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, errDelayCannotParse
	}
	unit := map[byte]time.Duration{'d': 24 * time.Hour, 'h': time.Hour, 'm': time.Minute, 's': time.Second}[strings.ToLower(m[2])[0]]
	return time.Duration(n) * unit, nil
}

// parseNaturalTime reads English ("tomorrow, 3pm", "Tuesday, 7am"). A time
// that has passed today means the same time tomorrow, as in ntfy.
func parseNaturalTime(s string, now time.Time) (time.Time, error) {
	for _, text := range []string{s, "tomorrow, " + s} {
		r, err := when.EN.Parse(text, now) // nil, nil when nothing matches
		if err != nil || r == nil {
			return time.Time{}, errDelayCannotParse
		}
		if r.Time.After(now) {
			return r.Time, nil
		}
	}
	return time.Time{}, errDelayCannotParse
}
