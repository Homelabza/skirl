// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/settings"
)

// setupRoutes are every M5 route an admin's session alone may use.
var setupRoutes = []struct{ method, path, body string }{
	{"GET", "/api/v1/setup/probe", ""},
	{"GET", "/api/v1/setup/sse", ""},
	{"GET", "/api/v1/setup/ws", ""},
	{"PUT", "/api/v1/setup/address", `{"base_url":"https://notify.example.com"}`},
	{"PUT", "/api/v1/setup/proxy", `{"enabled":true,"trusted":["10.0.0.0/8"]}`},
	{"POST", "/api/v1/setup/skip", `{"check":"stream"}`},
	{"POST", "/api/v1/setup/complete", ""},
	{"GET", "/api/v1/setup/qr.svg", ""},
	{"POST", "/api/v1/admin/diagnostics/run", ""},
	{"GET", "/api/v1/admin/diagnostics", ""},
	{"GET", "/api/v1/admin/devices", ""},
	{"POST", "/api/v1/admin/devices/1/test", ""},
	{"GET", "/api/v1/admin/deliveries/recent", ""},
}

func TestSetupRoutesAreForAdminsOnly(t *testing.T) {
	hs := newHarness(t)
	_, memberToken := hs.member("sam", auth.NewUser{})
	member := hs.session("sam")
	for _, rt := range setupRoutes {
		assertError(t, hs.api(rt.method, rt.path, rt.body, nil), 401, 40101)
		assertError(t, hs.api(rt.method, rt.path, rt.body, member), 403, 40301)
		assertError(t, hs.api(rt.method, rt.path, rt.body, map[string]string{"Authorization": "Bearer " + memberToken}), 403, 40301)
		// Not even the admin's token: these need a browser session.
		assertError(t, hs.api(rt.method, rt.path, rt.body, map[string]string{"Authorization": "Bearer " + hs.adminToken}), 403, 40301)
	}
	// clients/seen is for any signed-in browser.
	assertError(t, hs.api("POST", "/api/v1/clients/seen", `{"platform":"Safari on iOS","installed":false,"push":"not_installed"}`, nil), 401, 40101)
	if rec := hs.api("POST", "/api/v1/clients/seen", `{"platform":"Safari on iOS","installed":false,"push":"not_installed"}`, member); rec.Code != 204 {
		t.Fatalf("member's report: %d %s", rec.Code, rec.Body)
	}
}

func TestSetupStateAndSettings(t *testing.T) {
	on := true
	hs := newHarness(t)
	admin := hs.adminSession()
	hs.member("sam", auth.NewUser{})

	public := decode(t, hs.api("GET", "/api/v1/setup/state", "", nil).Body.Bytes())
	member := decode(t, hs.api("GET", "/api/v1/setup/state", "", hs.session("sam")).Body.Bytes())
	for _, m := range []map[string]any{public, member} {
		if _, ok := m["settings"]; ok || m["step"] != nil || m["completed"] != false {
			t.Fatalf("non-admin sees %v", m)
		}
	}
	st := decode(t, hs.api("GET", "/api/v1/setup/state", "", admin).Body.Bytes())
	s := st["settings"].(map[string]any)
	if st["step"] != float64(2) || s["base_url"].(map[string]any)["value"] != "" || s["proxy_enabled"].(map[string]any)["value"] != false ||
		len(s["proxy_trusted"].(map[string]any)["value"].([]any)) != 2 { // this machine only: 127.0.0.0/8, ::1
		t.Fatalf("admin state %v", st)
	}

	rec := hs.api("PUT", "/api/v1/setup/address", `{"base_url":"https://Notify.Example.com/"}`, admin)
	if rec.Code != 200 || decode(t, rec.Body.Bytes())["base_url"].(map[string]any)["value"] != "https://notify.example.com" {
		t.Fatalf("address: %d %s", rec.Code, rec.Body)
	}
	if st := decode(t, hs.api("GET", "/api/v1/setup/state", "", admin).Body.Bytes()); st["step"] != float64(3) {
		t.Fatalf("after the address: %v", st)
	}
	// The address itself, for anyone signed in (the topic snippets); not
	// for visitors who are not.
	if st := decode(t, hs.api("GET", "/api/v1/setup/state", "", hs.session("sam")).Body.Bytes()); st["base_url"] != "https://notify.example.com" {
		t.Fatalf("member: %v", st)
	}
	if st := decode(t, hs.api("GET", "/api/v1/setup/state", "", nil).Body.Bytes()); st["base_url"] != nil {
		t.Fatalf("signed out: %v", st)
	}
	for _, bad := range []string{`{"base_url":"notify.example.com"}`, `{"base_url":"https://x.example/skirl"}`, `{"base_url":"https://u:p@x.example"}`, `{"base_url":"ftp://x"}`} {
		assertError(t, hs.api("PUT", "/api/v1/setup/address", bad, admin), 400, 40070)
	}
	assertError(t, hs.api("PUT", "/api/v1/setup/address", `{"base_url":"https://x.example","extra":1}`, admin), 400, 40024)

	// Proxy: a public address needs confirmation; bad entries are refused.
	assertError(t, hs.api("PUT", "/api/v1/setup/proxy", `{"enabled":true,"trusted":["203.0.113.9"]}`, admin), 409, 40971)
	if rec := hs.api("PUT", "/api/v1/setup/proxy", `{"enabled":true,"trusted":["203.0.113.9"],"confirm_public":true}`, admin); rec.Code != 200 {
		t.Fatalf("confirmed: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.api("PUT", "/api/v1/setup/proxy", `{"enabled":true,"trusted":["not an address"]}`, admin), 400, 40071)

	// Skip and complete.
	assertError(t, hs.api("POST", "/api/v1/setup/skip", `{"check":"rm -rf"}`, admin), 400, 40072)
	_ = hs.api("POST", "/api/v1/setup/skip", `{"check":"stream"}`, admin)
	rec = hs.api("POST", "/api/v1/setup/complete", "", admin)
	if s := decode(t, rec.Body.Bytes()); rec.Code != 200 || s["completed_at"] != float64(testNow.Unix()) || s["skipped"].([]any)[0] != "stream" {
		t.Fatalf("complete: %d %s", rec.Code, rec.Body)
	}
	if st := decode(t, hs.api("GET", "/api/v1/setup/state", "", nil).Body.Bytes()); st["completed"] != true {
		t.Fatalf("public state after completing: %v", st)
	}

	// Given on the command line: shown as locked and refused.
	flag, _ := url.Parse("https://flag.example")
	locked := newHarness(t, withOverrides(settings.Overrides{BaseURL: flag, ProxyEnabled: &on}))
	la := locked.adminSession()
	st = decode(t, locked.api("GET", "/api/v1/setup/state", "", la).Body.Bytes())
	s = st["settings"].(map[string]any)
	if s["base_url"].(map[string]any)["locked"] != true || s["base_url"].(map[string]any)["value"] != "https://flag.example" ||
		s["proxy_enabled"].(map[string]any)["locked"] != true || s["proxy_trusted"].(map[string]any)["locked"] != false || st["step"] != float64(3) {
		t.Fatalf("locked state %v", st)
	}
	assertError(t, locked.api("PUT", "/api/v1/setup/address", `{"base_url":"https://other.example"}`, la), 409, 40970)
	assertError(t, locked.api("PUT", "/api/v1/setup/proxy", `{"enabled":false,"trusted":["10.0.0.0/8"]}`, la), 409, 40970)
}

func TestProbe(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	probe := func(remote string, header map[string]string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/setup/probe", nil)
		req.RemoteAddr, req.Host = remote, "skirl:8080"
		req.Header.Set("Cookie", admin["Cookie"])
		for k, v := range header {
			req.Header.Add(k, v)
		}
		rec := httptest.NewRecorder()
		hs.mux.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("probe: %d %s", rec.Code, rec.Body)
		}
		return decode(t, rec.Body.Bytes())
	}
	p := probe("172.18.0.5:41000", map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Proto": "https",
		"X-Forwarded-Host": "notify.example.com", "X-Forwarded-Port": "443", "X-Forwarded-Server": "traefik-1", "X-Real-Ip": "203.0.113.9",
		"Via": "1.1 Caddy", "Cf-Ray": "8d1c-AMS"})
	f := p["forwarded"].(map[string]any)
	if p["remote"] != "172.18.0.5" || p["remote_kind"] != "private" || p["scheme_seen"] != "http" || p["host_seen"] != "skirl:8080" ||
		f["for"] != "203.0.113.9" || f["proto"] != "https" || f["host"] != "notify.example.com" || f["port"] != "443" ||
		f["server"] != "traefik-1" || f["real_ip"] != "203.0.113.9" || f["via"] != "1.1 Caddy" || f["cf"] != true ||
		p["proxy_enabled"] != false || p["proxy_trusts_remote"] != false || p["visitor"] != "172.18.0.5" || p["server_time"] != float64(testNow.Unix()) {
		t.Fatalf("probe %v", p)
	}
	if p := probe("127.0.0.1:1", nil); p["remote_kind"] != "loopback" || p["forwarded"].(map[string]any)["cf"] != false {
		t.Fatalf("loopback %v", p)
	}
	if p := probe("203.0.113.4:1", nil); p["remote_kind"] != "public" || p["proxy_trusts_remote"] != false {
		t.Fatalf("public %v", p)
	}

	// Hostile values come back capped and without control characters.
	hostile := "evil\x1b[31m\u202Eexe.\u0007" + strings.Repeat("é", 300) + "\xff"
	p = probe("10.0.0.1:1", map[string]string{"X-Forwarded-Host": hostile, "Via": "a\r\nb"})
	got := p["forwarded"].(map[string]any)["host"].(string)
	if len(got) > 200 || strings.ContainsAny(got, "\x1b\u202E\u0007") || !strings.HasPrefix(got, "evil[31mexe.é") {
		t.Fatalf("host %q (%d bytes)", got, len(got))
	}
	if v := p["forwarded"].(map[string]any)["via"]; v != "ab" {
		t.Fatalf("via %q", v)
	}

	// Trusted proxy mode: the visitor is the forwarded address.
	hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: ratelimit.PrivateRanges()})
	if p := probe("172.18.0.5:1", map[string]string{"X-Forwarded-For": "203.0.113.9"}); p["visitor"] != "203.0.113.9" || p["proxy_enabled"] != true {
		t.Fatalf("trusted %v", p)
	}
}

// "Trust this proxy" takes effect at once: the next request is limited by
// the visitor's address, not the proxy's.
func TestTrustingTheProxyTakesEffectWithoutRestart(t *testing.T) {
	limits := ratelimit.DefaultConfig()
	limits.Anonymous = ratelimit.Class{RequestBurst: 2, RequestEvery: time.Hour, Subscriptions: 30}
	hs := newHarness(t, withLimits(limits))
	admin := hs.adminSession()
	anon := func(visitor string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/setup/state", nil)
		req.RemoteAddr = "172.18.0.5:5000" // the proxy
		req.Header.Set("X-Forwarded-For", visitor)
		rec := httptest.NewRecorder()
		hs.mux.ServeHTTP(rec, req)
		return rec.Code
	}
	// Proxy mode off: everyone is the proxy, and two requests use it up.
	if anon("198.51.100.1") != 200 || anon("198.51.100.2") != 200 || anon("198.51.100.3") != 429 {
		t.Fatal("without proxy mode the proxy's address should be limited")
	}
	rec := hs.api("PUT", "/api/v1/setup/proxy", `{"enabled":true,"trusted":["172.16.0.0/12"]}`, admin)
	if rec.Code != 200 {
		t.Fatalf("trust: %d %s", rec.Code, rec.Body)
	}
	for i, want := range []int{200, 200, 429} {
		if got := anon("198.51.100.4"); got != want {
			t.Fatalf("after trusting the proxy, request %d from one visitor: %d, want %d", i+1, got, want)
		}
	}
	if anon("198.51.100.5") != 200 {
		t.Fatal("another visitor shares the first one's limit")
	}
}

func TestSetupSSE(t *testing.T) {
	old := sseGap
	sseGap = 300 * time.Millisecond
	t.Cleanup(func() { sseGap = old })
	hs := newHarness(t)
	srv := hs.serve()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/setup/sse", nil)
	req.Header.Set("Cookie", hs.adminSession()["Cookie"])
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream; charset=utf-8" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers %v", resp.Header)
	}
	sc := bufio.NewScanner(resp.Body)
	var times []time.Duration
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "data:") {
			times = append(times, time.Since(start))
		}
	}
	if len(times) != 2 || times[1]-times[0] < 250*time.Millisecond {
		t.Fatalf("events at %v", times)
	}
}

func TestSetupWebSocketChecksOrigin(t *testing.T) {
	hs := newHarness(t)
	srv := hs.serve()
	admin := hs.adminSession()
	host := strings.TrimPrefix(srv.URL, "http://")
	// dial returns the connection, or the handshake's status code.
	dial := func(origin string, extra map[string]string) (*websocket.Conn, int, error) {
		h := http.Header{"Cookie": {admin["Cookie"]}}
		if origin != "" {
			h.Set("Origin", origin)
		}
		for k, v := range extra {
			h.Set(k, v)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/setup/ws", &websocket.DialOptions{HTTPHeader: h})
		status := 0
		if resp != nil {
			status = resp.StatusCode
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
		}
		return conn, status, err
	}
	conn, _, err := dial("http://"+host, nil)
	if err != nil {
		t.Fatalf("same origin: %v", err)
	}
	ctx := context.Background()
	if err := conn.Write(ctx, websocket.MessageText, []byte("ping-42")); err != nil {
		t.Fatal(err)
	}
	if typ, msg, err := conn.Read(ctx); err != nil || typ != websocket.MessageText || string(msg) != "ping-42" {
		t.Fatalf("echo %q %v", msg, err)
	}
	if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Fatalf("close: %v", err)
	}

	for _, origin := range []string{"", "https://evil.example", "http://" + host + ".evil.example", "null"} {
		if _, status, err := dial(origin, nil); err == nil || status != 403 {
			t.Errorf("origin %q accepted (%d %v)", origin, status, err)
		}
	}
	// Behind a trusted proxy the forwarded host is the one that counts.
	hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}})
	if _, _, err := dial("https://notify.example.com", map[string]string{"X-Forwarded-Host": "notify.example.com"}); err != nil {
		t.Errorf("forwarded host: %v", err)
	}
	if _, status, err := dial("https://notify.example.com", nil); err == nil || status != 403 {
		t.Errorf("origin naming another host accepted (%d)", status)
	}
}

func TestSetupQR(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	assertError(t, hs.api("GET", "/api/v1/setup/qr.svg", "", admin), 404, 40470)
	_ = hs.api("PUT", "/api/v1/setup/address", `{"base_url":"https://notify.example.com"}`, admin)
	rec := hs.api("GET", "/api/v1/setup/qr.svg?text=https://evil.example", "", admin)
	want, _ := qrSVG("https://notify.example.com/install")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" || rec.Body.String() != want {
		t.Fatalf("qr: %d %q", rec.Code, rec.Header())
	}
	body := rec.Body.String()
	if !strings.HasPrefix(body, `<svg xmlns="http://www.w3.org/2000/svg"`) || !strings.Contains(body, `fill="#fff"`) ||
		strings.Contains(body, "<script") || strings.Contains(body, "evil") {
		t.Fatalf("svg %s", body)
	}
}

// Trusting a TLS proxy changes the session cookie's name (plain HTTP to
// __Host-): the admin who did it stays signed in.
func TestTrustingAProxyKeepsTheSession(t *testing.T) {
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
	login := through(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"admin-password"}`)
	plain := sessionFrom(t, login)
	if plain.Name != plainSessionCookie {
		t.Fatalf("before trusting the proxy the cookie is %s", plain.Name)
	}
	rec := through(http.MethodPut, "/api/v1/setup/proxy", `{"enabled":true,"trusted":["172.16.0.0/12"]}`, plain)
	if rec.Code != 200 {
		t.Fatalf("trust: %d %s", rec.Code, rec.Body)
	}
	var moved *http.Cookie
	cleared := false
	for _, c := range rec.Result().Cookies() {
		switch {
		case c.Name == httpsSessionCookie:
			moved = c
		case c.Name == plainSessionCookie && c.MaxAge < 0:
			cleared = true
		}
	}
	if moved == nil || moved.Value != plain.Value || !moved.Secure || !cleared {
		t.Fatalf("cookies %v", rec.Result().Cookies())
	}
	if me := through(http.MethodGet, "/api/v1/auth/me", "", moved); me.Code != 200 {
		t.Fatalf("signed out after trusting the proxy: %d", me.Code)
	}
	// Nothing changes for the scheme: nothing moves.
	rec = through(http.MethodPut, "/api/v1/setup/proxy", `{"enabled":true,"trusted":["172.16.0.0/12","10.0.0.0/8"]}`, moved)
	if rec.Code != 200 || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("second change: %d %v", rec.Code, rec.Result().Cookies())
	}
}

// A sign-in that looks like plain HTTP also sets the __Host- cookie, so
// the browser stays signed in once the server learns it is on HTTPS (a
// proxy fixed to send X-Forwarded-Proto, with proxy mode already on).
// Over HTTPS no cookie without Secure is ever set.
func TestSessionSurvivesTheProxyStartingToSayHTTPS(t *testing.T) {
	hs := newHarness(t)
	hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: ratelimit.PrivateRanges()})
	send := func(method, path, body, proto string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "10.0.0.2:5000"
		if proto != "" {
			req.Header.Set("X-Forwarded-Proto", proto)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		hs.mux.ServeHTTP(rec, req)
		return rec
	}
	byName := func(rec *httptest.ResponseRecorder) map[string]*http.Cookie {
		m := map[string]*http.Cookie{}
		for _, c := range rec.Result().Cookies() {
			m[c.Name] = c
		}
		return m
	}
	login := `{"username":"admin","password":"admin-password"}`
	// The proxy says http (or nothing): both cookies.
	got := byName(send(http.MethodPost, "/api/v1/auth/login", login, "http"))
	plain, secure := got[plainSessionCookie], got[httpsSessionCookie]
	if plain == nil || plain.Secure || secure == nil || !secure.Secure || secure.Value != plain.Value {
		t.Fatalf("cookies %v", got)
	}
	// Now the proxy says https: the __Host- cookie is the one read.
	if rec := send(http.MethodGet, "/api/v1/auth/me", "", "https", secure); rec.Code != 200 {
		t.Fatalf("after the proxy says https: %d", rec.Code)
	}
	// Over HTTPS only the Secure cookie is set.
	got = byName(send(http.MethodPost, "/api/v1/auth/login", login, "https"))
	if got[plainSessionCookie] != nil || got[httpsSessionCookie] == nil || !got[httpsSessionCookie].Secure {
		t.Fatalf("cookies over HTTPS %v", got)
	}
	// Signing out over plain HTTP clears both.
	got = byName(send(http.MethodPost, "/api/v1/auth/logout", "", "http", plain))
	if got[plainSessionCookie] == nil || got[plainSessionCookie].MaxAge >= 0 || got[httpsSessionCookie] == nil || got[httpsSessionCookie].MaxAge >= 0 {
		t.Fatalf("logout cookies %v", got)
	}
}

// Signed in while the proxy hid HTTPS, then the proxy is fixed: the first
// request the __Host- cookie authenticates clears the plain cookie, and
// the session goes on working.
func TestPlainCookieIsDroppedOnceHTTPSIsKnown(t *testing.T) {
	hs := newHarness(t)
	hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: ratelimit.PrivateRanges()})
	send := func(path, proto string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		method, body := http.MethodGet, ""
		if path == "/api/v1/auth/login" {
			method, body = http.MethodPost, `{"username":"admin","password":"admin-password"}`
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "10.0.0.2:5000"
		req.Header.Set("X-Forwarded-Proto", proto)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		hs.mux.ServeHTTP(rec, req)
		return rec
	}
	var plain, secure *http.Cookie
	for _, c := range send("/api/v1/auth/login", "http").Result().Cookies() {
		switch c.Name {
		case plainSessionCookie:
			plain = c
		case httpsSessionCookie:
			secure = c
		}
	}
	if plain == nil || secure == nil {
		t.Fatal("sign-in over what looks like HTTP should set both cookies")
	}
	// The proxy is fixed: the browser sends both, the secure one counts.
	rec := send("/api/v1/auth/me", "https", plain, secure)
	if rec.Code != 200 {
		t.Fatalf("me: %d", rec.Code)
	}
	var cleared bool
	for _, c := range rec.Result().Cookies() {
		if c.Name == plainSessionCookie && c.MaxAge < 0 && c.Value == "" {
			cleared = true
		}
		if c.Name == httpsSessionCookie && c.MaxAge < 0 {
			t.Fatal("the secure cookie was cleared")
		}
	}
	if !cleared {
		t.Fatalf("plain cookie not cleared: %v", rec.Result().Cookies())
	}
	if send("/api/v1/auth/me", "https", secure).Code != 200 {
		t.Fatal("the session stopped working")
	}
	// Without the plain cookie nothing is cleared.
	if c := send("/api/v1/auth/me", "https", secure).Result().Cookies(); len(c) != 0 {
		t.Fatalf("cookies set without a plain one: %v", c)
	}
	// Over plain HTTP the plain cookie is the session: never cleared.
	for _, c := range send("/api/v1/auth/me", "http", plain).Result().Cookies() {
		if c.Name == plainSessionCookie && c.MaxAge < 0 {
			t.Fatal("plain cookie cleared over plain HTTP")
		}
	}
}

// The settings say where a locked one was given (docs/specs/T1a.md,
// section 4).
func TestSetupSettingsSayWhereALockedOneWasGiven(t *testing.T) {
	base, _ := url.Parse("https://notify.example.com")
	hs := newHarness(t, withOverrides(settings.Overrides{BaseURL: base}), func(c *harnessConfig) {
		c.LockedBy = map[string]string{"base_url": "SKIRL_BASE_URL"}
	})
	rec := hs.api(http.MethodGet, "/api/v1/setup/state", "", hs.adminSession())
	if !strings.Contains(rec.Body.String(), `"base_url":{"value":"https://notify.example.com","locked":true,"by":"SKIRL_BASE_URL"}`) {
		t.Fatalf("state %s", rec.Body)
	}
}

// An unknown build date (an image built without --build-arg DATE) is left
// out, not shown as "unknown".
func TestOverviewLeavesOutAnUnknownBuildDate(t *testing.T) {
	hs := newHarness(t, withBuild(BuildInfo{Version: "1.0.0-test1", Commit: "d22d1a3", Date: "unknown"}))
	rec := hs.api(http.MethodGet, "/api/v1/admin/overview", "", hs.adminSession())
	if !strings.Contains(rec.Body.String(), `"built_at":""`) || !strings.Contains(rec.Body.String(), `"commit":"d22d1a3"`) {
		t.Fatalf("overview %s", rec.Body)
	}
}
