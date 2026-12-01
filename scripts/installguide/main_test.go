// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"strings"
	"testing"
)

const page = "# Guide\n\nhttp://192.168.1.20:8080 in the introduction.\n\n" +
	"<!-- path: lan -->\n## At home\n\n<!-- check -->\n```sh\ncurl -s http://192.168.1.20:8080/v1/health\n```\n\n<!-- output -->\n```text\nok\n```\n<!-- /path -->\n\n" +
	"<!-- path: systemd -->\n## systemd\n\n<!-- run -->\n```sh\ncurl -fsSLO https://raw.githubusercontent.com/homelabza/skirl/v1.0.0/deploy/skirl.service\n```\n<!-- /path -->\n"

// A -replace changes the page where it matches, and one that matches
// nothing in the path followed fails (RC4, section 3, item 1): CI's systemd
// path serves the guide's downloads from the box by -replace, so a page that
// downloads something else (the unit from main, another version) would
// otherwise be followed with its text unchanged and prove nothing.
func TestReplace(t *testing.T) {
	got, err := replace(page, "systemd", []string{"https://raw.githubusercontent.com/homelabza/skirl/v1.0.0/deploy/=>http://127.0.0.1:8099/"})
	if err != nil || !strings.Contains(got, "curl -fsSLO http://127.0.0.1:8099/skirl.service\n") {
		t.Errorf("replace in the path: %v\n%s", err, got)
	}
	got, err = replace(page, "lan", []string{`192.168.1.20=>127.0.0.1`, `curl -s=>curl -fsS\n`})
	if err != nil || strings.Contains(got, "192.168.1.20") || !strings.Contains(got, "curl -fsS\n http://127.0.0.1:8080") {
		t.Errorf("two replaces, everywhere on the page, \\n a new line: %v\n%s", err, got)
	}
	for _, c := range []struct{ path, rep, says string }{
		{"systemd", "https://raw.githubusercontent.com/homelabza/skirl/main/deploy/=>http://127.0.0.1:8099/", "matches nothing in the systemd path"},
		{"systemd", "192.168.1.20=>127.0.0.1", "matches nothing in the systemd path"}, // only outside it
		{"systemd", "no arrow", "want old=>new"},
		{"tunnel", "a=>b", "no <!-- path: tunnel -->"},
	} {
		if _, err := replace(page, c.path, []string{c.rep}); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("-path %s -replace %q: %v, want %q", c.path, c.rep, err, c.says)
		}
	}
}
