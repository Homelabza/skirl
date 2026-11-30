// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestWrongSettingIsOneLine(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run(nil, func(k string) string {
		return map[string]string{"SKIRL_URL": "https://notify.example.com/docker", "SKIRL_TOKEN": "tk_••••••••••••"}[k]
	}, &out, &errOut)
	if code != 2 || strings.Count(errOut.String(), "\n") != 1 || !strings.HasPrefix(errOut.String(), "skirl-docker: SKIRL_TOKEN is the placeholder") {
		t.Errorf("%d %q", code, errOut.String())
	}
	errOut.Reset()
	if code := run([]string{"check"}, func(string) string { return "" }, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "SKIRL_URL is not set") {
		t.Errorf("%d %q", code, errOut.String())
	}
}

func TestVersionAndUnknown(t *testing.T) {
	var out, errOut bytes.Buffer
	if run([]string{"version"}, nil, &out, &errOut) != 0 || !strings.HasPrefix(out.String(), "skirl-docker ") {
		t.Errorf("%q", out.String())
	}
	if run([]string{"restart"}, nil, &out, &errOut) != 2 || !strings.Contains(errOut.String(), `unknown command "restart"`) {
		t.Errorf("%q", errOut.String())
	}
}
