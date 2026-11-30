// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"crypto/tls"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
)

// api sends a /api/v1 request without the harness's admin token unless the
// header map brings its own Authorization; "Cookie" passes through.
func (hs *harness) api(method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	hs.t.Helper()
	h := map[string]string{"Authorization": ""}
	for k, v := range header {
		h[k] = v
	}
	if body != "" {
		h["Content-Type"] = "application/json"
	}
	return hs.do(method, path, body, h)
}

// sessionFrom returns the session cookie a response set.
func sessionFrom(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == httpsSessionCookie || c.Name == plainSessionCookie {
			return c
		}
	}
	t.Fatalf("no session cookie in %v", rec.Header())
	return nil
}

func cookie(c *http.Cookie) map[string]string {
	return map[string]string{"Cookie": c.Name + "=" + c.Value}
}

func (hs *harness) login(user, pass string) *http.Cookie {
	hs.t.Helper()
	rec := hs.api(http.MethodPost, "/api/v1/auth/login", `{"username":"`+user+`","password":"`+pass+`"}`, nil)
	if rec.Code != 200 {
		hs.t.Fatalf("login %s: %d %s", user, rec.Code, rec.Body)
	}
	return sessionFrom(hs.t, rec)
}

// session signs in a user made by hs.member (password <name>-password).
func (hs *harness) session(name string) map[string]string {
	hs.t.Helper()
	return cookie(hs.login(name, name+"-password"))
}

func (hs *harness) adminSession() map[string]string {
	hs.t.Helper()
	return cookie(hs.login("admin", "admin-password"))
}

func TestSetupFirstAdmin(t *testing.T) {
	hs := newBareHarness(t)
	if rec := hs.api(http.MethodGet, "/api/v1/setup/state", "", nil); rec.Body.String() != `{"needs_admin":true,"token_required":false,"completed":false}`+"\n" {
		t.Fatalf("state %s", rec.Body)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/setup/admin", `{"username":"ops","password":"short"}`, nil), 400, 40091)
	assertError(t, hs.api(http.MethodPost, "/api/v1/setup/admin", `{"username":"-ops","password":"long-enough"}`, nil), 400, 40046)
	assertError(t, hs.api(http.MethodPost, "/api/v1/setup/admin", `{"username":"ops","password":"long-enough","extra":1}`, nil), 400, 40024)
	rec := hs.api(http.MethodPost, "/api/v1/setup/admin", `{"username":"Ops","password":"long-enough","display_name":"Ops"}`, nil)
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"username":"ops"`) || !strings.Contains(rec.Body.String(), `"role":"admin"`) {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
	c := sessionFrom(t, rec) // httptest requests are plain HTTP
	if c.Name != plainSessionCookie || c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 30*24*3600 {
		t.Fatalf("cookie %+v", c)
	}
	if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", cookie(c)); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ops"`) {
		t.Fatalf("me after setup: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api(http.MethodGet, "/api/v1/setup/state", "", nil); rec.Body.String() != `{"needs_admin":false,"token_required":false,"completed":false}`+"\n" {
		t.Fatalf("state %s", rec.Body)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/setup/admin", `{"username":"late","password":"long-enough"}`, nil), 409, 40990)
}

func TestSetupToken(t *testing.T) {
	hs := newBareHarness(t, withLimits(ratelimit.DefaultConfig()))
	hs.h.setupHash = auth.HashSetupToken("let-me-in")
	if rec := hs.api(http.MethodGet, "/api/v1/setup/state", "", nil); rec.Body.String() != `{"needs_admin":true,"token_required":true,"completed":false}`+"\n" {
		t.Fatalf("state %s", rec.Body)
	}
	body := `{"username":"ops","password":"long-enough"}`
	assertError(t, hs.api(http.MethodPost, "/api/v1/setup/admin", body, nil), 403, 40301)
	assertError(t, hs.api(http.MethodPost, "/api/v1/setup/admin", body, map[string]string{"X-Setup-Token": "let-me-out"}), 403, 40301)
	for range 8 {
		hs.api(http.MethodPost, "/api/v1/setup/admin", body, map[string]string{"X-Setup-Token": "guess"})
	}
	// Ten wrong tokens: the address is now refused, even with the right one.
	assertError(t, hs.api(http.MethodPost, "/api/v1/setup/admin", body, map[string]string{"X-Setup-Token": "let-me-in"}), 429, 42909)

	hs = newBareHarness(t)
	hs.h.setupHash = auth.HashSetupToken("let-me-in")
	if rec := hs.api(http.MethodPost, "/api/v1/setup/admin", body, map[string]string{"X-Setup-Token": "let-me-in"}); rec.Code != 201 {
		t.Fatalf("right token: %d %s", rec.Code, rec.Body)
	}
}

func TestLoginMeLogout(t *testing.T) {
	hs := newHarness(t)
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"nope-nope"}`, nil), 401, 40101)
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/login", `{"username":"nobody","password":"nope-nope"}`, nil), 401, 40101)
	assertError(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", nil), 401, 40101)
	c := hs.login("admin", "admin-password")
	if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", cookie(c)); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"username":"admin"`) {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	// Tokens may ask who they are.
	if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", bearer(hs.adminToken)); rec.Code != 200 {
		t.Fatalf("me with a token: %d", rec.Code)
	}
	// A browser-style cross-site logout is refused...
	h := cookie(c)
	h["Sec-Fetch-Site"] = "cross-site"
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/logout", "", h), 403, 40390)
	// ...a same-origin one ends the session.
	h["Sec-Fetch-Site"] = "same-origin"
	rec := hs.api(http.MethodPost, "/api/v1/auth/logout", "", h)
	if rec.Code != 204 || sessionFrom(t, rec).MaxAge >= 0 {
		t.Fatalf("logout: %d %v", rec.Code, rec.Header())
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", cookie(c)), 401, 40101)
}

// Plain HTTP gets skirl_session without Secure, on any host; HTTPS gets
// __Host-skirl_session. X-Forwarded-Proto counts only with --behind-proxy
// and only from a trusted proxy.
func TestSessionCookieFollowsTheScheme(t *testing.T) {
	var logs bytes.Buffer
	hs := newHarness(t, withLog(slog.New(slog.NewTextHandler(&logs, nil))))
	trusted := ratelimit.Proxy{Enabled: true, Trusted: ratelimit.PrivateRanges()}
	cases := []struct {
		name   string
		host   string
		remote string
		tls    bool
		xfp    string
		proxy  ratelimit.Proxy
		want   string
	}{
		{"plain HTTP, loopback", "localhost:8080", "127.0.0.1:1", false, "", ratelimit.Proxy{}, plainSessionCookie},
		{"plain HTTP, LAN", "192.168.1.5:8080", "192.168.1.9:1", false, "", ratelimit.Proxy{}, plainSessionCookie},
		{"plain HTTP, public name", "skirl.example", "203.0.113.4:1", false, "", ratelimit.Proxy{}, plainSessionCookie},
		{"TLS", "skirl.example", "203.0.113.4:1", true, "", ratelimit.Proxy{}, httpsSessionCookie},
		{"TLS on localhost", "localhost:8443", "127.0.0.1:1", true, "", ratelimit.Proxy{}, httpsSessionCookie},
		{"forwarded https, trusted proxy", "skirl.example", "127.0.0.1:1", false, "https", trusted, httpsSessionCookie},
		{"forwarded https, no --behind-proxy", "skirl.example", "127.0.0.1:1", false, "https", ratelimit.Proxy{}, plainSessionCookie},
		{"forwarded https, untrusted connection", "skirl.example", "203.0.113.4:1", false, "https", trusted, plainSessionCookie},
		{"forwarded http, trusted proxy", "skirl.example", "127.0.0.1:1", false, "http", trusted, plainSessionCookie},
	}
	for _, c := range cases {
		hs.setProxy(c.proxy)
		request := func(method, path, body string) *http.Request {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Host, r.RemoteAddr = c.host, c.remote
			if c.tls {
				r.TLS = &tls.ConnectionState{}
			}
			if c.xfp != "" {
				r.Header.Set("X-Forwarded-Proto", c.xfp)
			}
			return r
		}
		rec := httptest.NewRecorder()
		hs.mux.ServeHTTP(rec, request(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"admin-password"}`))
		got := sessionFrom(t, rec)
		if got.Name != c.want || got.Secure != (c.want == httpsSessionCookie) {
			t.Errorf("%s: cookie %s secure=%v, want %s", c.name, got.Name, got.Secure, c.want)
			continue
		}
		// That cookie works for this scheme; the other scheme's name is not read.
		other := httpsSessionCookie
		if c.want == httpsSessionCookie {
			other = plainSessionCookie
		}
		for name, wantCode := range map[string]int{c.want: 200, other: 401} {
			me := request(http.MethodGet, "/api/v1/auth/me", "")
			me.AddCookie(&http.Cookie{Name: name, Value: got.Value})
			rec = httptest.NewRecorder()
			hs.mux.ServeHTTP(rec, me)
			if rec.Code != wantCode {
				t.Errorf("%s: %s cookie gave %d, want %d", c.name, name, rec.Code, wantCode)
			}
		}
	}
	if n := strings.Count(logs.String(), "sent over plain HTTP"); n != 1 {
		t.Fatalf("plain-HTTP warning logged %d times, want once:\n%s", n, logs.String())
	}
}

func TestChangePassword(t *testing.T) {
	hs := newHarness(t)
	keep := hs.login("admin", "admin-password")
	other := hs.login("admin", "admin-password")
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/password", `{"current":"wrong-one","new":"brand-new-pw"}`, cookie(keep)), 401, 40101)
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/password", `{"current":"admin-password","new":"short"}`, cookie(keep)), 400, 40091)
	if rec := hs.api(http.MethodPost, "/api/v1/auth/password", `{"current":"admin-password","new":"brand-new-pw"}`, cookie(keep)); rec.Code != 200 {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", cookie(keep)); rec.Code != 200 {
		t.Fatal("the session that changed the password was ended")
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/auth/me", "", cookie(other)), 401, 40101)
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"admin-password"}`, nil), 401, 40101)
	hs.login("admin", "brand-new-pw")
}

func TestCrossOriginProtection(t *testing.T) {
	hs := newHarness(t)
	login := `{"username":"admin","password":"admin-password"}`
	for name, h := range map[string]map[string]string{
		"Sec-Fetch-Site cross-site": {"Sec-Fetch-Site": "cross-site"},
		"Sec-Fetch-Site same-site":  {"Sec-Fetch-Site": "same-site"},
		"Origin of another host":    {"Origin": "https://evil.example"},
	} {
		rec := hs.api(http.MethodPost, "/api/v1/auth/login", login, h)
		assertError(t, rec, 403, 40390)
		if rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: CORS header on /api/v1", name)
		}
	}
	for name, h := range map[string]map[string]string{
		"no browser headers (curl)": nil,
		"same-origin":               {"Sec-Fetch-Site": "same-origin"},
		"Origin of this host":       {"Origin": "http://example.com"},
	} {
		if rec := hs.api(http.MethodPost, "/api/v1/auth/login", login, h); rec.Code != 200 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Safe methods are not checked, and get no CORS header either.
	rec := hs.api(http.MethodGet, "/api/v1/setup/state", "", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("GET cross-site: %d %v", rec.Code, rec.Header())
	}
	// The same cross-site POST to an ntfy route works with a token.
	h := bearer(hs.adminToken)
	h["Origin"], h["Sec-Fetch-Site"] = "https://elsewhere.example", "cross-site"
	if rec := hs.do(http.MethodPost, "/t", "hi", h); rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("cross-site ntfy publish: %d %v", rec.Code, rec.Header())
	}
}

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	hs := newHarness(t)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		assertError(t, hs.api(method, "/api/v1/nothing/here", "", nil), 404, 40490)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/users/abc", "", hs.adminSession()), 404, 40490)
	// Two segments look like an ntfy update; "api" is a reserved topic name.
	assertError(t, hs.api(http.MethodPost, "/api/v1", "", bearer(hs.adminToken)), 400, 40010)
}

// Tokens may call GET /auth/me and GET /topics(/{name}); everything else
// on /api/v1 except login, logout and setup needs a session: a token gets
// 403 there, even an admin's full one.
func TestTokensGetOnlyReadsOnAPIv1(t *testing.T) {
	hs := newHarness(t)
	hs.publish("t", "x", nil)
	scoped, _, _ := hs.h.auth.CreateToken(t.Context(), auth.NewToken{UserID: hs.admin.ID, Name: "s", Topic: "t", Read: true, Publish: true})
	userPath := "/api/v1/users/1"
	sessionOnly := []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/auth/password", `{"current":"admin-password","new":"brand-new-pw"}`},
		{http.MethodGet, "/api/v1/users", ""},
		{http.MethodPost, "/api/v1/users", `{"username":"x","password":"long-enough"}`},
		{http.MethodGet, userPath, ""},
		{http.MethodPatch, userPath, `{"display_name":"x"}`},
		{http.MethodDelete, userPath, ""},
		{http.MethodPatch, "/api/v1/topics/t", `{"visibility":"public"}`},
		{http.MethodPut, "/api/v1/topics/t/access/admin", `{"can_read":true}`},
		{http.MethodDelete, "/api/v1/topics/t/access/admin", ""},
		{http.MethodGet, "/api/v1/tokens", ""},
		{http.MethodPost, "/api/v1/tokens", `{"name":"x","can_read":true,"password":"admin-password"}`},
		{http.MethodDelete, "/api/v1/tokens/1", ""},
	}
	for _, tok := range []string{hs.adminToken, scoped} {
		for _, path := range []string{"/api/v1/auth/me", "/api/v1/topics", "/api/v1/topics/t"} {
			if rec := hs.api(http.MethodGet, path, "", bearer(tok)); rec.Code != 200 {
				t.Errorf("token GET %s: %d %s", path, rec.Code, rec.Body)
			}
		}
		for _, r := range sessionOnly {
			assertError(t, hs.api(r.method, r.path, r.body, bearer(tok)), 403, 40301)
		}
	}
	for _, r := range sessionOnly {
		assertError(t, hs.api(r.method, r.path, r.body, nil), 401, 40101)
	}
	// A bearer token next to a valid cookie still counts as a token.
	both := hs.adminSession()
	both["Authorization"] = "Bearer " + hs.adminToken
	assertError(t, hs.api(http.MethodGet, "/api/v1/users", "", both), 403, 40301)
	// With the admin's session the same requests get through (or fail for
	// their own reasons, never 401/403).
	admin := hs.adminSession()
	for _, r := range sessionOnly[1:] { // not the password change, which would end the session's peers
		if rec := hs.api(r.method, r.path, r.body, admin); rec.Code == 401 || rec.Code == 403 {
			t.Errorf("session %s %s: %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
}
