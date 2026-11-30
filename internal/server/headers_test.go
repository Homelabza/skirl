// SPDX-License-Identifier: AGPL-3.0-only

package server

// SEC1 XSS4, XSS6 and DEPLOY3 (docs/security/review-2026-11.md) through
// the whole server as it is wired (api.Headers around the API and the web
// app): every answer forbids sniffing; the app's pages are opener-isolated
// with the features they do not use switched off; HSTS goes only over
// HTTPS, only once an admin turned it on from a page on HTTPS, only for
// that name.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/homelabza/skirl/internal/webui"
)

var headersWeb = fstest.MapFS{
	"index.html":       {Data: []byte("<!doctype html><title>skirl</title>")},
	"sw.js":            {Data: []byte("self.addEventListener('push', () => {})")},
	"assets/app-1.js":  {Data: []byte("console.log(1)")},
	"assets/app-1.css": {Data: []byte("body{}")},
}

type sent struct {
	code   int
	header http.Header
	body   string
}

// over sends a request as from a browser on this computer (127.0.0.1),
// over HTTPS through a trusted proxy when https is set.
func over(t *testing.T, h http.Handler, https bool, method, target, body string, header map[string]string) sent {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	req.RemoteAddr = "127.0.0.1:40000"
	if https {
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	for k, v := range header {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return sent{rec.Code, rec.Header(), rec.Body.String()}
}

func behindProxy(t *testing.T) (*Server, string) {
	t.Helper()
	s, err := New(Config{DataDir: t.TempDir(), Mode: ModeSelfHosted, BehindProxy: true, BehindProxySet: true}, headersWeb, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, adminToken(t, s)
}

// Every kind of answer: the ntfy routes (streams of a sender's text, raw
// above all), their errors, /api/v1, /file/, the web app, and what no
// route takes; over HTTPS through the trusted proxy or plain HTTP, at host.
func everyKindOfAnswer(t *testing.T, s *Server, tok string, https bool, host string) map[string]sent {
	t.Helper()
	h := s.http.Handler
	bearer := map[string]string{"Authorization": "Bearer " + tok}
	if r := over(t, h, false, http.MethodPost, "/t", "window.pwned = 1", bearer); r.code != 200 {
		t.Fatalf("publish: %d %s", r.code, r.body)
	}
	up := over(t, h, false, http.MethodPut, "/t", "<script>alert(1)</script>", map[string]string{"Authorization": "Bearer " + tok, "Filename": "a.html"})
	var m struct {
		Attachment struct{ URL string } `json:"attachment"`
	}
	_ = json.Unmarshal([]byte(up.body), &m)
	_, file, ok := strings.Cut(m.Attachment.URL, "/file/")
	if !ok {
		t.Fatalf("upload: %d %s", up.code, up.body)
	}
	out := map[string]sent{}
	for name, c := range map[string]struct {
		method, target string
		header         map[string]string
	}{
		"raw":                {http.MethodGet, "/t/raw?poll=1", bearer},
		"json":               {http.MethodGet, "/t/json?poll=1", bearer},
		"sse":                {http.MethodGet, "/t/sse?poll=1", bearer},
		"ntfy 401":           {http.MethodGet, "/t/json?poll=1", map[string]string{"Authorization": "Bearer tk_wrong"}},
		"ntfy 40085":         {http.MethodGet, "/t/raw?poll=1", map[string]string{"Sec-Fetch-Dest": "script"}},
		"ntfy account":       {http.MethodGet, "/v1/account", bearer},
		"ntfy 404":           {http.MethodGet, "/v1/nothing", nil},
		"ntfy preflight":     {http.MethodOptions, "/t", map[string]string{"Origin": "https://elsewhere.example", "Access-Control-Request-Method": "POST"}},
		"health":             {http.MethodGet, "/v1/health", nil},
		"api":                {http.MethodGet, "/api/v1/auth/me", bearer},
		"api 401":            {http.MethodGet, "/api/v1/auth/me", nil},
		"api 404":            {http.MethodGet, "/api/v1/nothing", nil},
		"file":               {http.MethodGet, "/file/" + file, nil},
		"file 404":           {http.MethodGet, "/file/" + strings.Repeat("a", 32), nil},
		"app file":           {http.MethodGet, "/api/v1/files/" + file, nil},
		"page":               {http.MethodGet, "/inbox", map[string]string{"Accept": "text/html"}},
		"page /":             {http.MethodGet, "/", nil},
		"topic page":         {http.MethodGet, "/t", map[string]string{"Accept": "text/html"}},
		"worker":             {http.MethodGet, "/sw.js", nil},
		"script":             {http.MethodGet, "/assets/app-1.js", nil},
		"style":              {http.MethodGet, "/assets/app-1.css", nil},
		"asset 404":          {http.MethodGet, "/assets/missing.js", nil},
		"api other method":   {http.MethodPatch, "/api/v1/auth/me", bearer},
		"ntfy reserved":      {http.MethodDelete, "/v1/health", bearer},
		"no route":           {http.MethodPost, "/inbox/x/y", nil},
		"topic without html": {http.MethodGet, "/t", nil},
	} {
		header := map[string]string{"Host": host}
		for k, v := range c.header {
			header[k] = v
		}
		out[name] = over(t, h, https, c.method, c.target, "", header)
	}
	if r := out["raw"]; r.code != 200 || !strings.Contains(r.body, "window.pwned") {
		t.Fatalf("raw: %d %q", r.code, r.body)
	}
	return out
}

// XSS4: no answer of Skirl's origin may be sniffed into a script or a
// style sheet, whatever route, wrapper or error made it.
func TestXSS4_NoAnswerMaySniff(t *testing.T) {
	s, tok := behindProxy(t)
	for _, https := range []bool{false, true} {
		for name, r := range everyKindOfAnswer(t, s, tok, https, "notify.example.com") {
			if got := r.header.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("HTTPS %v, %s (%d, %s): X-Content-Type-Options %q", https, name, r.code, r.header.Get("Content-Type"), got)
			}
		}
	}
}

// The web app's answers, among everyKindOfAnswer's.
var pages = []string{"page", "page /", "topic page", "worker", "script", "style", "asset 404"}

// XSS6: the web app's pages are opener-isolated, may not be loaded by other
// sites, and switch off what they do not use; no page is cross-origin
// isolated (COEP would stop outside pictures). Cross-Origin-Opener-Policy
// goes where browsers apply it, over HTTPS and at this computer's own
// names, and not on plain HTTP at a name on the network, where Chromium
// would only complain of it on every page's console. /file/ never has it:
// with its CSP sandbox, a browser refuses to open such an answer in a tab
// at all (HTML, "create navigation params by fetching": a sandboxed
// response with a COOP other than unsafe-none is a network error), and
// files open in tabs.
func TestSEC1_XSS6_PagesAreIsolatedAndFeaturesOff(t *testing.T) {
	s, tok := behindProxy(t)
	for _, c := range []struct {
		https bool
		host  string
		coop  string
	}{{true, "notify.example.com", "same-origin"}, {false, "localhost:8080", "same-origin"}, {false, "127.0.0.1:8080", "same-origin"},
		{false, "[::1]:8080", "same-origin"}, {false, "skirl.lan:8080", ""}, {false, "192.168.1.10:8080", ""}} {
		all := everyKindOfAnswer(t, s, tok, c.https, c.host)
		for _, name := range pages {
			r := all[name]
			// The policy is for documents: the app's pages, not its scripts.
			pp := ""
			if name == "page" || name == "page /" || name == "topic page" {
				pp = webui.PermissionsPolicy
			}
			for k, want := range map[string]string{
				"Cross-Origin-Opener-Policy":   c.coop,
				"Cross-Origin-Resource-Policy": "same-origin",
				"Permissions-Policy":           pp,
			} {
				if got := r.header.Get(k); got != want {
					t.Errorf("HTTPS %v at %s, %s (%d): %s %q, want %q", c.https, c.host, name, r.code, k, got, want)
				}
			}
		}
		for _, name := range []string{"api", "api 401", "api 404"} {
			if got := all[name].header.Get("Cross-Origin-Resource-Policy"); got != "same-origin" {
				t.Errorf("%s at %s: Cross-Origin-Resource-Policy %q", name, c.host, got)
			}
		}
		// The app's address of a file (SEC3 AUTHZ7) is a file too: no COOP.
		if v := all["app file"].header.Get("Cross-Origin-Opener-Policy"); v != "" {
			t.Errorf("app file at %s: Cross-Origin-Opener-Policy %q", c.host, v)
		}
		for _, name := range []string{"file", "file 404"} {
			if f := all[name]; f.header.Get("Cross-Origin-Opener-Policy") != "" || f.header.Get("Cross-Origin-Resource-Policy") != "same-site" ||
				!strings.HasPrefix(f.header.Get("Content-Security-Policy"), "sandbox") {
				t.Errorf("%s at %s: %v", name, c.host, f.header)
			}
		}
		for name, r := range all {
			if v := r.header.Get("Cross-Origin-Embedder-Policy"); v != "" {
				t.Errorf("%s: Cross-Origin-Embedder-Policy %q", name, v)
			}
			// The ntfy routes are called from pages on other sites (CORS),
			// as ntfy's are: no CORP.
			if strings.HasPrefix(name, "ntfy") || name == "raw" || name == "json" || name == "sse" || name == "health" {
				if v := r.header.Get("Cross-Origin-Resource-Policy"); v != "" {
					t.Errorf("%s: Cross-Origin-Resource-Policy %q", name, v)
				}
			}
		}
	}
	pp := webui.PermissionsPolicy
	for _, off := range []string{"camera=()", "microphone=()", "geolocation=()", "payment=()", "usb=()", "serial=()", "hid=()", "display-capture=()"} {
		if !strings.Contains(pp, off) {
			t.Errorf("Permissions-Policy leaves %s on: %s", strings.TrimSuffix(off, "=()"), pp)
		}
	}
	// The copy buttons need the clipboard, for Skirl's own pages only.
	if !strings.Contains(pp, "clipboard-write=(self)") {
		t.Errorf("Permissions-Policy: %s", pp)
	}
}

// signIn signs the admin in and returns the session cookie for that scheme.
func signIn(t *testing.T, h http.Handler, https bool) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"admin","password":"admin-password"}`))
	req.RemoteAddr = "127.0.0.1:40000"
	req.Header.Set("Content-Type", "application/json")
	if https {
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.Name == "__Host-skirl_session" && https || c.Name == "skirl_session" && !https {
			return c.Name + "=" + c.Value
		}
	}
	t.Fatalf("sign in: %d %s", rec.Code, rec.Body)
	return ""
}

// DEPLOY3: HSTS is never sent over plain HTTP, nor before an admin turned
// "HTTPS only" on from a page Skirl saw over HTTPS; then only for that name,
// for a year, without includeSubDomains or preload. It cannot be turned on
// for an IP address or a name only a local network knows (a LAN install
// with a private or self-signed certificate would be locked out of every
// device that does not trust it). Turned off, browsers are told to forget.
func TestSEC1_DEPLOY3_HSTSOnlyOverHTTPSOnceTurnedOn(t *testing.T) {
	s, tok := behindProxy(t)
	h := s.http.Handler
	at := func(host string) map[string]string {
		return map[string]string{"Host": host, "Authorization": "Bearer " + tok}
	}
	hsts := func(https bool, target, host string) string {
		t.Helper()
		return over(t, h, https, http.MethodGet, target, "", at(host)).header.Get("Strict-Transport-Security")
	}
	paths := []string{"/", "/inbox", "/api/v1/auth/me", "/t/json?poll=1", "/v1/health", "/v1/nothing"}
	for _, https := range []bool{false, true} {
		for _, p := range paths {
			if v := hsts(https, p, "notify.example.com"); v != "" {
				t.Errorf("HTTPS %v, before it was turned on, %s: Strict-Transport-Security %q", https, p, v)
			}
		}
	}

	turn := func(https bool, host string, on bool, cookie string) sent {
		t.Helper()
		body := `{"https":{"on":false}}`
		if on {
			body = `{"https":{"on":true}}`
		}
		return over(t, h, https, http.MethodPatch, "/api/v1/admin/settings", body,
			map[string]string{"Host": host, "Cookie": cookie, "Content-Type": "application/json"})
	}
	plain, secure := signIn(t, h, false), signIn(t, h, true)
	if r := turn(false, "notify.example.com", true, plain); r.code != 400 || !strings.Contains(r.body, `"code":40088`) {
		t.Errorf("turned on over plain HTTP: %d %s", r.code, r.body)
	}
	for _, host := range []string{"192.168.1.10", "192.168.1.10:8443", "[fd00::1]:443", "localhost", "skirl", "skirl.local", "skirl.lan",
		"skirl.home.arpa", "skirl.internal", "app.localhost", "Skirl.LOCAL."} {
		if r := turn(true, host, true, secure); r.code != 400 || !strings.Contains(r.body, `"code":40089`) {
			t.Errorf("turned on at %s: %d %s", host, r.code, r.body)
		}
	}
	for _, p := range paths {
		if v := hsts(true, p, "notify.example.com"); v != "" {
			t.Errorf("after the refusals, %s: %q", p, v)
		}
	}

	r := turn(true, "Notify.Example.com:443", true, secure)
	var got struct {
		HTTPS struct {
			On     bool   `json:"on"`
			Host   string `json:"host"`
			MaxAge int64  `json:"max_age"`
		} `json:"https"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); r.code != 200 || err != nil || !got.HTTPS.On || got.HTTPS.Host != "notify.example.com" || got.HTTPS.MaxAge != 31536000 {
		t.Fatalf("turned on over HTTPS: %d %s", r.code, r.body)
	}
	for _, p := range paths {
		if v := hsts(true, p, "notify.example.com"); v != "max-age=31536000" {
			t.Errorf("on, over HTTPS, %s: %q (want max-age=31536000 and nothing more)", p, v)
		}
		if v := hsts(false, p, "notify.example.com"); v != "" {
			t.Errorf("on, over plain HTTP, %s: %q", p, v)
		}
		for _, other := range []string{"other.example.com", "sub.notify.example.com", "192.168.1.10", "localhost"} {
			if v := hsts(true, p, other); v != "" {
				t.Errorf("on, over HTTPS at %s, %s: %q", other, p, v)
			}
		}
	}
	// X-Forwarded-Proto counts only from a trusted proxy.
	req := httptest.NewRequest(http.MethodGet, "/inbox", nil)
	req.RemoteAddr, req.Host = "203.0.113.5:40000", "notify.example.com"
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if v := rec.Header().Get("Strict-Transport-Security"); v != "" {
		t.Errorf("X-Forwarded-Proto from a stranger: %q", v)
	}

	// Off, from anywhere: browsers that kept it are told to forget it.
	if r := turn(false, "192.168.1.10", false, plain); r.code != 200 {
		t.Fatalf("turned off: %d %s", r.code, r.body)
	}
	for _, p := range paths {
		if v := hsts(true, p, "notify.example.com"); v != "max-age=0" {
			t.Errorf("off, over HTTPS, %s: %q (want max-age=0)", p, v)
		}
		if v := hsts(false, p, "notify.example.com"); v != "" {
			t.Errorf("off, over plain HTTP, %s: %q", p, v)
		}
	}
}
