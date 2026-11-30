// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/homelabza/skirl/internal/push"
	"github.com/homelabza/skirl/internal/store"
)

// Quiet hours (docs/specs/M6b.md, section 7): GET and PUT
// /api/v1/push/quiet-hours, the caller's own.
//
//	{"enabled": true, "from": "22:00", "to": "07:00", "days": [1,2,3,4,5],
//	 "timezone": "Europe/Berlin", "min_priority": 5}
//
// days are the weekdays a period begins on (0 Sunday … 6 Saturday); from
// equal to to is the whole day. timezone is "" until the user saves (the
// web app fills in the browser's).

type quietJSON struct {
	Enabled     bool   `json:"enabled"`
	From        string `json:"from"`
	To          string `json:"to"`
	Days        []int  `json:"days"`
	Timezone    string `json:"timezone"`
	MinPriority int    `json:"min_priority"`
}

func toQuietJSON(q store.QuietHours) quietJSON {
	days := []int{}
	for d := range 7 {
		if q.Days&(1<<d) != 0 {
			days = append(days, d)
		}
	}
	clock := func(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }
	return quietJSON{Enabled: q.Enabled, From: clock(q.Start), To: clock(q.End), Days: days, Timezone: q.Timezone, MinPriority: q.MinPriority}
}

// parseQuiet checks a request: times HH:MM, days 0–6, a time zone this
// server knows (when on, or given), a priority 1–5.
func parseQuiet(in quietJSON) (store.QuietHours, error) {
	minute := func(s string) (int, bool) {
		t, err := time.Parse("15:04", s)
		return t.Hour()*60 + t.Minute(), err == nil && len(s) == 5
	}
	start, ok1 := minute(in.From)
	end, ok2 := minute(in.To)
	if !ok1 || !ok2 {
		return store.QuietHours{}, errQuietHoursInvalid.with("from and to are times of day, such as 22:00")
	}
	days := 0
	for _, d := range in.Days {
		if d < 0 || d > 6 {
			return store.QuietHours{}, errQuietHoursInvalid.with("days are 0 (Sunday) to 6 (Saturday)")
		}
		days |= 1 << d
	}
	if in.Enabled && days == 0 {
		return store.QuietHours{}, errQuietHoursInvalid.with("choose at least one day")
	}
	if in.Timezone != "" || in.Enabled {
		if _, err := push.Zone(in.Timezone); err != nil {
			return store.QuietHours{}, errQuietHoursInvalid.with("timezone is an IANA name this server knows, such as Europe/Berlin")
		}
	}
	if in.MinPriority < 1 || in.MinPriority > 5 {
		return store.QuietHours{}, errQuietHoursInvalid.with("min_priority is 1 to 5")
	}
	return store.QuietHours{Enabled: in.Enabled, Start: start, End: end, Days: days, Timezone: in.Timezone, MinPriority: in.MinPriority}, nil
}

func (h *Handler) getQuietHours(w http.ResponseWriter, r *http.Request, c caller) {
	q, err := h.store.QuietHours(r.Context(), c.id.UserID())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toQuietJSON(q))
}

func (h *Handler) putQuietHours(w http.ResponseWriter, r *http.Request, c caller) {
	var in quietJSON
	if err := decodeBody(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	q, err := parseQuiet(in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.store.SetQuietHours(r.Context(), c.id.UserID(), q, h.now().Unix()); err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("quiet hours saved", "user", c.id.UserID(), "enabled", q.Enabled)
	writeJSON(w, http.StatusOK, toQuietJSON(q))
}
