// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// The routes whose answers may be gzipped, and no other: none of them
// carries message text or a secret (compress.go). Adding one here is a
// decision about BREACH, not a convenience.
var gzipRoutes = []string{
	"GET /api/v1/users",
	"GET /api/v1/topics",
	"GET /api/v1/topics/{name}",
	"GET /api/v1/admin/diagnostics",
	"GET /api/v1/admin/devices",
	"GET /api/v1/admin/overview",
	"GET /api/v1/admin/topics",
	"GET /api/v1/templates",
	"GET /api/v1/admin/templates",
}

func TestOnlyTheListedRoutesAreCompressed(t *testing.T) {
	hs := newHarness(t)
	var got []string
	for _, r := range hs.h.nativeRoutes {
		if r.gzip {
			got = append(got, r.pattern)
		}
	}
	if !slices.Equal(got, gzipRoutes) {
		t.Fatalf("compressed routes %v, want %v", got, gzipRoutes)
	}
}

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestTopicListIsGzippedWhenAcceptedAndLarge(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	for i := range 30 {
		hs.publish(fmt.Sprintf("backups-%02d", i), "done", nil)
	}
	plain := hs.api(http.MethodGet, "/api/v1/topics", "", admin)
	if plain.Code != 200 || plain.Header().Get("Content-Encoding") != "" || plain.Body.Len() < gzipMin {
		t.Fatalf("plain: %d %q, %d bytes", plain.Code, plain.Header().Get("Content-Encoding"), plain.Body.Len())
	}
	if plain.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("plain answer without Vary: %v", plain.Header())
	}
	gz := hs.api(http.MethodGet, "/api/v1/topics", "", with(admin, "Accept-Encoding", "gzip, deflate, br"))
	if gz.Code != 200 || gz.Header().Get("Content-Encoding") != "gzip" || gz.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("gzip: %d %v", gz.Code, gz.Header())
	}
	if gz.Header().Get("Content-Length") != fmt.Sprint(gz.Body.Len()) || gz.Body.Len() >= plain.Body.Len() {
		t.Fatalf("gzip: Content-Length %q for %d bytes (plain %d)", gz.Header().Get("Content-Length"), gz.Body.Len(), plain.Body.Len())
	}
	if gz.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type %q", gz.Header().Get("Content-Type"))
	}
	if got := gunzip(t, gz.Body.Bytes()); got != plain.Body.String() {
		t.Fatalf("decoded %q\nwant %q", got, plain.Body.String())
	}
	// gzip;q=0 refuses it.
	if rec := hs.api(http.MethodGet, "/api/v1/topics", "", with(admin, "Accept-Encoding", "br, gzip;q=0")); rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("gzip;q=0 got %q", rec.Header().Get("Content-Encoding"))
	}
}

func TestSmallAnswersAndErrorsAreNotCompressed(t *testing.T) {
	hs := newHarness(t)
	admin := with(hs.adminSession(), "Accept-Encoding", "gzip")
	rec := hs.api(http.MethodGet, "/api/v1/topics", "", admin)
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "" || rec.Body.Len() >= gzipMin {
		t.Fatalf("small list: %d %q %d bytes", rec.Code, rec.Header().Get("Content-Encoding"), rec.Body.Len())
	}
	rec = hs.api(http.MethodGet, "/api/v1/topics/"+strings.Repeat("x", 60), "", admin)
	if rec.Code != 404 || rec.Header().Get("Content-Encoding") != "" || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("missing topic: %d %q %s", rec.Code, rec.Header().Get("Content-Encoding"), rec.Body)
	}
}

// Messages and tokens are never compressed, however large.
func TestMessagesAndTokensAreNeverCompressed(t *testing.T) {
	hs := newHarness(t)
	session := hs.adminSession()
	admin := with(session, "Accept-Encoding", "gzip")
	hs.api(http.MethodPut, "/api/v1/topics/codes/subscription", "", session)
	for i := range 20 {
		hs.publish("codes", fmt.Sprintf("Your sign-in code is %06d. It is valid for ten minutes.", i), nil)
	}
	for _, path := range []string{"/api/v1/messages", "/api/v1/messages?q=code", "/api/v1/admin/deliveries"} {
		rec := hs.api(http.MethodGet, path, "", admin)
		if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: %d encoding %q", path, rec.Code, rec.Header().Get("Content-Encoding"))
		}
	}
	if rec := hs.api(http.MethodGet, "/api/v1/messages", "", admin); rec.Body.Len() < gzipMin {
		t.Fatalf("the message list is only %d bytes: the test proves nothing", rec.Body.Len())
	}
	rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"`+strings.Repeat("n", 60)+`","can_publish":true}`, admin)
	if rec.Code != 201 || rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("token: %d %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
}

func TestAcceptsGzip(t *testing.T) {
	for _, c := range []struct {
		header string
		want   bool
	}{
		{"gzip", true}, {"gzip, deflate, br, zstd", true}, {"x-gzip", true}, {"GZIP;q=0.5", true},
		{"*", true}, {"br, *;q=0.1", true}, {"gzip;q=0", false}, {"*;q=0", false}, {"gzip;q=0, *", false},
		{"br", false}, {"identity", false}, {"", false}, {"gzip;q=nonsense", false},
	} {
		if got := acceptsGzip(c.header); got != c.want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", c.header, got, c.want)
		}
	}
}

// with returns header plus one more field.
func with(header map[string]string, k, v string) map[string]string {
	out := map[string]string{k: v}
	for hk, hv := range header {
		out[hk] = hv
	}
	return out
}
