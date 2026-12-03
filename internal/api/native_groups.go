// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"github.com/homelabza/skirl/internal/settings"
	"github.com/homelabza/skirl/internal/store"
)

// Repeat groups in the app's API (RC7, docs/specs/RC7.md): a topic's
// grouping, the admin's default for new topics, and what grouping saved.
// None of it ever reaches the ntfy routes.

// groupingJSON is a topic's grouping of repeats: on or off, and how long
// a group stays open after its last message.
type groupingJSON struct {
	Repeats      bool `json:"repeats"`
	QuietMinutes int  `json:"quiet_minutes"`
}

func toGroupingJSON(g store.Grouping) groupingJSON {
	return groupingJSON{Repeats: g.Repeats, QuietMinutes: g.QuietMinutes}
}

// groupingPatchJSON changes a grouping; a field left out stays as it is.
type groupingPatchJSON struct {
	Repeats      *bool `json:"repeats"`
	QuietMinutes *int  `json:"quiet_minutes"`
}

// apply returns g changed by p (nil: unchanged), or 400 for a quiet time
// outside 5 to 60 minutes.
func (p *groupingPatchJSON) apply(g store.Grouping) (store.Grouping, error) {
	if p == nil {
		return g, nil
	}
	if p.Repeats != nil {
		g.Repeats = *p.Repeats
	}
	if p.QuietMinutes != nil {
		g.QuietMinutes = *p.QuietMinutes
	}
	if settings.CheckGrouping(g) != nil {
		return g, errParamInvalid.with(settings.ErrGroupQuiet.Error())
	}
	return g, nil
}
