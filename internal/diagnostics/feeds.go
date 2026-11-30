// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Refusal is an admin's token or password refused on a topic a member runs
// (SEC3 AUTHZ6, error 40375): which topic, whose credentials, how often and
// when last, since the server started.
type Refusal struct {
	Topic string
	Admin string
	Count int
	Last  int64
}

// refusalWindow is how far back the admin-sends check looks.
const refusalWindow = 24 * time.Hour

// adminSends warns when an admin's script was refused on a topic someone
// else runs: since 1.0.0-test.13 an admin's token or password sends to a
// topic a member made only once the admin chose it, so an integration set
// up before then on such a topic (and not recorded by the upgrade, store
// migration 0032) stops getting through, and this says where and what to
// do.
func (r *Runner) adminSends(context.Context) Check {
	c := Check{ID: "admin-sends"}
	if r.cfg.Refusals == nil {
		c.Status, c.Found = Skipped, "What admins' tokens send is not known here."
		return c
	}
	since := r.cfg.Now().Add(-refusalWindow).Unix()
	var recent []Refusal
	for _, f := range r.cfg.Refusals() {
		if f.Last >= since {
			recent = append(recent, f)
		}
	}
	if len(recent) == 0 {
		c.Status, c.Found = Pass, "No admin's token or password was refused on a topic a member runs in the last 24 hours."
		return c
	}
	sort.Slice(recent, func(i, j int) bool { return recent[i].Last > recent[j].Last })
	parts := make([]string, 0, len(recent))
	c.Counts = map[string]int{}
	for _, f := range recent {
		parts = append(parts, fmt.Sprintf("%s (%s's, %s)", f.Topic, f.Admin, plural(f.Count, "time", "times")))
		c.Counts[f.Topic] = f.Count
	}
	c.Status = Warn
	c.Found = "An admin's token or password was refused on a topic a member runs: " + strings.Join(parts, ", ") + "."
	c.Means = "A member made that topic and runs it, so what an admin's tool sends there would go to them. Nothing was sent: the tool got error 40375."
	c.Fix = "If the topic is meant for that tool, add the admin on the topic's Access tab with Send, or give the tool a token limited to the topic. If it is not, remove the member who made it on its Access tab (the topic is then the admins'), or point the tool at another topic."
	return c
}
