// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"encoding/json"
	"flag"
	"net/http"
	"os"
	"testing"

	"github.com/homelabza/skirl/internal/diagnostics"
	"github.com/homelabza/skirl/internal/store"
)

// RC1, the owner's review of PR #31: Diagnostics' cards showed the run the
// wizard had stored, made before the first device and the first message,
// beside lists that showed the admin receiving and five deliveries. Here
// every scene stores a run first, then changes what Skirl holds, and the
// answers the page reads must agree: the checks (GET /admin/diagnostics)
// with the device list (/admin/devices), the delivery counts (Overview's
// /admin/overview) and the deliveries list (/admin/deliveries/recent).
// The answers are written to the web app's fixture, which
// web/src/routes/diagnosticsAgree.test.tsx renders as the page, Overview
// and the Admin count, comparing every place. The scenes are in
// diagnostics_scenes_test.go.

var updateStates = flag.Bool("update-states", false, "rewrite web/src/api/fixtures/diagnosticsStates.json from the scenes")

const statesFixture = "../../web/src/api/fixtures/diagnosticsStates.json"

// recorded is what the page reads, for one scene.
type recorded struct {
	Name        string          `json:"name"`
	Now         int64           `json:"now"`
	Diagnostics json.RawMessage `json:"diagnostics"`
	Devices     json.RawMessage `json:"devices"`
	Recent      json.RawMessage `json:"recent"`
	Overview    json.RawMessage `json:"overview"`
}

func TestDiagnosticsSaysWhatTheListsSay(t *testing.T) {
	var out []recorded
	for _, s := range scenes {
		t.Run(s.name, func(t *testing.T) {
			sc := newScene(t)
			s.build(sc)
			admin := sc.hs.adminSession()
			get := func(path string) []byte {
				t.Helper()
				rec := sc.hs.api(http.MethodGet, path, "", admin)
				if rec.Code != http.StatusOK {
					t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
				}
				return rec.Body.Bytes()
			}
			r := recorded{Name: s.name, Now: testNow.Unix(), Diagnostics: get("/api/v1/admin/diagnostics"), Devices: get("/api/v1/admin/devices"),
				Recent: get("/api/v1/admin/deliveries/recent"), Overview: steadyOverview(t, get("/api/v1/admin/overview"))}
			agree(t, r)
			out = append(out, r)
		})
	}
	if t.Failed() {
		return
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{
		"_":      "What Diagnostics reads in each scene of internal/api/diagnostics_agree_test.go, which writes it (go test ./internal/api -run DiagnosticsSaysWhatTheListsSay -update-states). web/src/routes/diagnosticsAgree.test.tsx renders each.",
		"scenes": out,
	}); err != nil {
		t.Fatal(err)
	}
	if *updateStates {
		if err := os.WriteFile(statesFixture, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(statesFixture)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, buf.Bytes()) {
		t.Errorf("%s is not what the scenes answer; run go test ./internal/api -run DiagnosticsSaysWhatTheListsSay -update-states", statesFixture)
	}
}

// steadyOverview drops the figures of the machine and the clock (size,
// uptime, version) from Overview's answer, so the fixture is the same on
// every run.
func steadyOverview(t *testing.T, b []byte) json.RawMessage {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"version", "commit", "built_at", "started_at", "uptime_seconds", "database_bytes"} {
		delete(m, k)
	}
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// agree compares the checks with the lists, as one function makes both.
func agree(t *testing.T, r recorded) {
	t.Helper()
	var diag struct {
		Last    *diagnostics.Run `json:"last"`
		Running bool             `json:"running"`
	}
	var devices diagnostics.Summary
	var recent []recentDeliveryJSON
	var overview struct {
		Devices       map[string]int `json:"devices"`
		Messages24h   int            `json:"messages_24h"`
		Deliveries24h map[string]int `json:"deliveries_24h"`
	}
	for _, x := range []struct {
		b []byte
		v any
	}{{r.Diagnostics, &diag}, {r.Devices, &devices}, {r.Recent, &recent}, {r.Overview, &overview}} {
		if err := json.Unmarshal(x.b, x.v); err != nil {
			t.Fatal(err)
		}
	}
	if diag.Last == nil || diag.Running {
		// A run under way would make the fixture differ from run to run.
		t.Fatalf("no run, or one under way: %s", r.Diagnostics)
	}
	checks := map[string]diagnostics.Check{}
	for _, c := range diag.Last.Checks {
		checks[c.ID] = c
	}
	if len(checks) != 9 {
		t.Fatalf("%d checks, want 9", len(checks))
	}

	// The devices checks count the device list.
	since := r.Now - 86400
	rows := map[string]int{}
	for _, row := range devices.Rows {
		if row.DeviceID == 0 {
			continue
		}
		rows["devices"]++
		if row.NeedsUpdate {
			rows["needs_update"]++
		}
		if row.Untied {
			rows["untied"]++
		}
		if row.Attention != "" {
			rows["needs_test"]++
		}
		if row.LastError != nil && row.LastError.At >= since {
			rows["handler_errors"]++
		}
	}
	dc, sc := checks["devices"].Counts, checks["device-sign-ins"].Counts
	for _, k := range []struct {
		name      string
		got, want int
	}{
		{"receiving", dc[store.DeviceReceiving], devices.ByState[store.DeviceReceiving]},
		{"waiting", dc[store.DeviceWaiting], devices.ByState[store.DeviceWaiting]},
		{"failing", dc[store.DeviceFailing], devices.ByState[store.DeviceFailing]},
		{"people", dc["people"], devices.People},
		{"not_receiving", dc["not_receiving"], devices.NotReceiving},
		{"devices", dc[store.DeviceReceiving] + dc[store.DeviceWaiting] + dc[store.DeviceFailing], rows["devices"]},
		{"needs_update", dc["needs_update"], rows["needs_update"]},
		{"needs_test", dc["needs_test"], rows["needs_test"]},
		{"handler_errors", dc["handler_errors"], rows["handler_errors"]},
		{"untied", sc["untied"], rows["untied"]},
	} {
		if k.got != k.want {
			t.Errorf("devices check %s = %d, the device list says %d", k.name, k.got, k.want)
		}
	}
	for _, s := range []string{store.DeviceReceiving, store.DeviceWaiting, store.DeviceFailing} {
		if overview.Devices[s] != devices.ByState[s] {
			t.Errorf("Overview counts %d devices %s, the device list %d", overview.Devices[s], s, devices.ByState[s])
		}
	}

	// The deliveries check counts what Overview counts, and what the
	// deliveries list shows of the day, with the tests it cannot show.
	ec, o := checks["deliveries"].Counts, overview.Deliveries24h
	for _, s := range []string{store.DeliveryQueued, store.DeliverySent, store.DeliveryReceived, store.DeliverySkipped} {
		if ec[s] != o[s] {
			t.Errorf("deliveries check %s = %d, Overview says %d", s, ec[s], o[s])
		}
	}
	if ec[store.DeliveryFailed]+ec["stopped"] != o[store.DeliveryFailed] {
		t.Errorf("deliveries check failed %d + stopped %d, Overview says %d failed", ec[store.DeliveryFailed], ec["stopped"], o[store.DeliveryFailed])
	}
	if ec["messages"] != overview.Messages24h {
		t.Errorf("deliveries check messages = %d, Overview says %d", ec["messages"], overview.Messages24h)
	}
	listed := map[string]int{}
	for _, m := range recent {
		if m.Time < since {
			continue
		}
		// A repeats group's row stands for all its deliveries (RC7): it
		// says how many went out, by status, besides what each device got.
		counts := m.Counts
		if m.Group != nil {
			counts = m.Deliveries
		}
		for k, n := range counts {
			listed[k] += n
		}
	}
	tried := func(c map[string]int) int {
		return c[store.DeliveryQueued] + c[store.DeliverySent] + c[store.DeliveryReceived] + c[store.DeliveryFailed]
	}
	if got, want := tried(ec)+ec["stopped"], tried(listed)+listed["stopped"]+ec["tests"]; got != want {
		t.Errorf("deliveries check: %d went out, the list shows %d and %d tests", got, tried(listed), ec["tests"])
	}
	if ec[store.DeliverySkipped] != listed[store.DeliverySkipped] {
		t.Errorf("deliveries check: %d skipped, the list shows %d", ec[store.DeliverySkipped], listed[store.DeliverySkipped])
	}
}
