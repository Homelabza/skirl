// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
)

const indexHTML = `<!doctype html><title>skirl</title><script type="module" src="/assets/index-abc123.js"></script>`

func testFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":                          {Data: []byte(indexHTML)},
		"favicon.svg":                         {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)},
		"assets/index-abc123.js":              {Data: []byte(`console.log("skirl")`)},
		"assets/index-def456.css":             {Data: []byte(`body{}`)},
		"fonts/inter-latin-wght-normal.woff2": {Data: []byte("wOF2\x00\x01")},
		"robots.txt":                          {Data: []byte("User-agent: *\n")},
		"sw.js":                               {Data: []byte("self.addEventListener('push', () => {})")},
		"manifest.webmanifest":                {Data: []byte(`{"name":"Skirl"}`)},
	}
}

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	h, err := New(testFS(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func get(h http.Handler, method, target string, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestServesFiles(t *testing.T) {
	h := newTestHandler(t)
	tests := []struct {
		path        string
		contentType string
		cache       string
		body        string
	}{
		{"/", "text/html; charset=utf-8", cacheRevalidate, indexHTML},
		{"/index.html", "text/html; charset=utf-8", cacheRevalidate, indexHTML},
		{"/assets/index-abc123.js", "text/javascript; charset=utf-8", cacheImmutable, `console.log("skirl")`},
		{"/assets/index-def456.css", "text/css; charset=utf-8", cacheImmutable, `body{}`},
		{"/fonts/inter-latin-wght-normal.woff2", "font/woff2", cacheRevalidate, "wOF2\x00\x01"},
		{"/favicon.svg", "image/svg+xml", cacheRevalidate, `<svg xmlns="http://www.w3.org/2000/svg"></svg>`},
		{"/robots.txt", "text/plain; charset=utf-8", cacheRevalidate, "User-agent: *\n"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := get(h, http.MethodGet, tt.path, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); got != tt.contentType {
				t.Errorf("Content-Type = %q, want %q", got, tt.contentType)
			}
			if got := rec.Header().Get("Cache-Control"); got != tt.cache {
				t.Errorf("Cache-Control = %q, want %q", got, tt.cache)
			}
			if got := rec.Body.String(); got != tt.body {
				t.Errorf("body = %q, want %q", got, tt.body)
			}
			if rec.Header().Get("ETag") == "" {
				t.Error("no ETag")
			}
		})
	}
}

func TestSPAFallbackServesIndex(t *testing.T) {
	h := newTestHandler(t)
	for _, p := range []string{"/inbox", "/alerts-uptime", "/admin/people", "/m/wze9zgqK41Ab", "/fonts",
		"/login", "/setup", "/topics", "/topics/backups", "/search", "/settings", "/settings/quiet-hours",
		"/admin/settings/rate-limits", "/admin/templates/github", "/admin/templates/new"} {
		rec := get(h, http.MethodGet, p, nil)
		if rec.Code != http.StatusOK || rec.Body.String() != indexHTML {
			t.Errorf("GET %s: status %d, body %q; want index.html", p, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != cacheRevalidate {
			t.Errorf("GET %s: Cache-Control = %q, want %q", p, got, cacheRevalidate)
		}
	}
}

func TestMissingFilesAre404(t *testing.T) {
	h := newTestHandler(t)
	for _, p := range []string{"/assets/index-missing.js", "/assets/nothing", "/favicon.ico", "/fonts/missing.woff2"} {
		if rec := get(h, http.MethodGet, p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", p, rec.Code)
		}
	}
}

func TestPathTraversalStaysInside(t *testing.T) {
	h := newTestHandler(t)
	for _, p := range []string{"/../index.html", "/assets/../../../etc/passwd", "/%2e%2e/%2e%2e/etc/passwd"} {
		rec := get(h, http.MethodGet, p, nil)
		if rec.Code == http.StatusOK && rec.Body.String() != indexHTML {
			t.Errorf("GET %s served unexpected content %q", p, rec.Body.String())
		}
	}
}

func TestConditionalGet(t *testing.T) {
	h := newTestHandler(t)
	first := get(h, http.MethodGet, "/", nil)
	etag := first.Header().Get("ETag")
	rec := get(h, http.MethodGet, "/", http.Header{"If-None-Match": {etag}})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("status = %d, want 304", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("304 with body %q", rec.Body.String())
	}
}

func TestHead(t *testing.T) {
	rec := get(newTestHandler(t), http.MethodHead, "/assets/index-abc123.js", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("HEAD returned a body")
	}
	if got := rec.Header().Get("Content-Length"); got != "20" {
		t.Errorf("Content-Length = %q, want 20", got)
	}
}

func TestRejectsOtherMethods(t *testing.T) {
	h := newTestHandler(t)
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := get(h, m, "/", nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: status %d, want 405", m, rec.Code)
		}
		if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
			t.Errorf("%s: Allow = %q", m, got)
		}
	}
}

func TestNewRequiresIndex(t *testing.T) {
	_, err := New(fstest.MapFS{"assets/a.js": {Data: []byte("x")}}, nil)
	if err == nil || !strings.Contains(err.Error(), "index.html") {
		t.Fatalf("err = %v, want one naming index.html", err)
	}
}

func TestDevProxyForwards(t *testing.T) {
	var gotPath, gotQuery, gotHost, gotFwdHost string
	vite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotHost = r.URL.Path, r.URL.RawQuery, r.Host
		gotFwdHost = r.Header.Get("X-Forwarded-Host")
		_, _ = io.WriteString(w, "from vite")
	}))
	defer vite.Close()
	target, _ := url.Parse(vite.URL)

	h := NewDevProxy(target, slog.New(slog.DiscardHandler))
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/src/main.tsx?t=1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || rec.Body.String() != "from vite" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
	}
	if gotPath != "/src/main.tsx" || gotQuery != "t=1" {
		t.Errorf("upstream got %s?%s", gotPath, gotQuery)
	}
	if gotHost != target.Host {
		t.Errorf("upstream Host = %q, want %q (Vite rejects unknown hosts)", gotHost, target.Host)
	}
	if gotFwdHost != "localhost:8080" {
		t.Errorf("X-Forwarded-Host = %q", gotFwdHost)
	}
	// Vite's dev server needs inline scripts: no CSP in dev mode.
	if csp := rec.Header().Get("Content-Security-Policy"); csp != "" {
		t.Errorf("dev proxy sent a CSP: %q", csp)
	}
}

// Every response of the embedded app carries the security headers, errors
// included.
func TestSecurityHeaders(t *testing.T) {
	h := newTestHandler(t)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/"}, {http.MethodGet, "/inbox"}, {http.MethodGet, "/assets/index-abc123.js"},
		{http.MethodGet, "/favicon.svg"}, {http.MethodGet, "/assets/missing.js"}, {http.MethodPost, "/"},
		{http.MethodHead, "/m/wze9zgqK41Ab"},
	} {
		rec := get(h, c.method, c.path, nil)
		hdr := rec.Header()
		if got := hdr.Get("Content-Security-Policy"); got != ContentSecurityPolicy {
			t.Errorf("%s %s: CSP %q", c.method, c.path, got)
		}
		if hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("Referrer-Policy") != "no-referrer" ||
			hdr.Get("Cross-Origin-Resource-Policy") != "same-origin" ||
			hdr.Get("Cross-Origin-Embedder-Policy") != "" {
			t.Errorf("%s %s: headers %v", c.method, c.path, hdr)
		}
		// SEC1 XSS6: the app's pages switch off what they do not use; a
		// script or a picture has no use for the policy.
		page := c.method != http.MethodPost && (c.path == "/" || c.path == "/inbox" || strings.HasPrefix(c.path, "/m/"))
		if got := hdr.Get("Permissions-Policy"); (got == PermissionsPolicy) != page || (!page && got != "") {
			t.Errorf("%s %s: Permissions-Policy %q", c.method, c.path, got)
		}
	}
	// SEC1 XSS4: script-src and object-src named, not left to default-src.
	want := "default-src 'self'; script-src 'self'; object-src 'none'; img-src 'self' data:; style-src 'self'; style-src-attr 'unsafe-inline'; connect-src 'self'; " +
		"worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	if ContentSecurityPolicy != want {
		t.Errorf("policy %q differs from the spec's", ContentSecurityPolicy)
	}
}

// "Load pictures from other sites" (docs/specs/M6b.md, section 8): img-src
// gains https: while it is on, read at each request; never http:.
func TestExternalImagesPolicy(t *testing.T) {
	on := false
	h, err := New(testFS(), func() bool { return on })
	if err != nil {
		t.Fatal(err)
	}
	if got := get(h, http.MethodGet, "/", nil).Header().Get("Content-Security-Policy"); got != ContentSecurityPolicy {
		t.Fatalf("off: %q", got)
	}
	on = true
	got := get(h, http.MethodGet, "/inbox", nil).Header().Get("Content-Security-Policy")
	if got != ExternalImagesPolicy || !strings.Contains(got, "img-src 'self' data: https:;") || strings.Contains(got, "http:") {
		t.Fatalf("on: %q", got)
	}
	if strings.Replace(ExternalImagesPolicy, " https:;", ";", 1) != ContentSecurityPolicy {
		t.Fatal("the policies differ by more than img-src https:")
	}
	// The worker's own policy is the same either way.
	if got := get(h, http.MethodGet, "/sw.js", nil).Header().Get("Content-Security-Policy"); got != WorkerContentSecurityPolicy {
		t.Fatalf("worker %q", got)
	}
}

// The worker may connect anywhere (it runs http actions); the page may not.
func TestWorkerPolicy(t *testing.T) {
	h := newTestHandler(t)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := get(h, method, "/sw.js", nil)
		if got := rec.Header().Get("Content-Security-Policy"); got != WorkerContentSecurityPolicy {
			t.Errorf("%s /sw.js: CSP %q", method, got)
		}
	}
	if !strings.Contains(WorkerContentSecurityPolicy, "connect-src 'self' https: http:;") {
		t.Errorf("worker policy %q", WorkerContentSecurityPolicy)
	}
	for _, p := range []string{"/", "/sw.js.map", "/assets/sw.js", "/inbox/sw.js"} {
		if got := get(h, http.MethodGet, p, nil).Header().Get("Content-Security-Policy"); got != ContentSecurityPolicy {
			t.Errorf("%s: CSP %q", p, got)
		}
	}
}

func TestDevProxyUnreachable(t *testing.T) {
	// Grab a free port, then close it so nothing is listening there.
	ln := httptest.NewServer(http.NotFoundHandler())
	target, _ := url.Parse(ln.URL)
	ln.Close()

	h := NewDevProxy(target, slog.New(slog.DiscardHandler))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "npm run dev") {
		t.Errorf("body %q does not say how to start the dev server", rec.Body.String())
	}
}

// The service worker and the manifest are revalidated on every use, never
// cached as immutable, with the right types.
func TestWorkerAndManifest(t *testing.T) {
	h := newTestHandler(t)
	for path, ct := range map[string]string{"/sw.js": "text/javascript; charset=utf-8", "/manifest.webmanifest": "application/manifest+json"} {
		rec := get(h, http.MethodGet, path, nil)
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-cache" || rec.Header().Get("Content-Type") != ct {
			t.Errorf("%s: %d %v", path, rec.Code, rec.Header())
		}
	}
}
