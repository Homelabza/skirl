// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"
	"regexp"
	"testing"
)

// fromLines is a Dockerfile's FROM lines: the image of each stage by its
// name, the last one (the runtime) as "".
func fromLines(t *testing.T, path string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^FROM\s+(?:--platform=\S+\s+)?(\S+)(?:\s+AS\s+(\S+))?\s*$`)
	out := map[string]string{}
	for _, m := range re.FindAllSubmatch(b, -1) {
		out[string(m[2])] = string(m[1])
	}
	return out
}

// The companion is built on the server's images (docs/specs/T1c.md,
// section 1): the same Go and runtime images, pinned to the same digests,
// in the FROM lines, where Dependabot updates them (it reads no ARG).
func TestSameBaseImages(t *testing.T) {
	server, companion := fromLines(t, "../../Dockerfile"), fromLines(t, "Dockerfile")
	for _, stage := range []string{"build", ""} {
		s, c := server[stage], companion[stage]
		if s == "" || s != c || !regexp.MustCompile(`^[a-z0-9./_-]+:[\w.-]+@sha256:[0-9a-f]{64}$`).MatchString(s) {
			t.Errorf("stage %q: the server's %q, the companion's %q (both tag@sha256:digest, the same)", stage, s, c)
		}
	}
}
