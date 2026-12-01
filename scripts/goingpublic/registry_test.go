// SPDX-License-Identifier: AGPL-3.0-only

// Setting 15 as a stranger meets it, against a fake ghcr.io that answers as
// the real one did on 2026-12-01 (registry.go), never the real one.

package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const testVersion = "1.0.0-rc.2"

// safeRegistry serves both images at testVersion (TestMain starts it).
var safeRegistry string

func TestMain(m *testing.M) {
	srv := httptest.NewServer(fakeGHCR(map[string][]string{"homelabza/skirl": {testVersion}, "homelabza/skirl-docker": {testVersion}}))
	safeRegistry = srv.URL
	code := m.Run()
	srv.Close()
	os.Exit(code)
}

// registryErr writes an answer as ghcr.io writes its refusals.
func registryErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"errors":[{"code":"` + code + `","message":"` + msg + `"}]}`))
}

// fakeGHCR answers as ghcr.io: a pull token for an image it holds, asked
// with no credentials, and 403 DENIED for any other name (a private one is
// answered alike); with that token, the manifest of a tag it holds when the
// Accept headers take an index, and 404 MANIFEST_UNKNOWN otherwise.
func fakeGHCR(tags map[string][]string) http.HandlerFunc {
	token := func(repo string) string { return base64.StdEncoding.EncodeToString([]byte("v1:" + repo + ":1")) }
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			registryErr(w, http.StatusMethodNotAllowed, "UNSUPPORTED", "method not allowed")
			return
		}
		if r.URL.Path == "/token" {
			repo, ok := strings.CutPrefix(r.URL.Query().Get("scope"), "repository:")
			repo, pull := strings.CutSuffix(repo, ":pull")
			if _, held := tags[repo]; !ok || !pull || !held || r.Header.Get("Authorization") != "" {
				registryErr(w, http.StatusForbidden, "DENIED", "requested access to the resource is denied")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"` + token(repo) + `"}`))
			return
		}
		repo, tag, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v2/"), "/manifests/")
		if _, held := tags[repo]; !ok || !held || r.Header.Get("Authorization") != "Bearer "+token(repo) {
			w.Header().Set("Www-Authenticate", `Bearer realm="https://ghcr.io/token",service="ghcr.io",scope="repository:`+repo+`:pull"`)
			registryErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
			return
		}
		if !strings.Contains(strings.Join(r.Header.Values("Accept"), ","), "application/vnd.oci.image.index.v1+json") {
			registryErr(w, http.StatusNotFound, "MANIFEST_UNKNOWN", "OCI index found, but Accept header does not support OCI indexes")
			return
		}
		for _, t := range tags[repo] {
			if t == tag {
				w.Header().Set("Content-Type", "application/vnd.oci.image.index.v1+json")
				_, _ = w.Write([]byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[]}`))
				return
			}
		}
		registryErr(w, http.StatusNotFound, "MANIFEST_UNKNOWN", "manifest unknown")
	}
}

// Each answer a stranger can get, and the verdict on it: public (pass), not
// public or not there (FAIL), and no answer to judge (cannot check).
func TestTheImagesAsAStrangerSeesThem(t *testing.T) {
	onlySkirl := fakeGHCR(map[string][]string{"homelabza/skirl": {testVersion}})
	olderOnly := fakeGHCR(map[string][]string{"homelabza/skirl": {"1.0.0-rc.1"}, "homelabza/skirl-docker": {testVersion}})
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for _, c := range []struct {
		name     string
		registry http.Handler // nil: the closed server's address
		version  string
		status   string
		want     string
		code     int
	}{
		{"both public", fakeGHCR(map[string][]string{"homelabza/skirl": {testVersion}, "homelabza/skirl-docker": {testVersion}}), testVersion,
			"pass", "ghcr.io/homelabza/skirl-docker:1.0.0-rc.2 is public: anyone can pull it, with no account", 0},
		{"one private or not there", onlySkirl, testVersion,
			"FAIL", "ghcr.io/homelabza/skirl-docker is not public, or not there: ghcr.io refuses a stranger a pull token (HTTP 403, DENIED: requested access to the resource is denied)", 1},
		{"the version not published", olderOnly, testVersion,
			"FAIL", "ghcr.io/homelabza/skirl:1.0.0-rc.2 is not there: a stranger gets a pull token for ghcr.io/homelabza/skirl, but not this version (HTTP 404, MANIFEST_UNKNOWN: manifest unknown)", 1},
		{"a token, then the manifest refused", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/token" {
				_, _ = w.Write([]byte(`{"token":"x"}`))
				return
			}
			registryErr(w, http.StatusForbidden, "DENIED", "requested access to the resource is denied")
		}), testVersion, "FAIL", "ghcr.io/homelabza/skirl:1.0.0-rc.2 is not public: ghcr.io gives a stranger a pull token, then refuses the manifest (HTTP 403, DENIED", 1},
		{"no answer (network)", nil, testVersion, "cannot check", "could not ask ghcr.io for a stranger's pull token for ghcr.io/homelabza/skirl: ", 2},
		{"ghcr.io in trouble", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			registryErr(w, http.StatusServiceUnavailable, "UNAVAILABLE", "service unavailable")
		}), testVersion, "cannot check", "ghcr.io did not answer the pull token request for ghcr.io/homelabza/skirl: HTTP 503, UNAVAILABLE: service unavailable", 2},
		{"a token answer without a token", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`<html>sign in</html>`))
		}), testVersion, "cannot check", "ghcr.io's answer to the pull token request for ghcr.io/homelabza/skirl holds no token", 2},
		{"a manifest answer that is no manifest", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/token" {
				_, _ = w.Write([]byte(`{"token":"x"}`))
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html>`))
		}), testVersion, "cannot check", `ghcr.io answered for the manifest of ghcr.io/homelabza/skirl:1.0.0-rc.2 with "text/html; charset=utf-8", not a manifest`, 2},
		{"no VERSION", onlySkirl, "", "cannot check", `whether a stranger can pull ghcr.io/homelabza/skirl: VERSION holds no version ("")`, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			ch := checker(safe(), nil)
			ch.Version, ch.Registry, ch.HTTP = c.version, closed.URL, &http.Client{Timeout: 5 * time.Second}
			if c.registry != nil {
				srv := httptest.NewServer(c.registry)
				defer srv.Close()
				ch.Registry = srv.URL
			}
			out, code := lines(t, ch)
			if code != c.code {
				t.Errorf("exit %d, want %d:\n%s", code, c.code, strings.Join(out, "\n"))
			}
			has(t, out, c.status, c.want)
		})
	}
}

// The owner without read:packages: the images' visibility is still
// checked, and only which repository they belong to cannot be.
func TestVisibilityNeedsNoScope(t *testing.T) {
	answers := safe()
	answers["orgs/homelabza/packages/container/skirl"] = Response{Status: 403, Body: []byte(`{"message":"You need at least read:packages scope to list packages."}`)}
	delete(answers, "orgs/homelabza/packages/container/skirl-docker") // 404
	out, code := lines(t, checker(answers, nil))
	if code != 2 {
		t.Errorf("exit %d, want 2:\n%s", code, strings.Join(out, "\n"))
	}
	has(t, out, "pass", "ghcr.io/homelabza/skirl:1.0.0-rc.2 is public: anyone can pull it, with no account")
	has(t, out, "pass", "ghcr.io/homelabza/skirl-docker:1.0.0-rc.2 is public")
	has(t, out, "cannot check", "HTTP 403: the signed-in account cannot see it; it needs the read:packages scope of a classic token")
	has(t, out, "cannot check", "which repository ghcr.io/homelabza/skirl-docker belongs to: GitHub answers 404 when nothing is published yet, or when the account lacks the read:packages scope")
	if !strings.HasSuffix(out[len(out)-1], "27 passed, 0 failed, 2 could not be checked.") {
		t.Errorf("totals: %s", out[len(out)-1])
	}
}
