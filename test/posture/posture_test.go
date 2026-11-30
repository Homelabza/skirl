// SPDX-License-Identifier: AGPL-3.0-only

// Package posture checks the security posture of the release binary started
// with its defaults, in one place (docs/specs/R1.md, section 5): the
// response headers M3 to M6b set, the session cookie's flags over HTTP and
// HTTPS, no directory listing, /file/'s headers, private topics, sign-up
// closed and rate limits on.
//
// The binary is SKIRL_POSTURE_BIN: CI's Go job passes a release build, the
// release workflow its own (make posture builds one). Without it the test is
// skipped, so go test ./... does not compile a binary beside the
// timing-sensitive suites. Expected values are
// written out below, not imported: weakening a header must fail this test,
// and changing one here is a security decision.
package posture

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	appCSP    = "default-src 'self'; script-src 'self'; object-src 'none'; img-src 'self' data:; style-src 'self'; style-src-attr 'unsafe-inline'; connect-src 'self'; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	workerCSP = "default-src 'self'; script-src 'self'; object-src 'none'; img-src 'self' data:; style-src 'self'; connect-src 'self' https: http:; worker-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'"
	fileCSP   = "sandbox; default-src 'none'"
)

type server struct {
	base string
	cmd  *exec.Cmd
	logs *serveLog
}

// serveLog keeps what skirl serve logs and sends, once, the address its
// "skirl started" line names.
type serveLog struct {
	mu   sync.Mutex
	b    bytes.Buffer
	addr chan string
	sent bool
}

var startedLine = regexp.MustCompile(`msg="skirl started" listen=(\S+)`)

func (l *serveLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.b.Write(p)
	if m := startedLine.FindSubmatch(l.b.Bytes()); m != nil && !l.sent {
		l.sent = true
		l.addr <- string(m[1])
	}
	return len(p), nil
}

func (l *serveLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func binary(t *testing.T) string {
	b := os.Getenv("SKIRL_POSTURE_BIN")
	if b == "" {
		t.Skip("set SKIRL_POSTURE_BIN to the binary to check (make posture builds one)")
	}
	return b
}

// start runs skirl serve with nothing but a port and a data dir of its own.
// Port 0: it takes a free port itself and says which (RC1, 1.3: a port
// found free here and closed could be taken before it listened).
func start(t *testing.T) *server {
	t.Helper()
	s := &server{logs: &serveLog{addr: make(chan string, 1)}}
	s.cmd = exec.Command(binary(t), "serve", "--listen", "127.0.0.1:0", "--data-dir", filepath.Join(t.TempDir(), "data"))
	s.cmd.Env = []string{"PATH=" + os.Getenv("PATH")} // no SKIRL_* from the environment: defaults
	s.cmd.Stdout, s.cmd.Stderr = s.logs, s.logs
	if err := s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.cmd.Process.Kill(); _, _ = s.cmd.Process.Wait() })
	select {
	case addr := <-s.logs.addr:
		s.base = "http://" + addr
	case <-time.After(20 * time.Second):
		t.Fatalf("did not say where it listens: %s", s.logs)
	}
	for deadline := time.Now().Add(20 * time.Second); ; {
		if res, err := http.Get(s.base + "/v1/health"); err == nil {
			_ = res.Body.Close()
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not start: %s", s.logs)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type reply struct {
	status int
	header http.Header
	body   string
	cookie []*http.Cookie
}

func (s *server) do(t *testing.T, method, path string, body string, h map[string]string) reply {
	t.Helper()
	req, _ := http.NewRequest(method, s.base+path, strings.NewReader(body))
	for k, v := range h {
		if k == "Cookie" {
			req.Header.Add(k, v)
			continue
		}
		req.Header.Set(k, v)
	}
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return reply{res.StatusCode, res.Header, string(b), res.Cookies()}
}

func want(t *testing.T, what string, got, expect any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(expect) {
		t.Errorf("%s: %v, want %v", what, got, expect)
	}
}

func cookieNamed(cs []*http.Cookie, name string) *http.Cookie {
	for _, c := range cs {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestReleaseBinaryPosture(t *testing.T) {
	s := start(t)
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	pass := hex.EncodeToString(b)
	jsonH := map[string]string{"Content-Type": "application/json"}

	// The web app: its policy, no sniffing, no referrer, no framing.
	for _, p := range []string{"/", "/inbox", "/admin"} {
		r := s.do(t, http.MethodGet, p, "", nil)
		want(t, p+" status", r.status, 200)
		want(t, p+" Content-Security-Policy", r.header.Get("Content-Security-Policy"), appCSP)
		want(t, p+" X-Content-Type-Options", r.header.Get("X-Content-Type-Options"), "nosniff")
		want(t, p+" Referrer-Policy", r.header.Get("Referrer-Policy"), "no-referrer")
		want(t, p+" Server", r.header.Get("Server"), "")
		// SEC3 (XSS6): opener-isolated, unused features off; DEPLOY3: no
		// HSTS over plain HTTP, nor before an admin turned it on.
		want(t, p+" Cross-Origin-Opener-Policy", r.header.Get("Cross-Origin-Opener-Policy"), "same-origin")
		want(t, p+" Cross-Origin-Resource-Policy", r.header.Get("Cross-Origin-Resource-Policy"), "same-origin")
		want(t, p+" Permissions-Policy has camera=()", strings.Contains(r.header.Get("Permissions-Policy"), "camera=()"), true)
		want(t, p+" Strict-Transport-Security", r.header.Get("Strict-Transport-Security"), "")
	}
	want(t, "/sw.js Content-Security-Policy", s.do(t, http.MethodGet, "/sw.js", "", nil).header.Get("Content-Security-Policy"), workerCSP)

	// No directory listing anywhere a directory might be.
	for _, p := range []string{"/assets/", "/file/", "/fonts/", "/assets/../", "/%2e%2e/go.mod"} {
		r := s.do(t, http.MethodGet, p, "", nil)
		// A listing is Go's file server's 200 with a <pre> of links; a
		// redirect to the cleaned path (Go's router does that) is fine.
		listing := r.status == 200 && strings.Contains(r.body, "<pre>") && strings.Contains(r.body, "<a href=")
		if listing || strings.Contains(r.body, "module github.com") {
			t.Errorf("%s lists or leaks files: %d %.120q", p, r.status, r.body)
		}
	}

	// A stranger cannot make the first admin on a default server (SEC2,
	// AUTH4): it needs the setup token this start of the server printed in
	// its log (SEC3 B3: a new one each start), not nothing, not an
	// example's placeholder.
	admin := fmt.Sprintf(`{"username":"ann","password":%q}`, pass)
	want(t, "setup state before", s.do(t, http.MethodGet, "/api/v1/setup/state", "", nil).body, `{"needs_admin":true,"token_required":true,"completed":false}`+"\n")
	want(t, "setup admin without the token", s.do(t, http.MethodPost, "/api/v1/setup/admin", admin, jsonH).status, 403)
	want(t, "setup admin with the placeholder", s.do(t, http.MethodPost, "/api/v1/setup/admin", admin,
		map[string]string{"Content-Type": "application/json", "X-Setup-Token": "replace-with-a-long-random-value"}).status, 403)
	printed := regexp.MustCompile(`setup_token=([0-9a-f]{64})`).FindAllStringSubmatch(s.logs.String(), -1)
	if len(printed) != 1 {
		t.Fatalf("the setup token is in the log %d times, want once", len(printed))
	}
	withToken := map[string]string{"Content-Type": "application/json", "X-Setup-Token": printed[0][1]}

	// The first admin, over plain HTTP: HttpOnly, SameSite=Lax, not Secure
	// (it would never come back), and the __Host- one beside it, Secure.
	r := s.do(t, http.MethodPost, "/api/v1/setup/admin", admin, withToken)
	want(t, "setup admin", r.status, 201)
	if st := s.do(t, http.MethodGet, "/api/v1/setup/state", "", nil).body; !strings.Contains(st, `"needs_admin":false`) {
		t.Errorf("setup state after: %s", st)
	}
	plain, host := cookieNamed(r.cookie, "skirl_session"), cookieNamed(r.cookie, "__Host-skirl_session")
	if plain == nil || !plain.HttpOnly || plain.Secure || plain.SameSite != http.SameSiteLaxMode || plain.Path != "/" {
		t.Errorf("plain-HTTP cookie: %+v", plain)
	}
	if host == nil || !host.HttpOnly || !host.Secure || host.SameSite != http.SameSiteLaxMode || host.Path != "/" || host.Domain != "" {
		t.Errorf("__Host- cookie over HTTP: %+v", host)
	}
	session := "skirl_session=" + plain.Value
	want(t, "/api/v1 has no CORS", r.header.Get("Access-Control-Allow-Origin"), "")

	// Sign-up stays closed: no second first admin, no ntfy account sign-up,
	// no user made without a session.
	want(t, "second setup admin", s.do(t, http.MethodPost, "/api/v1/setup/admin", `{"username":"eve","password":"eve-password-1"}`, jsonH).status >= 400, true)
	want(t, "ntfy sign-up", s.do(t, http.MethodPost, "/v1/account", `{"username":"eve","password":"eve-password-1"}`, jsonH).status >= 400, true)
	want(t, "user without a session", s.do(t, http.MethodPost, "/api/v1/users", `{"username":"eve","password":"eve-password-1"}`, jsonH).status, 401)

	// Topics are private until shared.
	basic := map[string]string{"Authorization": "Basic " + basicAuth("ann", pass)}
	want(t, "admin publishes", s.do(t, http.MethodPost, "/posture", "secret", basic).status, 200)
	anon := s.do(t, http.MethodGet, "/posture/json?poll=1", "", nil)
	if anon.status != 401 && anon.status != 403 || strings.Contains(anon.body, "secret") {
		t.Errorf("anonymous read: %d %s", anon.status, anon.body)
	}
	if r := s.do(t, http.MethodPost, "/someone-elses", "x", nil); r.status != 401 && r.status != 403 {
		t.Errorf("anonymous publish to a new topic: %d", r.status)
	}
	want(t, "ntfy routes answer any origin", anon.header.Get("Access-Control-Allow-Origin"), "*")
	// SEC3 (XSS4): no answer may be sniffed into a script, the streams of a
	// sender's text least of all.
	want(t, "ntfy X-Content-Type-Options", anon.header.Get("X-Content-Type-Options"), "nosniff")
	want(t, "/api/v1 X-Content-Type-Options", r.header.Get("X-Content-Type-Options"), "nosniff")

	// /file/: an uploaded HTML page is a download, never a page of Skirl's.
	up := s.do(t, http.MethodPut, "/posture", "<script>alert(document.cookie)</script>", map[string]string{"Authorization": basic["Authorization"], "Filename": "page.html"})
	var m struct {
		Attachment struct{ URL string } `json:"attachment"`
	}
	_ = json.Unmarshal([]byte(up.body), &m)
	i := strings.Index(m.Attachment.URL, "/file/")
	if up.status != 200 || i < 0 {
		t.Fatalf("upload: %d %s", up.status, up.body)
	}
	f := s.do(t, http.MethodGet, m.Attachment.URL[i:], "", basic)
	want(t, "/file/ status", f.status, 200)
	want(t, "/file/ Content-Type", f.header.Get("Content-Type"), "application/octet-stream")
	if !strings.HasPrefix(f.header.Get("Content-Disposition"), "attachment") {
		t.Errorf("/file/ Content-Disposition %q", f.header.Get("Content-Disposition"))
	}
	want(t, "/file/ Content-Security-Policy", f.header.Get("Content-Security-Policy"), fileCSP)
	want(t, "/file/ X-Content-Type-Options", f.header.Get("X-Content-Type-Options"), "nosniff")
	want(t, "/file/ Cross-Origin-Resource-Policy", f.header.Get("Cross-Origin-Resource-Policy"), "same-site")
	want(t, "/file/ Referrer-Policy", f.header.Get("Referrer-Policy"), "no-referrer")
	want(t, "/file/ sets no cookie", f.header.Get("Set-Cookie"), "")
	// A private topic's file goes only to whoever may read it (SEC3 AUTHZ7).
	want(t, "/file/ of a private topic, by its link alone", s.do(t, http.MethodGet, m.Attachment.URL[i:], "", nil).status, 401)

	// Over HTTPS (a TLS proxy the admin trusts, as the wizard does): only
	// the __Host- cookie, Secure.
	want(t, "trust the proxy", s.do(t, http.MethodPut, "/api/v1/setup/proxy", `{"enabled":true,"trusted":["127.0.0.1/32"]}`, map[string]string{"Content-Type": "application/json", "Cookie": session}).status, 200)
	login := s.do(t, http.MethodPost, "/api/v1/auth/login", fmt.Sprintf(`{"username":"ann","password":%q}`, pass), map[string]string{"Content-Type": "application/json", "X-Forwarded-Proto": "https"})
	want(t, "login over HTTPS", login.status, 200)
	if c := cookieNamed(login.cookie, "__Host-skirl_session"); c == nil || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("HTTPS cookie: %+v", c)
	}
	if c := cookieNamed(login.cookie, "skirl_session"); c != nil && c.MaxAge >= 0 {
		t.Errorf("a cookie without Secure over HTTPS: %+v", c)
	}
	// SEC3 (DEPLOY3): over HTTPS too, no HSTS until an admin turns it on.
	want(t, "HSTS over HTTPS before it was turned on", login.header.Get("Strict-Transport-Security"), "")

	// Rate limits are on: repeated wrong passwords are stopped (last, as it
	// locks this address out of signing in).
	limited := false
	for range 20 {
		if r := s.do(t, http.MethodPost, "/api/v1/auth/login", `{"username":"ann","password":"wrong-password"}`, jsonH); r.status == 429 {
			limited = true
			if r.header.Get("Retry-After") == "" {
				t.Error("429 without Retry-After")
			}
			break
		}
	}
	want(t, "failed sign-ins are limited", limited, true)
	if strings.Contains(s.logs.String(), pass) {
		t.Error("the password is in the server log")
	}
}

func basicAuth(user, pass string) string {
	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth(user, pass)
	return strings.TrimPrefix(req.Header.Get("Authorization"), "Basic ")
}
