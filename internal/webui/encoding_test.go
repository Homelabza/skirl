// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

// A text file long enough that its copies are smaller, the build's copies
// beside some files, none beside others (gzip is then made at start).
var bigJS = strings.Repeat(`console.log("skirl is a notification server");`, 200)

func encodedFS() fstest.MapFS {
	fsys := testFS()
	fsys["index.html"] = &fstest.MapFile{Data: []byte(indexHTML + strings.Repeat("<!-- the app -->", 100))}
	fsys["assets/main-abc.js"] = &fstest.MapFile{Data: []byte(bigJS)}
	fsys["assets/main-abc.js.br"] = &fstest.MapFile{Data: []byte("brotli bytes of main")}
	fsys["assets/main-abc.js.gz"] = &fstest.MapFile{Data: []byte("gzip bytes of main")}
	fsys["assets/plain-abc.css"] = &fstest.MapFile{Data: []byte(strings.Repeat("body{color:red}", 100))}
	fsys["fonts/big.woff2"] = &fstest.MapFile{Data: bytes.Repeat([]byte("wOF2"), 500)}
	fsys["fonts/big.woff2.br"] = &fstest.MapFile{Data: []byte("never used")}
	return fsys
}

func newEncodedHandler(t *testing.T) http.Handler {
	t.Helper()
	h, err := New(encodedFS(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestServesTheBuildsCopiesByAcceptEncoding(t *testing.T) {
	h := newEncodedHandler(t)
	for _, c := range []struct{ accept, enc, body string }{
		{"gzip, deflate, br, zstd", "br", "brotli bytes of main"},
		{"br;q=0.5, gzip", "gzip", "gzip bytes of main"},
		{"gzip", "gzip", "gzip bytes of main"},
		{"x-gzip", "gzip", "gzip bytes of main"},
		{"*", "br", "brotli bytes of main"},
		{"*, br;q=0", "gzip", "gzip bytes of main"},
		{"br;q=0, gzip;q=0", "", bigJS},
		{"identity", "", bigJS},
		{"deflate, zstd", "", bigJS},
		{"", "", bigJS},
	} {
		rec := get(h, http.MethodGet, "/assets/main-abc.js", http.Header{"Accept-Encoding": {c.accept}})
		if rec.Code != http.StatusOK || rec.Body.String() != c.body {
			t.Errorf("Accept-Encoding %q: %d %q", c.accept, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Content-Encoding"); got != c.enc {
			t.Errorf("Accept-Encoding %q: Content-Encoding %q, want %q", c.accept, got, c.enc)
		}
		if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Errorf("Accept-Encoding %q: Vary %q", c.accept, got)
		}
		if got := rec.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
			t.Errorf("Accept-Encoding %q: Content-Type %q", c.accept, got)
		}
	}
	// The copies are not paths of their own.
	if rec := get(h, http.MethodGet, "/assets/main-abc.js.br", nil); rec.Code != http.StatusNotFound {
		t.Errorf("GET main-abc.js.br: %d", rec.Code)
	}
}

func TestGzipsAtStartWhatTheBuildDidNotCompress(t *testing.T) {
	h := newEncodedHandler(t)
	rec := get(h, http.MethodGet, "/assets/plain-abc.css", http.Header{"Accept-Encoding": {"br, gzip"}})
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding %q", rec.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(zr)
	if string(got) != strings.Repeat("body{color:red}", 100) {
		t.Fatalf("decoded %q", got)
	}
	// index.html, served for app routes, is compressed too.
	for _, p := range []string{"/", "/inbox"} {
		if rec := get(h, http.MethodGet, p, http.Header{"Accept-Encoding": {"gzip"}}); rec.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s: Content-Encoding %q", p, rec.Header().Get("Content-Encoding"))
		}
	}
}

func TestLeavesCompressedFormatsAlone(t *testing.T) {
	h := newEncodedHandler(t)
	rec := get(h, http.MethodGet, "/fonts/big.woff2", http.Header{"Accept-Encoding": {"br, gzip"}})
	if rec.Header().Get("Content-Encoding") != "" || rec.Header().Get("Vary") != "" || rec.Body.Len() != 2000 {
		t.Fatalf("woff2: encoding %q vary %q, %d bytes", rec.Header().Get("Content-Encoding"), rec.Header().Get("Vary"), rec.Body.Len())
	}
	// Too small to gain: favicon.svg stays as it is, with no Vary.
	rec = get(h, http.MethodGet, "/favicon.svg", http.Header{"Accept-Encoding": {"gzip"}})
	if rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("favicon.svg: Content-Encoding %q", rec.Header().Get("Content-Encoding"))
	}
}

func TestEachEncodingHasItsOwnETag(t *testing.T) {
	h := newEncodedHandler(t)
	tags := map[string]string{}
	for _, accept := range []string{"br", "gzip", "identity"} {
		rec := get(h, http.MethodGet, "/assets/main-abc.js", http.Header{"Accept-Encoding": {accept}})
		tags[accept] = rec.Header().Get("ETag")
	}
	if tags["br"] == tags["gzip"] || tags["br"] == tags["identity"] || tags["gzip"] == tags["identity"] {
		t.Fatalf("tags %v", tags)
	}
	if !strings.HasSuffix(tags["br"], `-br"`) || !strings.HasSuffix(tags["gzip"], `-gz"`) {
		t.Fatalf("tags %v", tags)
	}
	// If-None-Match matches only the encoding that would be sent.
	rec := get(h, http.MethodGet, "/assets/main-abc.js", http.Header{"Accept-Encoding": {"br"}, "If-None-Match": {tags["br"]}})
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 || rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("br revalidation: %d, %d bytes, encoding %q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("ETag") != tags["br"] || rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("304 headers %v", rec.Header())
	}
	rec = get(h, http.MethodGet, "/assets/main-abc.js", http.Header{"Accept-Encoding": {"gzip"}, "If-None-Match": {tags["br"]}})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip with the br tag: %d %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
}

func TestHeadAndRangeOfAnEncodedFile(t *testing.T) {
	h := newEncodedHandler(t)
	rec := get(h, http.MethodHead, "/assets/main-abc.js", http.Header{"Accept-Encoding": {"br"}})
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HEAD: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get("Content-Length") != "20" || rec.Header().Get("Content-Encoding") != "br" {
		t.Fatalf("HEAD headers %v", rec.Header())
	}
	rec = get(h, http.MethodGet, "/assets/main-abc.js", http.Header{"Accept-Encoding": {"br"}, "Range": {"bytes=0-5"}})
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "brotli" {
		t.Fatalf("Range: %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Range") != "bytes 0-5/20" || rec.Header().Get("Content-Encoding") != "br" {
		t.Fatalf("Range headers %v", rec.Header())
	}
	rec = get(h, http.MethodGet, "/assets/main-abc.js", http.Header{"Range": {"bytes=0-5"}})
	if rec.Code != http.StatusPartialContent || rec.Body.String() != bigJS[:6] {
		t.Fatalf("Range, not encoded: %d %q", rec.Code, rec.Body.String())
	}
	// An unsatisfiable range is an error without an encoding.
	rec = get(h, http.MethodGet, "/assets/main-abc.js", http.Header{"Accept-Encoding": {"br"}, "Range": {"bytes=900-"}})
	if rec.Code != http.StatusRequestedRangeNotSatisfiable || rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("bad Range: %d encoding %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
}

func TestNegotiate(t *testing.T) {
	both := map[string]variant{encBrotli: {}, encGzip: {}}
	gzOnly := map[string]variant{encGzip: {}}
	for _, c := range []struct {
		header string
		have   map[string]variant
		want   string
	}{
		{"br, gzip", both, "br"},
		{"gzip, br", both, "br"},
		{"gzip;q=1.0, br;q=0.9", both, "gzip"},
		{"BR;Q=0.8, GZIP;q=0.2", both, "br"},
		{"br", gzOnly, ""},
		{"br, gzip", gzOnly, "gzip"},
		{"gzip;q=0", both, ""},
		{"gzip;q=nonsense", both, ""},
		{"gzip;q=2", both, ""},
		{"*;q=0.1", gzOnly, "gzip"},
		{"br, gzip", nil, ""},
	} {
		if got := negotiate(c.header, c.have); got != c.want {
			t.Errorf("negotiate(%q) = %q, want %q", c.header, got, c.want)
		}
	}
}
