// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeReleases is GitHub's releases API for homelabza/skirl as a test sets
// it: the releases it lists (tag, draft), the status it answers with when
// not 200, and every request it was sent.
type fakeReleases struct {
	*httptest.Server
	mu       sync.Mutex
	releases []gitHubRelease
	status   int
	requests []*http.Request
}

func newFakeReleases(t *testing.T, releases ...gitHubRelease) *fakeReleases {
	t.Helper()
	f := &fakeReleases{releases: releases}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requests = append(f.requests, r.Clone(r.Context()))
		if r.Method != http.MethodGet || r.URL.Path != "/repos/homelabza/skirl/releases" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		if f.status != 0 {
			http.Error(w, `{"message":"API rate limit exceeded"}`, f.status)
			return
		}
		per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if per < 1 || page < 1 {
			http.Error(w, `{"message":"bad page"}`, http.StatusBadRequest)
			return
		}
		from, to := min((page-1)*per, len(f.releases)), min(page*per, len(f.releases))
		out := f.releases[from:to]
		if out == nil {
			out = []gitHubRelease{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(f.Close)
	return f
}

// sent is the requests so far, and fails sets the status to answer with
// (0: the releases); both under the lock the handler holds.
func (f *fakeReleases) sent() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*http.Request(nil), f.requests...)
}

func (f *fakeReleases) lists(releases []gitHubRelease) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases = releases
}

func (f *fakeReleases) fails(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.requests = status, nil
}

func published(tags ...string) []gitHubRelease {
	var out []gitHubRelease
	for _, t := range tags {
		out = append(out, gitHubRelease{Tag: t})
	}
	return out
}

// What the release refuses: a published release older than it that the
// list leaves out, and a listed version GitHub has not published. Drafts,
// newer releases and tags that are not Skirl's versions are left out.
func TestPublishedProblems(t *testing.T) {
	never := map[string]string{"1.0.0-rc.1": "built, never published"}
	for _, c := range []struct {
		what     string
		version  string
		versions []string
		releases []gitHubRelease
		want     []string // each problem's start, in order
	}{
		{"listed", "1.0.0-rc.3", []string{"1.0.0-rc.2"}, published("v1.0.0-rc.2"), nil},
		{"listed, with never", "1.0.0", []string{"1.0.0-rc.2", "1.0.0-rc.3"}, published("v1.0.0-rc.2", "v1.0.0-rc.3", "v1.0.0-rc.1"), nil},
		{"a published release missing from the list", "1.0.0", []string{"1.0.0-rc.2"}, published("v1.0.0-rc.2", "v1.0.0-rc.3"),
			[]string{"GitHub has published 1.0.0-rc.3, older than 1.0.0, and scripts/release/published.json lists it under neither"}},
		{"a listed version not on GitHub", "1.0.0-rc.3", []string{"1.0.0-rc.2", "1.0.0-rc.3"}, published("v1.0.0-rc.2"),
			[]string{"scripts/release/published.json lists 1.0.0-rc.3 under versions, and GitHub has no published release of it"}},
		{"both", "1.0.1", []string{"1.0.0-rc.2", "1.0.0-rc.9"}, published("v1.0.0-rc.2", "v1.0.0"),
			[]string{"GitHub has published 1.0.0,", "scripts/release/published.json lists 1.0.0-rc.9 under versions"}},
		{"a draft is not published, unlisted", "1.0.0", []string{"1.0.0-rc.2"}, append(published("v1.0.0-rc.2"), gitHubRelease{Tag: "v1.0.0-rc.3", Draft: true}), nil},
		{"a draft is not published, listed", "1.0.0", []string{"1.0.0-rc.2", "1.0.0-rc.3"}, append(published("v1.0.0-rc.2"), gitHubRelease{Tag: "v1.0.0-rc.3", Draft: true}),
			[]string{"scripts/release/published.json lists 1.0.0-rc.3 under versions"}},
		{"newer releases need not be listed (a fix for an older line)", "1.0.5", []string{"1.0.0-rc.2"}, published("v1.0.0-rc.2", "v1.1.0"), nil},
		{"tags that are not Skirl's versions", "1.0.0", []string{"1.0.0-rc.2"}, published("v1.0.0-rc.2", "nightly", "v1.0.0-test.14", "1.0.0-rc.3"), nil},
		{"no release at all, nothing listed", "1.0.0-rc.2", nil, nil, nil},
	} {
		got := PublishedProblems(c.version, c.versions, never, c.releases)
		ok := len(got) == len(c.want)
		for i := 0; ok && i < len(got); i++ {
			ok = strings.HasPrefix(got[i], c.want[i])
		}
		if !ok {
			t.Errorf("%s: %q, want lines starting %q", c.what, got, c.want)
		}
	}
}

// The releases come from GitHub's API page by page, with the token; any
// answer but a list of releases fails, and so does no answer at all.
func TestGitHubReleases(t *testing.T) {
	var many []gitHubRelease
	for i := range releasesPerPage + 1 {
		many = append(many, gitHubRelease{Tag: fmt.Sprintf("v0.%d.0", i)})
	}
	f := newFakeReleases(t, many...)
	got, err := GitHubReleases(f.Client(), f.URL, "homelabza/skirl", "tok")
	if err != nil || len(got) != len(many) || got[len(got)-1].Tag != many[len(many)-1].Tag {
		t.Fatalf("two pages: %d releases, %v", len(got), err)
	}
	reqs := f.sent()
	if len(reqs) != 2 || reqs[0].Header.Get("Authorization") != "Bearer tok" || reqs[1].URL.Query().Get("page") != "2" {
		t.Fatalf("requests: %d, want 2, the first with the token", len(reqs))
	}
	for _, r := range reqs {
		if r.Method != http.MethodGet {
			t.Errorf("a %s: the check only reads", r.Method)
		}
	}
	// Without a token, none is sent.
	f.fails(0)
	if _, err := GitHubReleases(f.Client(), f.URL, "homelabza/skirl", ""); err != nil || f.sent()[0].Header.Get("Authorization") != "" {
		t.Errorf("no token: %v, Authorization %q", err, f.sent()[0].Header.Get("Authorization"))
	}

	// The API failing fails the check.
	failing := newFakeReleases(t, published("v1.0.0-rc.2")...)
	for _, status := range []int{http.StatusForbidden, http.StatusInternalServerError} {
		failing.fails(status)
		if _, err := GitHubReleases(failing.Client(), failing.URL, "homelabza/skirl", ""); err == nil || !strings.Contains(err.Error(), "HTTP "+strconv.Itoa(status)) {
			t.Errorf("HTTP %d: %v, want an error naming it", status, err)
		}
	}
	notJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }))
	t.Cleanup(notJSON.Close)
	if _, err := GitHubReleases(notJSON.Client(), notJSON.URL, "homelabza/skirl", ""); err == nil || !strings.Contains(err.Error(), "not a list of releases") {
		t.Errorf("not JSON: %v", err)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	addr := gone.URL
	gone.Close()
	if _, err := GitHubReleases(&http.Client{}, addr, "homelabza/skirl", ""); err == nil {
		t.Error("nothing listening: no error")
	}
	// Only GitHub's API: https, or http on this machine (a test's fake).
	for _, base := range []string{"http://api.github.com", "ftp://example.com", "api.github.com", ""} {
		if _, err := GitHubReleases(&http.Client{}, base, "homelabza/skirl", "tok"); err == nil {
			t.Errorf("%q: no error", base)
		}
	}
	if _, err := GitHubReleases(f.Client(), f.URL, "homelabza/skirl?x=1", ""); err == nil {
		t.Error("a repository that is not owner/name: no error")
	}
}
