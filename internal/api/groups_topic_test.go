// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// A topic's grouping of repeats and the admin's default for new topics
// (RC7, DESIGN section 4).

// groupingOf is the grouping a topic answer shows ("" if none).
func groupingOf(t *testing.T, j map[string]any) (bool, float64) {
	t.Helper()
	g, ok := j["grouping"].(map[string]any)
	if !ok {
		t.Fatalf("no grouping in %v", j)
	}
	on, _ := g["repeats"].(bool)
	quiet, _ := g["quiet_minutes"].(float64)
	return on, quiet
}

func wantGrouping(t *testing.T, j map[string]any, on bool, quiet float64) {
	t.Helper()
	if gotOn, gotQuiet := groupingOf(t, j); gotOn != on || gotQuiet != quiet {
		t.Fatalf("%v: grouping %v %v, want %v %v", j["name"], gotOn, gotQuiet, on, quiet)
	}
}

// forgetGrouping makes topic one from before the upgrade: no row.
func (hs *harness) forgetGrouping(topic string) {
	hs.t.Helper()
	if _, err := rawDB(hs.t, hs.dbPath).Exec(`DELETE FROM topic_grouping WHERE topic_id = (SELECT id FROM topics WHERE name = $1)`, topic); err != nil {
		hs.t.Fatal(err)
	}
}

// The admin's default applies to topics made after it changed, by any
// way of making one; it never changes a topic that exists.
func TestGroupingDefaultsApplyToNewTopicsOnly(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	hs.publish("before", "made", nil)
	hs.publish("old", "made", nil)
	hs.forgetGrouping("old")
	rec := hs.api(http.MethodGet, "/api/v1/admin/settings", "", admin)
	if d, _ := decode(t, rec.Body.Bytes())["defaults"].(map[string]any); rec.Code != 200 || d == nil {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	} else {
		wantGrouping(t, d, true, 15)
	}
	patch := func(body string) map[string]any {
		t.Helper()
		rec := hs.api(http.MethodPatch, "/api/v1/admin/settings", body, admin)
		if rec.Code != 200 {
			t.Fatalf("PATCH %s: %d %s", body, rec.Code, rec.Body)
		}
		d, _ := decode(t, rec.Body.Bytes())["defaults"].(map[string]any)
		return d
	}
	wantGrouping(t, patch(`{"defaults":{"retention_days":30,"visibility":"private","can_create_topics":true,
		"grouping":{"repeats":false,"quiet_minutes":30}}}`), false, 30)
	// Defaults sent without it, as before 1.0.0-rc.7, keep it.
	wantGrouping(t, patch(`{"defaults":{"retention_days":30,"visibility":"private","can_create_topics":true}}`), false, 30)
	for _, q := range []string{"4", "61"} {
		assertError(t, hs.api(http.MethodPatch, "/api/v1/admin/settings",
			`{"defaults":{"retention_days":30,"visibility":"private","can_create_topics":true,"grouping":{"quiet_minutes":`+q+`}}}`, admin), 400, 40099)
	}

	wantGrouping(t, hs.topicJSON(admin, "before"), true, 15)
	wantGrouping(t, hs.topicJSON(admin, "old"), true, 15)
	if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"made-here"}`, admin); rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	} else {
		wantGrouping(t, decode(t, rec.Body.Bytes()), false, 30)
	}
	hs.publish("made-by-publishing", "made", nil)
	wantGrouping(t, hs.topicJSON(admin, "made-by-publishing"), false, 30)
	// And they do as they say: a repeat there is in no group.
	first := hs.alert("made-by-publishing", "one", nil)
	second := hs.alert("made-by-publishing", "two", nil)
	if hs.groupOf(first) != 0 || hs.groupOf(second) != 0 {
		t.Fatal("grouped in a topic made while new topics did not group")
	}
	// Changing the default back changes no topic made meanwhile.
	patch(`{"defaults":{"retention_days":30,"visibility":"private","can_create_topics":true,"grouping":{"repeats":true,"quiet_minutes":15}}}`)
	wantGrouping(t, hs.topicJSON(admin, "made-here"), false, 30)
}

// A topic from before the upgrade (no setting of its own) groups, with a
// quiet time of 15 minutes.
func TestATopicFromBeforeTheUpgradeGroupsWithFifteenMinutes(t *testing.T) {
	clock := newMoving()
	hs := newHarness(t, withMoving(clock))
	hs.publish("old", "made", nil)
	hs.forgetGrouping("old")
	a := hs.alert("old", "File /etc/a", nil)
	clock.add(14*time.Minute + 59*time.Second)
	b := hs.alert("old", "File /etc/b", nil)
	clock.add(15*time.Minute + time.Second)
	c := hs.alert("old", "File /etc/c", nil)
	if g := hs.groupOf(a); g == 0 || hs.groupOf(b) != g || hs.groupOf(c) == g || hs.groupOf(c) == 0 {
		t.Fatalf("groups %d %d %d: want the first two together, the third apart", g, hs.groupOf(b), hs.groupOf(c))
	}
}

// Switching grouping off makes the next message ungrouped; the quiet time
// is 5 to 60 minutes.
func TestSwitchingGroupingOffMakesTheNextMessageUngrouped(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	a := hs.alert("alerts", "File /etc/a", nil)
	if b := hs.alert("alerts", "File /etc/b", nil); hs.groupOf(a) == 0 || hs.groupOf(b) != hs.groupOf(a) {
		t.Fatal("repeats were not grouped")
	}
	set := func(body string) map[string]any {
		t.Helper()
		rec := hs.api(http.MethodPatch, "/api/v1/topics/alerts", body, admin)
		if rec.Code != 200 {
			t.Fatalf("PATCH %s: %d %s", body, rec.Code, rec.Body)
		}
		return decode(t, rec.Body.Bytes())
	}
	wantGrouping(t, set(`{"grouping":{"repeats":false}}`), false, 15)
	if c := hs.alert("alerts", "File /etc/c", nil); hs.groupOf(c) != 0 {
		t.Fatal("grouped after grouping was switched off")
	}
	wantGrouping(t, set(`{"grouping":{"repeats":true,"quiet_minutes":5}}`), true, 5)
	wantGrouping(t, set(`{"display_name":"Alerts"}`), true, 5)
	for _, q := range []string{"4", "61", "0"} {
		rec := hs.api(http.MethodPatch, "/api/v1/topics/alerts", `{"grouping":{"quiet_minutes":`+q+`}}`, admin)
		assertError(t, rec, 400, 40099)
		if e, _ := decode(t, rec.Body.Bytes())["error"].(string); e != "invalid request: parameter invalid; quiet_minutes must be 5 to 60" {
			t.Fatalf("error %q", e)
		}
	}
	wantGrouping(t, hs.topicJSON(admin, "alerts"), true, 5)
}

// Who may change it is who may change Keep messages: the topic's managers.
// Everyone who may read it sees it; someone who may only publish does not.
func TestOnlyThoseWhoRunATopicChangeItsGrouping(t *testing.T) {
	hs := newHarness(t)
	ctx := context.Background()
	ann, _ := hs.member("ann", auth.NewUser{})
	pat, _ := hs.member("pat", auth.NewUser{})
	annS, patS := hs.session("ann"), hs.session("pat")
	hs.publish("alerts", "made", nil)
	alerts := mustTopic(t, hs, "alerts")
	if err := hs.store.SetGrant(ctx, alerts.ID, ann.ID, store.Grant{CanRead: true, CanPublish: true}); err != nil {
		t.Fatal(err)
	}
	if err := hs.store.SetGrant(ctx, alerts.ID, pat.ID, store.Grant{CanPublish: true}); err != nil {
		t.Fatal(err)
	}
	wantGrouping(t, hs.topicJSON(annS, "alerts"), true, 15)
	if j := hs.topicJSON(patS, "alerts"); j["grouping"] != nil {
		t.Fatalf("a sender who may not read it sees its grouping: %v", j["grouping"])
	}
	assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/alerts", `{"grouping":{"repeats":false}}`, annS), 403, 40301)
	wantGrouping(t, hs.topicJSON(annS, "alerts"), true, 15)
	// Her own topic is hers to change.
	if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"anns"}`, annS); rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api(http.MethodPatch, "/api/v1/topics/anns", `{"grouping":{"repeats":false}}`, annS); rec.Code != 200 {
		t.Fatalf("her own: %d %s", rec.Code, rec.Body)
	}
}
