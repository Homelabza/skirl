// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"encoding/json"
	"io/fs"
	"regexp"
)

// BuildFile is where the web app's build writes its id (web/vite.config.ts):
// {"build":"<id>"}, the id the build's service worker reports with its
// receipts (docs/specs/T5.md, section 2).
const BuildFile = "build.json"

// maxBuildFile bounds what Build reads: the file is a few bytes.
const maxBuildFile = 1 << 10

var buildID = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,63}$`)

// ValidBuild reports whether s can be a build id: 1 to 64 letters, digits
// and . _ + -, starting with a letter or a digit. The build of today is a
// time in milliseconds, base 36: its commit's (web/tools/buildId.ts).
func ValidBuild(s string) bool { return buildID.MatchString(s) }

// Build is the web app's build id, from fsys's build.json: what every
// device's service worker should be. It is "" when the file is not there
// (the Vite dev server, or a test's web app), cannot be read, or holds no
// valid id: the server then knows no build, and no device needs an update.
func Build(fsys fs.FS) string {
	if fsys == nil {
		return ""
	}
	info, err := fs.Stat(fsys, BuildFile)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBuildFile {
		return ""
	}
	raw, err := fs.ReadFile(fsys, BuildFile)
	if err != nil {
		return ""
	}
	var v struct {
		Build string `json:"build"`
	}
	if json.Unmarshal(raw, &v) != nil || !ValidBuild(v.Build) {
		return ""
	}
	return v.Build
}
