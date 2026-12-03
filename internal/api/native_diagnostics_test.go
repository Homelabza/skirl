// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

func TestDiagnosticsRuns(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	rec := hs.api("POST", "/api/v1/admin/diagnostics/run", "", admin)
	var run struct {
		Last struct {
			At     int64 `json:"at"`
			Checks []struct {
				ID, Status string
			} `json:"checks"`
		} `json:"last"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &run); rec.Code != 200 || err != nil || len(run.Last.Checks) != 9 || run.Last.At != testNow.Unix() { // device-sign-ins and admin-sends (SEC3), requests (RC6): 9
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if got := hs.api("GET", "/api/v1/admin/diagnostics", "", admin).Body.String(); got != rec.Body.String() {
		t.Fatalf("last %s, want %s", got, rec.Body)
	}
	for range 5 {
		_ = hs.api("POST", "/api/v1/admin/diagnostics/run", "", admin)
	}
	rec = hs.api("POST", "/api/v1/admin/diagnostics/run", "", admin)
	assertError(t, rec, 429, 42970)
	if rec.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
}

// A user who only opened Skirl in Safari on an iPhone shows as not
// installed, with the reason.
func TestAdminDevicesShowWhoIsNotReceiving(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	admin := hs.adminSession()
	hs.member("sam", auth.NewUser{})
	hs.member("priya", auth.NewUser{})
	hs.member("lee", auth.NewUser{})
	sam, priya := hs.session("sam"), hs.session("priya")

	for _, bad := range []string{`{"platform":"Safari","installed":false,"push":"not_installed"}`,
		`{"platform":"Safari on iOS","installed":false,"push":"maybe"}`, `{"platform":"<b>x</b> on iOS","installed":false,"push":"on"}`} {
		assertError(t, hs.api("POST", "/api/v1/clients/seen", bad, sam), 400, 40073)
	}
	if rec := hs.api("POST", "/api/v1/clients/seen", `{"platform":"Safari on iOS","installed":false,"push":"not_installed"}`, sam); rec.Code != 204 {
		t.Fatalf("seen: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("POST", "/api/v1/clients/seen", `{"platform":"Chrome on Windows","installed":false,"push":"blocked"}`, admin); rec.Code != 204 {
		t.Fatalf("seen: %d %s", rec.Code, rec.Body)
	}
	d, _ := hs.register(priya, fake.URL+"/push/priya")

	var sum struct {
		Rows []struct {
			User, Label, State, Reason string
			DeviceID                   int64 `json:"device_id"`
		} `json:"rows"`
		Devices      int `json:"devices"`
		People       int `json:"people"`
		NotReceiving int `json:"not_receiving"`
	}
	rec := hs.api("GET", "/api/v1/admin/devices", "", admin)
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil || rec.Code != 200 {
		t.Fatalf("devices: %d %s", rec.Code, rec.Body)
	}
	if sum.People != 4 || sum.Devices != 1 || sum.NotReceiving != 4 || len(sum.Rows) != 4 {
		t.Fatalf("summary %s", rec.Body)
	}
	rows := map[string]int{}
	for i, r := range sum.Rows {
		rows[r.User] = i
	}
	if r := sum.Rows[rows["sam"]]; r.Label != "iPhone, Safari tab" || r.State != "not_installed" ||
		r.Reason != "iPhones only get notifications from the Home Screen app, not from a Safari tab." {
		t.Errorf("sam %+v", r)
	}
	if r := sum.Rows[rows["admin"]]; r.Label != "Chrome on Windows" || r.State != "blocked" || r.Reason != "Notifications are blocked in that browser." {
		t.Errorf("admin %+v", r)
	}
	if r := sum.Rows[rows["priya"]]; r.DeviceID != int64(d["id"].(float64)) || r.State != "waiting" {
		t.Errorf("priya %+v", r)
	}
	if r := sum.Rows[rows["lee"]]; r.State != "never" || r.Reason != "No sign-in yet." {
		t.Errorf("lee %+v", r)
	}

	// The admin can send priya's device a test; it is logged under priya.
	id := strconv.FormatInt(int64(d["id"].(float64)), 10)
	rec = hs.api("POST", "/api/v1/admin/devices/"+id+"/test", "", admin)
	if st := decode(t, rec.Body.Bytes())["status"]; rec.Code != 200 || (st != "queued" && st != "sent") {
		t.Fatalf("test: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.api("POST", "/api/v1/admin/devices/999/test", "", admin), 404, 40490)
	assertError(t, hs.api("POST", "/api/v1/admin/devices/x/test", "", admin), 404, 40490)
}

func TestRecentDeliveries(t *testing.T) {
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	admin := hs.adminSession()
	ann, _ := hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	hs.publish("ops", "first", nil)
	topic := mustTopic(t, hs, "ops")
	if err := hs.store.SetGrant(t.Context(), topic.ID, ann.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	hs.register(annS, fake.URL+"/push/a")
	_ = hs.api(http.MethodPatch, "/api/v1/topics/ops/subscription", `{"muted_until":253402300799}`, annS)
	m := hs.publish("ops", "muted one", nil)
	waitDeliveries(t, hs, annS, m["id"].(string), func(ds []map[string]any) bool { return len(ds) == 1 && ds[0]["status"] == "skipped" })

	var list []struct {
		ID, Topic   string
		Total       int
		Counts      map[string]int
		NotReceived []struct{ User, Device, Status, Reason string } `json:"not_received"`
	}
	rec := hs.api("GET", "/api/v1/admin/deliveries/recent", "", admin)
	// The newest first; "first" may have reached the device too (pushes
	// are sent in the background).
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) < 1 {
		t.Fatalf("recent: %d %s", rec.Code, rec.Body)
	}
	if r := list[0]; r.ID != m["id"] || r.Topic != "ops" || r.Total != 1 || r.Counts["skipped"] != 1 || len(r.NotReceived) != 1 ||
		r.NotReceived[0].User != "ann" || r.NotReceived[0].Device != "Chrome on Mac" || r.NotReceived[0].Reason != "muted" {
		t.Fatalf("row %+v", r)
	}
}
