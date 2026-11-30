// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"sync"
	"time"

	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tz"
)

// Quiet hours (docs/specs/M6b.md, section 7), by the wall clock of the
// user's time zone: 22:00 to 07:00 is nine hours on the clock however long
// a daylight-saving night makes it. A period begins at Start on a day in
// Days and runs to the next End, so Friday 22:00 to 07:00 covers Saturday
// morning. Start equal to End is the whole day.

const minutesPerDay = 24 * 60

// ReasonQuietHours is the skip reason during quiet hours.
const ReasonQuietHours = "quiet hours"

var zones sync.Map // name → *time.Location

// Zone loads an IANA time zone once.
func Zone(name string) (*time.Location, error) {
	if l, ok := zones.Load(name); ok {
		return l.(*time.Location), nil
	}
	if name == "" || name == "Local" {
		return nil, errNoZone
	}
	l, err := tz.Load(name)
	if err != nil {
		return nil, err
	}
	zones.Store(name, l)
	return l, nil
}

type zoneError string

func (e zoneError) Error() string { return string(e) }

const errNoZone = zoneError("no time zone")

// InQuietHours reports whether now falls in q. A zone that does not load
// counts as no quiet hours: a message is sent rather than lost.
func InQuietHours(q store.QuietHours, now time.Time) bool {
	if !q.Enabled || q.Days&0x7f == 0 {
		return false
	}
	loc, err := Zone(q.Timezone)
	if err != nil {
		return false
	}
	t := now.In(loc)
	m := t.Hour()*60 + t.Minute()
	length := ((q.End-q.Start)%minutesPerDay + minutesPerDay) % minutesPerDay
	if length == 0 {
		length = minutesPerDay
	}
	day := int(t.Weekday())
	// A period that began today...
	if q.Days&(1<<day) != 0 && m >= q.Start && m < q.Start+length {
		return true
	}
	// ...or yesterday and runs past midnight.
	yesterday := (day + 6) % 7
	return q.Days&(1<<yesterday) != 0 && q.Start+length > minutesPerDay && m < q.Start+length-minutesPerDay
}
