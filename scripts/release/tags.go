// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The moving tags (SEC1 CI6). release.yml pushes each image under its exact
// version only; promote.yml moves MAJOR.MINOR, MAJOR and latest once the
// owner has published the release and every job of its run passed. This is
// which of them move.

var releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.(0|[1-9][0-9]*))?$`)

type semver struct{ major, minor, patch int }

func parseRelease(v string) (semver, bool, error) {
	m := releaseVersion.FindStringSubmatch(strings.TrimPrefix(v, "v"))
	if m == nil {
		return semver{}, false, fmt.Errorf("%q is not a release version (MAJOR.MINOR.PATCH or MAJOR.MINOR.PATCH-rc.N)", v)
	}
	n := func(s string) int { i, _ := strconv.Atoi(s); return i }
	return semver{n(m[1]), n(m[2]), n(m[3])}, m[4] != "", nil
}

func (a semver) less(b semver) bool {
	if a.major != b.major {
		return a.major < b.major
	}
	if a.minor != b.minor {
		return a.minor < b.minor
	}
	return a.patch < b.patch
}

// MovingTags is the tags that move to version's images, given the versions
// of the releases already published (v1.2.3 or 1.2.3; pre-releases and
// anything else among them are ignored):
//
//   - a pre-release moves none (its images keep only their exact version);
//   - MAJOR.MINOR moves to the newest release of that minor version, so a
//     fix for 1.0 published after 1.1.0 moves 1.0 and nothing else;
//   - MAJOR (not for 0.x) to the newest of that major version;
//   - latest to the newest release of all.
func MovingTags(version string, published []string) ([]string, error) {
	v, pre, err := parseRelease(version)
	if err != nil {
		return nil, err
	}
	if pre {
		return nil, nil
	}
	newestMinor, newestMajor, newest := true, true, true
	for _, p := range published {
		o, opre, err := parseRelease(p)
		if err != nil || opre || !v.less(o) {
			continue
		}
		newest = false
		if o.major == v.major {
			newestMajor = false
			if o.minor == v.minor {
				newestMinor = false
			}
		}
	}
	var tags []string
	if newestMinor {
		tags = append(tags, fmt.Sprintf("%d.%d", v.major, v.minor))
	}
	if newestMajor && v.major > 0 {
		tags = append(tags, strconv.Itoa(v.major))
	}
	if newest {
		tags = append(tags, "latest")
	}
	return tags, nil
}
