// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Every top-level page of the web app is a reserved topic name. One that is
// not is a topic to the server: a direct visit (a reload, a bookmark, a new
// tab) without an HTML Accept header gets 404, and anyone may publish to it
// (seen in the T1a round with /help and /connect).
func TestTheWebAppsPagesAreReserved(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "router.tsx"))
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]bool{}
	for _, m := range regexp.MustCompile(`path: '/([^/':*]+)`).FindAllStringSubmatch(string(src), -1) {
		pages[m[1]] = true
	}
	if len(pages) < 10 || !pages["inbox"] || !pages["help"] {
		t.Fatalf("read %d top-level pages from router.tsx (%v): the pattern no longer matches it", len(pages), pages)
	}
	hs := newHarness(t)
	for p := range pages {
		if !isReserved(p) {
			t.Errorf("/%s is a page of the web app (web/src/router.tsx) but not a reserved topic name (topics.go)", p)
			continue
		}
		// It is the web app, whatever the Accept header, and no topic.
		if rec := hs.do(http.MethodGet, "/"+p, "", map[string]string{"Accept": "*/*"}); rec.Body.String() != "web app" {
			t.Errorf("GET /%s without an HTML Accept: %d %q", p, rec.Code, rec.Body)
		}
		assertError(t, hs.do(http.MethodPost, "/"+p, "x", nil), 400, 40010)
		assertError(t, hs.do(http.MethodGet, "/"+p+"/json?poll=1", "", nil), 400, 40010)
	}
}
