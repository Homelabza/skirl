// SPDX-License-Identifier: AGPL-3.0-only

package diagnostics

import (
	"context"
	"strings"
	"testing"
	"time"
)

// SEC3 AUTHZ6: an admin's script refused on a topic a member runs shows on
// Diagnostics, with the topic and what to do; an old refusal does not.
func TestAdminSendsWarnsOfRefusals(t *testing.T) {
	f := newFixture(t)
	f.refusals = []Refusal{
		{Topic: "docker", Admin: "ann", Count: 12, Last: f.now.Add(-time.Hour).Unix()},
		{Topic: "old", Admin: "ann", Count: 3, Last: f.now.Add(-25 * time.Hour).Unix()},
	}
	c := f.runner().adminSends(context.Background())
	if c.Status != Warn || !strings.Contains(c.Found, "docker (ann's, 12 times)") || strings.Contains(c.Found, "old") ||
		!strings.Contains(c.Fix, "Access tab with Send") || c.Counts["docker"] != 12 {
		t.Errorf("%+v", c)
	}
	f.refusals = f.refusals[1:]
	if c := f.runner().adminSends(context.Background()); c.Status != Pass {
		t.Errorf("a refusal over a day old: %+v", c)
	}
}
