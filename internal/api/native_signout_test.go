// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
)

// docs/specs/T3.md, item 3: turning proxy mode off signs out everyone on
// HTTPS through the proxy (their __Host- cookie is no longer read), apart
// from the admin who did it. That stays; the app asks first, with how many
// people are signed in, which Overview's answer gives.
func TestProxyOffSignsOutHTTPSAndOverviewCountsSessions(t *testing.T) {
	hs := newHarness(t)
	through := func(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr, req.Host = "172.18.0.5:41000", "notify.example.com"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Content-Type", "application/json")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		hs.mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := hs.api(http.MethodPut, "/api/v1/setup/proxy", `{"enabled":true,"trusted":["172.16.0.0/12"]}`, hs.adminSession()); rec.Code != 200 {
		t.Fatalf("proxy on: %d", rec.Code)
	}
	hs.member("ann", auth.NewUser{})
	bob, _ := hs.member("bob", auth.NewUser{})
	signIn := func(user string) *http.Cookie {
		ck := sessionFrom(t, through(http.MethodPost, "/api/v1/auth/login", `{"username":"`+user+`","password":"`+user+`-password"}`))
		if ck.Name != httpsSessionCookie {
			t.Fatalf("%s over https got %s", user, ck.Name)
		}
		return ck
	}
	admin, ann := signIn("admin"), signIn("ann")
	signIn("ann") // a second browser of ann's
	// bob signed in, then disabled: not counted.
	signIn("bob")
	if rec := hs.api(http.MethodPatch, "/api/v1/users/"+strconv.FormatInt(bob.ID, 10), `{"disabled":true}`, hs.adminSession()); rec.Code != 200 {
		t.Fatalf("disable bob: %d %s", rec.Code, rec.Body)
	}

	o := decode(t, through(http.MethodGet, "/api/v1/admin/overview", "", admin).Body.Bytes())
	// admin (this browser and the two hs.adminSession() sign-ins) and ann (two browsers).
	if got, _ := o["signed_in"].(map[string]any); got == nil || got["people"] != float64(2) || got["sessions"] != float64(5) {
		t.Fatalf("signed_in %v", o["signed_in"])
	}
	assertError(t, through(http.MethodGet, "/api/v1/admin/overview", "", ann), 403, 40301)

	rec := through(http.MethodPut, "/api/v1/setup/proxy", `{"enabled":false,"trusted":["172.16.0.0/12"]}`, admin)
	if rec.Code != 200 {
		t.Fatalf("proxy off: %d", rec.Code)
	}
	if me := through(http.MethodGet, "/api/v1/auth/me", "", ann); me.Code != 401 {
		t.Fatalf("ann after proxy off: %d, want 401 (signed out)", me.Code)
	}
	var moved *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == plainSessionCookie && c.Value != "" {
			moved = c
		}
	}
	if moved == nil || moved.Value != admin.Value {
		t.Fatalf("the admin's session did not move: %v", rec.Result().Cookies())
	}
	if me := through(http.MethodGet, "/api/v1/auth/me", "", moved); me.Code != 200 {
		t.Fatalf("the admin who did it: %d", me.Code)
	}
}
