// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

func TestDistContainsBuiltApp(t *testing.T) {
	fsys, err := Dist()
	if err != nil {
		t.Fatal(err)
	}
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		t.Fatalf("index.html missing from embedded web app: %v", err)
	}
	if !strings.Contains(string(index), `src="/assets/`) {
		t.Errorf("index.html does not load a script from /assets/ - is this the Vite build output?\n%s", index)
	}
	assets, err := fs.ReadDir(fsys, "assets")
	if err != nil || len(assets) == 0 {
		t.Fatalf("no files under assets/: %v", err)
	}
	for _, f := range []string{
		"fonts/inter-latin-wght-normal.woff2",
		"fonts/space-grotesk-latin-wght-normal.woff2",
		"fonts/jetbrains-mono-latin-wght-normal.woff2",
	} {
		if _, err := fs.Stat(fsys, f); err != nil {
			t.Errorf("self-hosted font missing: %v", err)
		}
	}
}

// The web app must not make requests to third-party hosts (M0 acceptance).
// HTML and CSS are where such requests would come from (link, script, @import,
// url()); the JS bundle is skipped because React embeds documentation URLs in
// error strings that are never fetched.
func TestDistMakesNoThirdPartyRequests(t *testing.T) {
	fsys, err := Dist()
	if err != nil {
		t.Fatal(err)
	}
	absoluteURL := regexp.MustCompile(`(?i)(https?:)?//[a-z0-9.-]+\.[a-z]{2,}`)
	err = fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(name, ".html") && !strings.HasSuffix(name, ".css") {
			return nil
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		if m := absoluteURL.Find(data); m != nil {
			t.Errorf("%s references an external host: %s", name, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
