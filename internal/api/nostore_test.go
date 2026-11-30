// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
)

// DEV2: no answer that carries anyone's data is kept by the browser or a
// proxy. Every /api/v1 answer, every ntfy answer (publish, poll, stream,
// account) and every file says Cache-Control: no-store, success or error;
// what is not anyone's data (the web app, the health check) is left as it
// was. Files too since SEC3 A1: with no Clear-Site-Data at sign-out, a
// message's picture kept by the browser would outlast it.
func TestAnswersCarryingDataAreNotStored(t *testing.T) {
	hs := newHarness(t)
	srv := hs.serve()
	hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	admin := hs.adminSession()
	hs.publish("ops", "db-01 root password is hunter2", nil)
	_, file := hs.upload("ops", pngHead, map[string]string{"Filename": "rack.png"})
	for _, c := range []struct {
		method, path, body string
		header             map[string]string
	}{
		{http.MethodGet, "/api/v1/auth/me", "", annS},
		{http.MethodGet, "/api/v1/messages", "", admin},
		{http.MethodGet, "/api/v1/topics", "", admin},
		{http.MethodGet, "/api/v1/topics/ops", "", admin},
		{http.MethodGet, "/api/v1/tokens", "", admin},
		{http.MethodGet, "/api/v1/users", "", admin},
		{http.MethodGet, "/api/v1/auth/sessions", "", annS},
		{http.MethodGet, "/api/v1/admin/settings", "", admin},
		{http.MethodGet, "/api/v1/setup/state", "", nil},
		{http.MethodGet, "/api/v1/auth/me", "", nil}, // 401
		{http.MethodGet, "/api/v1/users", "", annS},  // 403
		{http.MethodPost, "/api/v1/auth/login", `{"username":"ann","password":"ann-password"}`, nil},
		{http.MethodGet, "/ops/json?poll=1", "", nil}, // the admin token
		{http.MethodGet, "/ops/sse?poll=1", "", nil},
		{http.MethodGet, "/v1/account", "", nil},
		{http.MethodPost, "/ops", "another", nil},
		{http.MethodGet, "/ops/json?poll=1", "", map[string]string{"Authorization": ""}}, // 403
		{http.MethodGet, file, "", map[string]string{"Authorization": ""}},
		{http.MethodHead, file, "", map[string]string{"Authorization": ""}},
		{http.MethodGet, file, "", map[string]string{"Authorization": "", "Range": "bytes=0-3"}},
	} {
		rec := hs.do(c.method, c.path, c.body, c.header)
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s %s (%d): Cache-Control %q, want no-store", c.method, c.path, rec.Code, got)
		}
	}
	// A stream says so as it opens.
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/ops/json", nil)
	req.Header.Set("Authorization", "Bearer "+hs.adminToken)
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("the ntfy stream: Cache-Control %q", got)
	}
	// The web app and the health check are nobody's data: no no-store.
	for _, path := range []string{"/inbox", "/v1/health"} {
		rec := hs.do(http.MethodGet, path, "", map[string]string{"Accept": "text/html"})
		if strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Errorf("%s: %q", path, rec.Header().Get("Cache-Control"))
		}
	}
	// Signing out sends no Clear-Site-Data (SEC3 A1): browsers hold the
	// answer back until they have cleared, and Chromium walks its whole
	// cache for "cache", minutes on a big profile. Ending this session from
	// the sessions list is signing out too.
	if rec := hs.api(http.MethodPost, "/api/v1/auth/logout", "", annS); rec.Code != http.StatusNoContent || rec.Header().Values("Clear-Site-Data") != nil {
		t.Errorf("logout: %d, Clear-Site-Data %q", rec.Code, rec.Header().Values("Clear-Site-Data"))
	}
	other := hs.session("ann")
	rows := hs.api(http.MethodGet, "/api/v1/auth/sessions", "", other)
	var list []struct {
		ID      string `json:"id"`
		Current bool   `json:"current"`
	}
	if err := json.Unmarshal(rows.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, row := range list {
		if row.Current {
			rec := hs.api(http.MethodDelete, "/api/v1/auth/sessions/"+row.ID, "", other)
			if rec.Code != http.StatusNoContent || rec.Header().Values("Clear-Site-Data") != nil {
				t.Errorf("ending this session: %d, Clear-Site-Data %q", rec.Code, rec.Header().Values("Clear-Site-Data"))
			}
		}
	}
}
