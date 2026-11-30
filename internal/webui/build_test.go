// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"strings"
	"testing"
	"testing/fstest"
)

// The server's worker build is the web app's build.json (docs/specs/T5.md,
// section 2); anything else is no build.
func TestBuild(t *testing.T) {
	for _, c := range []struct {
		name string
		file *fstest.MapFile
		want string
	}{
		{"a build", &fstest.MapFile{Data: []byte(`{"build":"mabc123"}`)}, "mabc123"},
		{"with a newline", &fstest.MapFile{Data: []byte("{\"build\": \"mabc123\"}\n")}, "mabc123"},
		{"no file", nil, ""},
		{"not JSON", &fstest.MapFile{Data: []byte(`mabc123`)}, ""},
		{"no build", &fstest.MapFile{Data: []byte(`{}`)}, ""},
		{"a number", &fstest.MapFile{Data: []byte(`{"build":5}`)}, ""},
		{"markup", &fstest.MapFile{Data: []byte(`{"build":"<b>"}`)}, ""},
		{"too long", &fstest.MapFile{Data: []byte(`{"build":"` + strings.Repeat("a", 65) + `"}`)}, ""},
		{"too big a file", &fstest.MapFile{Data: []byte(`{"build":"mabc123","pad":"` + strings.Repeat(" ", 2000) + `"}`)}, ""},
	} {
		fsys := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
		if c.file != nil {
			fsys[BuildFile] = c.file
		}
		if got := Build(fsys); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := Build(nil); got != "" {
		t.Errorf("no web app: %q", got)
	}
	for s, want := range map[string]bool{"mabc123": true, "1.0.0-test.10+abc": true, strings.Repeat("a", 64): true,
		"": false, "-x": false, "a b": false, "é": false, strings.Repeat("a", 65): false} {
		if ValidBuild(s) != want {
			t.Errorf("ValidBuild(%q) = %v", s, !want)
		}
	}
}
