// SPDX-License-Identifier: AGPL-3.0-only

package main

// The version before VERSION (P1, section 2, item 4). Help's Upgrading page
// shows how to go back to the version a person ran before an upgrade, with
// that version's image and archive, so it must name one that exists. Which
// versions exist is not in the tree: a source archive has no git history,
// CI's checkout fetches no tags, and a tag does not mean a release was
// published (v1.0.0-rc.1 is tagged; its draft was never published). So
// published.json lists the versions whose release was published, and the
// page names the newest of them older than VERSION (PreviousVersion), where
// helpfacts.json's "previous version" entries say. install-docs writes it,
// with VERSION; TestInstallDocsAreCurrent and web/tools/helpVersions.test.ts
// fail for any other. The list is kept by hand, and release.yml's plan
// refuses to release while it is not what GitHub has published
// (checkpublished.go).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const publishedFile = "scripts/release/published.json"

// ReadPublished is the versions published.json lists under root, checked:
// each one a version the release workflow publishes (MAJOR.MINOR.PATCH or
// MAJOR.MINOR.PATCH-rc.N), listed once, and none of those it lists as
// never published.
func ReadPublished(root string) ([]string, error) {
	versions, _, err := readPublishedTable(root)
	return versions, err
}

// readPublishedTable is published.json's versions and never (version: why),
// checked as ReadPublished says.
func readPublishedTable(root string) ([]string, map[string]string, error) {
	b, err := os.ReadFile(filepath.Join(root, publishedFile)) //nolint:gosec // G304: the repository's own list
	if err != nil {
		return nil, nil, err
	}
	var table struct {
		Versions []string          `json:"versions"`
		Never    map[string]string `json:"never"`
	}
	if err := json.Unmarshal(b, &table); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", publishedFile, err)
	}
	seen := map[string]bool{}
	for _, v := range table.Versions {
		if _, _, err := parseRelease(v); err != nil || strings.HasPrefix(v, "v") {
			return nil, nil, fmt.Errorf("%s: %q is not a version the release workflow publishes (MAJOR.MINOR.PATCH or MAJOR.MINOR.PATCH-rc.N)", publishedFile, v)
		}
		if seen[v] {
			return nil, nil, fmt.Errorf("%s lists %s twice", publishedFile, v)
		}
		if why, never := table.Never[v]; never {
			return nil, nil, fmt.Errorf("%s lists %s as published, and as never published (%s)", publishedFile, v, why)
		}
		seen[v] = true
	}
	return table.Versions, table.Never, nil
}

// PreviousVersion is the version Help names for going back from version:
// the newest published one older than it; for a release, the newest
// published release older than it when there is one (from 1.0.1, 1.0.0
// rather than 1.0.1-rc.1). With none older, the first release published,
// version itself: the one there is.
func PreviousVersion(version string, published []string) string {
	newest, release := "", ""
	for _, p := range published {
		if compareVersions(p, version) >= 0 {
			continue
		}
		if newest == "" || compareVersions(p, newest) > 0 {
			newest = p
		}
		if !strings.Contains(p, "-") && (release == "" || compareVersions(p, release) > 0) {
			release = p
		}
	}
	switch {
	case !strings.Contains(version, "-") && release != "":
		return release
	case newest != "":
		return newest
	}
	return version
}
