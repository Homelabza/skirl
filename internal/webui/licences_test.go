// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"testing"
	"testing/fstest"
)

// RC1, 1.2: the served web app carries the licences, the same bytes as the
// repository's LICENSE and THIRD_PARTY_NOTICES.md (which the archives and
// images ship), at the addresses Help's footer links to. Fails when the
// served copy differs from the files in any byte, when either address
// answers anything but them as plain text under the app's policy, or when
// the app links to an address the server does not serve.
func TestLicencesAreTheRootFiles(t *testing.T) {
	proxied := httptest.NewServer(http.NotFoundHandler()) // with --dev-web, Vite: never asked for the licences
	defer proxied.Close()
	target, _ := url.Parse(proxied.URL)
	for name, h := range map[string]http.Handler{"embedded": newTestHandler(t), "--dev-web": NewDevProxy(target, slog.New(slog.DiscardHandler))} {
		for _, file := range []string{"LICENSE", "THIRD_PARTY_NOTICES.md"} {
			want, err := os.ReadFile("../../" + file)
			if err != nil {
				t.Fatal(err)
			}
			addr := "/licences/" + file
			rec := get(h, http.MethodGet, addr, nil)
			hdr := rec.Header()
			if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), want) {
				t.Errorf("%s %s: %d, %d bytes; want the %d bytes of %s", name, addr, rec.Code, rec.Body.Len(), len(want), file)
			}
			for k, v := range map[string]string{
				"Content-Type": plainText, "Content-Security-Policy": ContentSecurityPolicy, "X-Content-Type-Options": "nosniff",
				"Cache-Control": cacheRevalidate, "Cross-Origin-Resource-Policy": "same-origin",
			} {
				if hdr.Get(k) != v {
					t.Errorf("%s %s: %s %q, want %q", name, addr, k, hdr.Get(k), v)
				}
			}
			// Compressed for whoever takes it, the same text once decoded.
			rec = get(h, http.MethodGet, addr, http.Header{"Accept-Encoding": {"gzip, br"}})
			zr, err := gzip.NewReader(rec.Body)
			if err != nil || rec.Header().Get("Content-Encoding") != encGzip {
				t.Fatalf("%s %s compressed: %s, %v", name, addr, rec.Header().Get("Content-Encoding"), err)
			}
			if got, _ := io.ReadAll(zr); !bytes.Equal(got, want) {
				t.Errorf("%s %s: gzip decodes to %d bytes, not %s", name, addr, len(got), file)
			}
			if rec := get(h, http.MethodHead, addr, nil); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
				t.Errorf("%s HEAD %s: %d, %d bytes", name, addr, rec.Code, rec.Body.Len())
			}
			if rec := get(h, http.MethodGet, addr, http.Header{"If-None-Match": {hdr.Get("ETag")}}); rec.Code != http.StatusNotModified {
				t.Errorf("%s %s again: %d, want 304", name, addr, rec.Code)
			}
		}
		// Nothing else under /licences/ is a file.
		if rec := get(h, http.MethodGet, "/licences/COPYING.txt", nil); name == "embedded" && rec.Code != http.StatusNotFound {
			t.Errorf("%s /licences/COPYING.txt: %d", name, rec.Code)
		}
	}

	// The addresses the app links to (web/src/help/links.ts) are these.
	links, err := os.ReadFile("../../web/src/help/links.ts")
	if err != nil {
		t.Fatal(err)
	}
	var linked, served []string
	for _, m := range regexp.MustCompile(`'(/licences/[^']*)'`).FindAllStringSubmatch(string(links), -1) {
		linked = append(linked, m[1])
	}
	for name := range licenceFiles {
		served = append(served, "/"+name)
	}
	slices.Sort(linked)
	slices.Sort(served)
	if !slices.Equal(linked, served) {
		t.Errorf("the app links to %v; the server serves %v", linked, served)
	}
}

// The licences never come from the web app's build: a file there at one of
// their addresses would be a second copy, and is refused.
func TestLicencesHaveNoCopyInTheBuild(t *testing.T) {
	for name := range licenceFiles {
		fsys := testFS()
		fsys[name] = &fstest.MapFile{Data: []byte("an old copy")}
		if _, err := New(fsys, nil); err == nil {
			t.Errorf("a web app with %s was taken", path.Base(name))
		}
	}
}
