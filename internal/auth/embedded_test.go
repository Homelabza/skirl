// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
)

// SEC2, XSS3: what counts as a page's picture, frame or script, and that
// such a request never carries ntfy credentials (internal/api/reader_test.go
// has the routes).
func TestEmbeddedLoad(t *testing.T) {
	for _, c := range []struct {
		name   string
		header map[string]string
		want   bool
	}{
		{"curl, the apps, Home Assistant", map[string]string{"Accept": "*/*"}, false},
		{"no headers at all", nil, false},
		{"a client asking for JSON", map[string]string{"Accept": "application/json"}, false},
		{"fetch, XHR, EventSource", map[string]string{"Sec-Fetch-Dest": "empty", "Accept": "image/png"}, false},
		{"a WebSocket", map[string]string{"Sec-Fetch-Dest": "websocket"}, false},
		{"the address opened in a tab", map[string]string{"Sec-Fetch-Dest": "document", "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8"}, false},
		{"a navigation without Sec-Fetch (Chrome over plain HTTP)", map[string]string{"Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8"}, false},
		{"an img", map[string]string{"Sec-Fetch-Dest": "image"}, true},
		{"an img, any case and spacing", map[string]string{"Sec-Fetch-Dest": " Image "}, true},
		{"a script", map[string]string{"Sec-Fetch-Dest": "script"}, true},
		{"an iframe", map[string]string{"Sec-Fetch-Dest": "iframe"}, true},
		{"a style sheet", map[string]string{"Sec-Fetch-Dest": "style"}, true},
		{"a video", map[string]string{"Sec-Fetch-Dest": "video"}, true},
		{"a kind not invented yet", map[string]string{"Sec-Fetch-Dest": "hologram"}, true},
		{"an img over plain HTTP, Chrome", map[string]string{"Accept": "image/avif,image/webp,image/apng,image/*,*/*;q=0.8"}, true},
		{"an img, Firefox 128", map[string]string{"Accept": "image/avif,image/webp,image/png,image/svg+xml,image/*;q=0.8,*/*;q=0.5"}, true},
		{"an img, Safari before 16.4", map[string]string{"Accept": "image/webp,image/png,image/svg+xml,image/*;q=0.8,video/*;q=0.8,*/*;q=0.5"}, true},
		{"an img, the Fetch standard's default", map[string]string{"Accept": "image/png,image/svg+xml,image/*;q=0.8,*/*;q=0.5"}, true},
	} {
		r := httptest.NewRequest(http.MethodGet, "/t/json", nil)
		for k, v := range c.header {
			r.Header.Set(k, v)
		}
		if got := EmbeddedLoad(r); got != c.want {
			t.Errorf("%s: EmbeddedLoad = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestNtfyCredentialsIgnoredOnEmbeddedLoads(t *testing.T) {
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("reader:wrong"))
	param := base64.RawURLEncoding.EncodeToString([]byte(basic))
	for _, dest := range []string{"image", "script", "iframe"} {
		r := httptest.NewRequest(http.MethodGet, "/v1/account?auth="+param, nil)
		r.Header.Set("Sec-Fetch-Dest", dest)
		r.Header.Set("Authorization", basic)
		if c := ntfyCredentials(r); c.kind != credNone {
			t.Errorf("%s: credentials read (%v), want none", dest, c.kind)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/v1/account?auth="+param, nil)
	if c := ntfyCredentials(r); c.kind != credPassword || c.username != "reader" {
		t.Errorf("a client's ?auth=: %+v, want the password", c.kind)
	}
	r.Header.Set("Sec-Fetch-Dest", "empty")
	if c := ntfyCredentials(r); c.kind != credPassword {
		t.Errorf("a fetch's ?auth=: %v, want the password", c.kind)
	}
}
