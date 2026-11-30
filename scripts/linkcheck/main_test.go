// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	for h, want := range map[string]string{
		"Before the first admin exists": "before-the-first-admin-exists",
		"`skirl serve`":                 "skirl-serve",
		"Docker Compose":                "docker-compose",
		"The binary, with systemd":      "the-binary-with-systemd",
		"Coming from ntfy (M6c)":        "coming-from-ntfy-m6c",
		"Golden run (M1, 2026-11-24)":   "golden-run-m1-2026-11-24",
		"Read → write":                  "read--write",
		"Über [links](x.md) too":        "über-links-too",
	} {
		if got := Slug(h); got != want {
			t.Errorf("%q: %q, want %q", h, got, want)
		}
	}
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o750)
		_ = os.WriteFile(p, []byte(body), 0o600)
	}
	write("a.md", "# A\n\n## Same\n\n## Same\n\n[ok](b.md) [ok](b.md#part-two) [ok](#same-1) [ok](sub/) [web](https://example.com/x)\n"+
		"[bad](missing.md) [bad](b.md#nope)\n\n```\n[in code](nowhere.md)\n```\n`[inline](nowhere.md)`\n")
	write("b.md", "# B\n\n## Part two\n")
	write("sub/c.md", "[up](../a.md#a)\n")
	problems, n, err := check(dir)
	if err != nil || n != 3 {
		t.Fatalf("%v %d", err, n)
	}
	got := strings.Join(problems, "\n")
	if len(problems) != 2 || !strings.Contains(got, "missing.md: no such file") || !strings.Contains(got, "b.md#nope: no heading") {
		t.Errorf("problems:\n%s", got)
	}
}
