// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
)

// docs/specs/T4.md, item 5: a test notification counts as a notification.
// On a quiet server, with only a test sent, the Deliveries check says it
// was sent, Overview counts it, and the delivery log lists it (with no
// message or topic), so the check's link to the log shows what it counted.
func TestATestNotificationCountsAsANotification(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	admin := hs.adminSession()
	if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"ops"}`, admin); rec.Code != 201 {
		t.Fatalf("topic: %d", rec.Code)
	}
	hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	d, _ := hs.register(annS, fake.URL+"/push/a")
	id := fmt.Sprint(int64(d["id"].(float64)))
	if rec := hs.api(http.MethodPost, "/api/v1/devices/"+id+"/test", "", annS); rec.Code != 200 {
		t.Fatalf("test: %d %s", rec.Code, rec.Body)
	}

	type row struct {
		Test      bool   `json:"test"`
		MessageID string `json:"message_id"`
		Topic     string `json:"topic"`
		User      string `json:"user"`
		Status    string `json:"status"`
	}
	var page struct{ Rows []row }
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := json.Unmarshal(hs.api(http.MethodGet, "/api/v1/admin/deliveries", "", admin).Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Rows) == 1 && page.Rows[0].Status == "sent" || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(page.Rows) != 1 || page.Rows[0] != (row{Test: true, User: "ann", Status: "sent"}) {
		t.Fatalf("log %+v", page.Rows)
	}
	if rows := decode(t, hs.api(http.MethodGet, "/api/v1/admin/deliveries?topic=ops", "", admin).Body.Bytes())["rows"].([]any); len(rows) != 0 {
		t.Errorf("a topic's lines include the test: %v", rows)
	}
	if o := decode(t, hs.api(http.MethodGet, "/api/v1/admin/overview", "", admin).Body.Bytes()); o["deliveries_24h"].(map[string]any)["sent"] != float64(1) {
		t.Errorf("overview %v", o["deliveries_24h"])
	}
	var run struct {
		Last struct {
			Checks []struct{ ID, Status, Found string } `json:"checks"`
		} `json:"last"`
	}
	if err := json.Unmarshal(hs.api(http.MethodPost, "/api/v1/admin/diagnostics/run", "", admin).Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	for _, c := range run.Last.Checks {
		if c.ID == "deliveries" && (c.Status != "pass" || c.Found != "In the last 24 hours 1 notification was sent: 1 not confirmed yet. None failed.") {
			t.Errorf("check %+v", c)
		}
	}
}
