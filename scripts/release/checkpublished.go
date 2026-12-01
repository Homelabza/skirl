// SPDX-License-Identifier: AGPL-3.0-only

package main

// The release's check of published.json (previous.go). The list of
// published versions is kept by hand, so the release workflow's plan job
// refuses to go ahead when it is not what GitHub has published:
//
//   - every release GitHub shows as published (not a draft) whose version
//     is older than the one being released is listed, under versions or
//     never: otherwise Help's Upgrading page would go back past it;
//   - every version listed under versions is one GitHub shows as published:
//     otherwise the page could name a tag that does not exist.
//
//	go run ./scripts/release check-published [VERSION]   (none: VERSION's own)
//
// It reads the releases of $GITHUB_REPOSITORY from $GITHUB_API_URL
// (GitHub's runners set both; without them homelabza/skirl and
// https://api.github.com), with $GH_TOKEN when it is set, and only reads.
// A token that may not push sees no drafts, and drafts are left out anyway.
// Whatever it cannot read fails the check: it never passes on an answer it
// did not get.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// gitHubRelease is what the check reads of one of GitHub's releases.
type gitHubRelease struct {
	Tag   string `json:"tag_name"`
	Draft bool   `json:"draft"`
}

const (
	releasesPerPage = 100
	// maxReleasePages bounds the pages read: 5000 releases, far beyond Skirl's.
	maxReleasePages = 50
)

// repoName is owner/name as GitHub allows them.
var repoName = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// GitHubReleases is every release of repo the API at base lists, page by
// page. Anything but a 200 with a JSON list is an error.
func GitHubReleases(client *http.Client, base, repo, token string) ([]gitHubRelease, error) {
	if !repoName.MatchString(repo) {
		return nil, fmt.Errorf("%q is not a GitHub repository (owner/name)", repo)
	}
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && (u.Scheme != "http" || !loopbackHost(u.Hostname()))) {
		return nil, fmt.Errorf("%q is not GitHub's API address (https, or http on this machine)", base)
	}
	var all []gitHubRelease
	for page := 1; page <= maxReleasePages; page++ {
		at := fmt.Sprintf("%s/repos/%s/releases?per_page=%d&page=%d", u, repo, releasesPerPage, page)
		req, err := http.NewRequest(http.MethodGet, at, nil) //nolint:gosec // G704: at is GitHub's API, checked above (https, or http on this machine), and repo matches repoName
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req) //nolint:gosec // G704: req is the GET above, to the address checked above
		if err != nil {
			return nil, fmt.Errorf("GitHub's releases of %s: %w", repo, err)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
		_ = res.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("GitHub's releases of %s, page %d: %w", repo, page, err)
		}
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("GitHub's releases of %s, page %d: HTTP %d %s", repo, page, res.StatusCode, firstLine(body))
		}
		var got []gitHubRelease
		if err := json.Unmarshal(body, &got); err != nil {
			return nil, fmt.Errorf("GitHub's releases of %s, page %d: not a list of releases (%w)", repo, page, err)
		}
		all = append(all, got...)
		if len(got) < releasesPerPage {
			return all, nil
		}
	}
	return nil, fmt.Errorf("GitHub's releases of %s: more than %d pages", repo, maxReleasePages)
}

// loopbackHost is localhost or a loopback address: a test's fake API.
func loopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// firstLine is the start of a body, for an error: one line, at most 200 bytes.
func firstLine(b []byte) string {
	s, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// PublishedProblems is what is wrong with published.json's versions and
// never against GitHub's releases, for a release of version: nothing, or
// one line each. Drafts are not published; a release whose tag is not a
// version the release workflow makes is not one of Skirl's and is left out.
func PublishedProblems(version string, versions []string, never map[string]string, releases []gitHubRelease) []string {
	var published []string
	for _, r := range releases {
		if r.Draft || !strings.HasPrefix(r.Tag, "v") {
			continue
		}
		if _, _, err := parseRelease(r.Tag); err == nil {
			published = append(published, strings.TrimPrefix(r.Tag, "v"))
		}
	}
	slices.SortFunc(published, compareVersions)
	published = slices.Compact(published)
	var out []string
	for _, p := range published {
		_, isNever := never[p]
		if compareVersions(p, version) < 0 && !slices.Contains(versions, p) && !isNever {
			out = append(out, fmt.Sprintf("GitHub has published %s, older than %s, and %s lists it under neither versions nor never: add it to versions", p, version, publishedFile))
		}
	}
	for _, v := range versions {
		if !slices.Contains(published, v) {
			out = append(out, fmt.Sprintf("%s lists %s under versions, and GitHub has no published release of it (a draft, or none): take it out until its release is published", publishedFile, v))
		}
	}
	return out
}

// checkPublished is check-published: the repository's published.json
// against GitHub's releases, for a release of version (VERSION's own when
// it is "").
func checkPublished(version string) error {
	if version == "" {
		v, err := FileVersion()
		if err != nil {
			return err
		}
		version = v
	}
	if !fileVersionPattern.MatchString(version) {
		return fmt.Errorf("check-published: %q is not a version", version)
	}
	versions, never, err := readPublishedTable(".")
	if err != nil {
		return err
	}
	base, repo := os.Getenv("GITHUB_API_URL"), os.Getenv("GITHUB_REPOSITORY")
	if base == "" {
		base = "https://api.github.com"
	}
	if repo == "" {
		repo = "homelabza/skirl"
	}
	token := os.Getenv("GH_TOKEN")
	if token == "" {
		token = os.Getenv("GITHUB_TOKEN")
	}
	releases, err := GitHubReleases(&http.Client{Timeout: 30 * time.Second}, base, repo, token)
	if err != nil {
		return fmt.Errorf("cannot check %s against GitHub: %w", publishedFile, err)
	}
	if problems := PublishedProblems(version, versions, never, releases); len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	fmt.Printf("%s: %d versions listed, each published on GitHub, and every release GitHub has published before %s listed\n", publishedFile, len(versions), version)
	return nil
}
