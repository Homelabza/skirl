// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"slices"
	"testing"
)

// Which tags promote.yml moves (SEC1 CI6): none for a pre-release, and only
// to the newest release of each line, so publishing a fix for an older one
// never takes latest or MAJOR back.
func TestMovingTags(t *testing.T) {
	for _, c := range []struct {
		version   string
		published []string
		want      []string
	}{
		{"1.0.0", nil, []string{"1.0", "1", "latest"}},
		{"1.0.0", []string{"v1.0.0"}, []string{"1.0", "1", "latest"}}, // itself, published
		{"1.2.3", []string{"v1.2.2", "v1.1.0", "v0.9.0"}, []string{"1.2", "1", "latest"}},
		{"1.0.5", []string{"v1.1.0", "v1.0.4"}, []string{"1.0"}},
		{"1.1.2", []string{"v2.0.0", "v1.0.9"}, []string{"1.1", "1"}},
		{"2.0.0", []string{"v1.9.9"}, []string{"2.0", "2", "latest"}},
		{"0.3.1", []string{"v0.3.0"}, []string{"0.3", "latest"}},                          // no MAJOR for 0.x
		{"1.0.0", []string{"v1.1.0-rc.1", "v2.0.0-rc.3"}, []string{"1.0", "1", "latest"}}, // pre-releases count for nothing
		{"1.0.0", []string{"not-a-version", "v1.0.0-test.13", "1.5"}, []string{"1.0", "1", "latest"}},
		{"1.0.0-rc.1", nil, nil},
		{"v1.0.0-rc.2", []string{"v0.9.0"}, nil},
	} {
		got, err := MovingTags(c.version, c.published)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("MovingTags(%q, %v) = %v, %v; want %v", c.version, c.published, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "1.0", "1.0.0-test.13", "1.0.0+dryrun.4", "01.0.0", "1.0.0-rc.01", "latest", "1.0.0\n"} {
		if got, err := MovingTags(bad, nil); err == nil {
			t.Errorf("MovingTags(%q) = %v, want an error", bad, got)
		}
	}
}
