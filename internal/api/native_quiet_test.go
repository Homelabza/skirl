// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
)

func TestQuietHoursAPI(t *testing.T) {
	hs := newHarness(t)
	hs.member("ann", auth.NewUser{})
	ann := hs.session("ann")
	got := decode(t, hs.api(http.MethodGet, "/api/v1/push/quiet-hours", "", ann).Body.Bytes())
	if got["enabled"] != false || got["from"] != "22:00" || got["to"] != "07:00" || len(got["days"].([]any)) != 7 || got["min_priority"] != float64(5) || got["timezone"] != "" {
		t.Fatalf("defaults %v", got)
	}
	body := `{"enabled":true,"from":"23:30","to":"06:15","days":[1,2,3,4,5],"timezone":"America/New_York","min_priority":4}`
	rec := hs.api(http.MethodPut, "/api/v1/push/quiet-hours", body, ann)
	if rec.Code != 200 {
		t.Fatalf("put %d %s", rec.Code, rec.Body)
	}
	if b := hs.api(http.MethodGet, "/api/v1/push/quiet-hours", "", ann).Body.String(); b != `{"enabled":true,"from":"23:30","to":"06:15","days":[1,2,3,4,5],"timezone":"America/New_York","min_priority":4}`+"\n" {
		t.Fatalf("stored %s", b)
	}
	// Each user has their own.
	if b := decode(t, hs.api(http.MethodGet, "/api/v1/push/quiet-hours", "", hs.adminSession()).Body.Bytes()); b["enabled"] != false {
		t.Fatalf("admin's %v", b)
	}
	for _, bad := range []string{
		`{"enabled":true,"from":"25:00","to":"06:00","days":[1],"timezone":"UTC","min_priority":5}`,
		`{"enabled":true,"from":"7:00","to":"06:00","days":[1],"timezone":"UTC","min_priority":5}`,
		`{"enabled":true,"from":"22:00","to":"06:00","days":[7],"timezone":"UTC","min_priority":5}`,
		`{"enabled":true,"from":"22:00","to":"06:00","days":[],"timezone":"UTC","min_priority":5}`,
		`{"enabled":true,"from":"22:00","to":"06:00","days":[1],"timezone":"Mars/Olympus","min_priority":5}`,
		`{"enabled":true,"from":"22:00","to":"06:00","days":[1],"timezone":"","min_priority":5}`,
		`{"enabled":true,"from":"22:00","to":"06:00","days":[1],"timezone":"Local","min_priority":5}`,
		`{"enabled":true,"from":"22:00","to":"06:00","days":[1],"timezone":"UTC","min_priority":0}`,
		`{"enabled":true,"from":"22:00","to":"06:00","days":[1],"timezone":"UTC","min_priority":5,"extra":1}`,
	} {
		rec := hs.api(http.MethodPut, "/api/v1/push/quiet-hours", bad, ann)
		if rec.Code != 400 {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}
	// Off, it may be saved without a zone.
	if rec := hs.api(http.MethodPut, "/api/v1/push/quiet-hours", `{"enabled":false,"from":"22:00","to":"07:00","days":[],"timezone":"","min_priority":5}`, ann); rec.Code != 200 {
		t.Fatalf("off: %d %s", rec.Code, rec.Body)
	}
	// Signed out, or with a token: refused.
	if rec := hs.api(http.MethodGet, "/api/v1/push/quiet-hours", "", nil); rec.Code != 401 {
		t.Fatalf("signed out: %d", rec.Code)
	}
}
