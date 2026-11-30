// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"strings"
	"testing"
)

func TestShips(t *testing.T) {
	for path, want := range map[string]bool{
		"cmd/skirl/main.go":                        true,
		"cmd/skirl-docker/main.go":                 true,
		"internal/tmpl/builtin/docker.yml":         true,
		"internal/store/migrations/0012_x.sql":     true,
		"go.mod":                                   true,
		"web/src/routes/Help.tsx":                  true,
		"web/package-lock.json":                    true,
		"Dockerfile":                               true,
		"cmd/skirl-docker/Dockerfile":              true,
		"deploy/docker-companion/compose.yml":      true,
		"docs/help/docker.md":                      true,
		"internal/api/api_test.go":                 false,
		"internal/tmpl/testdata/docker/crash.json": false,
		"web/src/topic/snippets.test.ts":           false,
		"web/e2e/docker.spec.ts":                   false,
		"web/tools/help.test.ts":                   false,
		"web/tools/compress.ts":                    true, // makes the .br and .gz files the app ships
		"web/e2e/images.Dockerfile":                false,
		".github/tools/Dockerfile":                 false,
		"test/installbox/Dockerfile":               false,
		"THIRD_PARTY_NOTICES.md":                   true, // in every archive and image
		"LICENSE":                                  true,
		".github/workflows/ci.yml":                 false,
		"scripts/release/main.go":                  false,
		"docs/install.md":                          false,
		"docs/specs/T1c.md":                        false,
		"README.md":                                false,
		"CONTRIBUTING.md":                          false,
		"Makefile":                                 false,
		"VERSION":                                  false,
		"CHANGELOG.md":                             false,
	} {
		if Ships(path) != want {
			t.Errorf("Ships(%s) = %v, want %v", path, !want, want)
		}
	}
}

func TestCheckBump(t *testing.T) {
	ok := func(changed []string, was, now string) {
		t.Helper()
		if err := CheckBump(changed, was, now); err != nil {
			t.Errorf("%v %s→%s: %v", changed, was, now, err)
		}
	}
	bad := func(changed []string, was, now, says string) {
		t.Helper()
		err := CheckBump(changed, was, now)
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%v %s→%s: %v, want it to say %q", changed, was, now, err, says)
		}
	}
	// Docs only, CI only, tests only: nothing to do.
	ok([]string{"docs/install.md", "README.md"}, "1.0.0-test.6", "1.0.0-test.6")
	ok([]string{".github/workflows/ci.yml", "scripts/release/main.go"}, "1.0.0-test.6", "1.0.0-test.6")
	ok([]string{"internal/api/api_test.go", "web/e2e/live.spec.ts"}, "1.0.0-test.6", "1.0.0-test.6")
	// What ships, with the version raised and the changelog touched.
	ok([]string{"internal/api/api.go", "VERSION", "CHANGELOG.md"}, "1.0.0-test.6", "1.0.0-test.7")
	ok([]string{"web/src/App.tsx", "VERSION", "CHANGELOG.md"}, "1.0.0-test.9", "1.0.0-rc.1")
	ok([]string{"cmd/skirl/main.go", "VERSION", "CHANGELOG.md"}, "", "1.0.0-test.6") // the PR that adds VERSION
	// What ships without them.
	bad([]string{"internal/api/api.go"}, "1.0.0-test.6", "1.0.0-test.6", "raise VERSION (1.0.0-test.6 → 1.0.0-test.7")
	bad([]string{"internal/api/api.go", "VERSION"}, "1.0.0-test.6", "1.0.0-test.7", "CHANGELOG.md")
	bad([]string{"docs/help/docker.md", "CHANGELOG.md"}, "1.0.0-test.6", "1.0.0-test.6", "raise VERSION")
	bad([]string{"deploy/x.yml", "VERSION", "CHANGELOG.md"}, "1.0.0-rc.1", "1.0.0-test.7", "make VERSION go up")
	bad([]string{"internal/a.go", "internal/b.go", "internal/c.go", "internal/d.go", "internal/e.go"}, "1.0.0-test.6", "1.0.0-test.6", "and 2 more")
	// A test build goes in docs/testing/test-builds.md, the record of the
	// private builds; after the first release candidate, the next one is
	// named, and nothing goes there.
	bad([]string{"internal/api/api.go"}, "1.0.0-test.14", "1.0.0-test.14", "; and add the build to docs/testing/test-builds.md")
	bad([]string{"internal/api/api.go"}, "1.0.0-rc.1", "1.0.0-rc.1", "raise VERSION (1.0.0-rc.1 → 1.0.0-rc.2, CONTRIBUTING.md")
	bad([]string{"internal/api/api.go", "VERSION", "CHANGELOG.md"}, "1.0.0-rc.1", "1.0.0-test.15", "make VERSION go up: it was 1.0.0-rc.1")
	bad([]string{"internal/api/api.go", "VERSION"}, "1.0.0-rc.1", "1.0.0-rc.2", "CHANGELOG.md")
	ok([]string{"internal/api/api.go", "VERSION", "CHANGELOG.md"}, "1.0.0-test.14", "1.0.0-rc.1") // this pull request
	ok([]string{"internal/api/api.go", "VERSION", "CHANGELOG.md"}, "1.0.0-rc.1", "1.0.0-rc.2")
	ok([]string{"internal/api/api.go", "VERSION", "CHANGELOG.md"}, "1.0.0-rc.2", "1.0.0")
	for _, was := range []string{"1.0.0-rc.1", "1.0.0"} {
		if err := CheckBump([]string{"internal/api/api.go"}, was, was); err == nil || strings.Contains(err.Error(), "test-builds.md") {
			t.Errorf("after %s: %v; want no docs/testing/test-builds.md in it", was, err)
		}
	}
}

func TestNextBuild(t *testing.T) {
	for v, want := range map[string]string{
		"1.0.0-test.5": "1.0.0-test.6", "1.0.0-test.14": "1.0.0-test.15",
		"1.0.0-rc.1": "1.0.0-rc.2", "1.0.0-rc.9": "1.0.0-rc.10",
		"1.0.0": "the next version", "": "the next version",
	} {
		if got := nextBuild(v); got != want {
			t.Errorf("nextBuild(%q) = %q, want %q", v, got, want)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	order := []string{"0.9.0", "1.0.0-test.1", "1.0.0-test.2", "1.0.0-test.10", "1.0.0-rc.1", "1.0.0-rc.2", "1.0.0", "1.0.1", "1.1.0", "2.0.0-test.1", "2.0.0"}
	for i := 0; i+1 < len(order); i++ {
		if compareVersions(order[i], order[i+1]) >= 0 || compareVersions(order[i+1], order[i]) <= 0 {
			t.Errorf("%s should come before %s", order[i], order[i+1])
		}
	}
	if compareVersions("1.0.0-test.6", "1.0.0-test.6") != 0 {
		t.Error("equal versions")
	}
}

func TestFileVersionPattern(t *testing.T) {
	for v, want := range map[string]bool{
		"1.0.0-test.6": true, "1.0.0-rc.1": true, "1.0.0": true, "1.2.3": true,
		"1.0.0+abc": false, "1.0.0-dryrun.1": false, "v1.0.0": false, "1.0": false, "01.0.0": false, "1.0.0-test": false,
	} {
		if fileVersionPattern.MatchString(v) != want {
			t.Errorf("%q: want %v", v, want)
		}
	}
}
