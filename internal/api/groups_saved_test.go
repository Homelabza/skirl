// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// What grouping saved in the last day (RC7, grouping_24h): Admin →
// Overview, and the one topic's answer: every device for those who run
// the topic, the caller's own for anyone else, nothing for a sender who
// may not read it, and never in the topic list.
func TestGroupingSavedIsShownToWhoMayKnow(t *testing.T) {
	hs := newHarness(t)
	ctx := context.Background()
	ann, _ := hs.member("ann", auth.NewUser{})
	pat, _ := hs.member("pat", auth.NewUser{})
	admin, annS, patS := hs.adminSession(), hs.session("ann"), hs.session("pat")
	ids := []string{hs.alert("alerts", "File /etc/a", nil), hs.alert("alerts", "File /etc/b", nil), hs.alert("alerts", "File /etc/c", nil)}
	alerts := mustTopic(t, hs, "alerts")
	if err := hs.store.SetGrant(ctx, alerts.ID, ann.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	if err := hs.store.SetGrant(ctx, alerts.ID, pat.ID, store.Grant{CanPublish: true}); err != nil {
		t.Fatal(err)
	}
	// One device each; the push side writes delivery_groups (directly
	// here): the first alerted both, the two repeats did not.
	db := rawDB(t, hs.dbPath)
	for _, u := range []store.User{hs.admin, ann} {
		d := &store.Device{WorkspaceID: hs.ws, UserID: u.ID, Label: "phone", Platform: "android", Origin: "https://notify.example.com",
			Endpoint: "https://fcm.googleapis.com/fcm/send/" + u.Username, P256dh: "p", Auth: "a", CreatedAt: testNow.Unix(), LastSeenAt: testNow.Unix()}
		if _, err := hs.store.RegisterDevice(ctx, d, 20); err != nil {
			t.Fatal(err)
		}
		for i, id := range ids {
			m, err := hs.store.MessageByID(ctx, hs.ws, id, testNow.Unix())
			if err != nil {
				t.Fatal(err)
			}
			del := &store.Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: store.DeliverySkipped, Reason: "grouped", CreatedAt: testNow.Unix(), Grouped: i > 0}
			if err := hs.store.CreateDeliveries(ctx, []*store.Delivery{del}); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO delivery_groups (delivery_id, grouped) VALUES ($1, $2) ON CONFLICT (delivery_id) DO UPDATE SET grouped = excluded.grouped`, del.ID, min(i, 1)); err != nil {
				t.Fatal(err)
			}
		}
	}
	saved := func(j map[string]any) map[string]any {
		g, _ := j["grouping_24h"].(map[string]any)
		return g
	}
	want := func(name string, g map[string]any, repeats, n float64) {
		t.Helper()
		if g == nil || g["repeats"] != repeats || g["saved"] != n {
			t.Errorf("%s: grouping_24h %v, want %v repeats, %v saved", name, g, repeats, n)
		}
	}
	rec := hs.api(http.MethodGet, "/api/v1/admin/overview", "", admin)
	want("overview", saved(decode(t, rec.Body.Bytes())), 2, 4)
	want("the admin's topic", saved(hs.topicJSON(admin, "alerts")), 2, 4)
	want("ann's topic", saved(hs.topicJSON(annS, "alerts")), 2, 2)
	if g := saved(hs.topicJSON(patS, "alerts")); g != nil {
		t.Errorf("a sender who may not read it: %v", g)
	}
	var list []map[string]any
	if err := json.Unmarshal(hs.api(http.MethodGet, "/api/v1/topics", "", admin).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, j := range list {
		if j["grouping_24h"] != nil || j["grouping"] == nil {
			t.Errorf("the topic list: %v", j)
		}
	}
}
