// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Setting 15 as a stranger meets it: ghcr.io's anonymous pull token for an
// image, then the manifest of the current version's tag with that token. No
// account and no scope, so it answers for the owner as for anyone. What
// ghcr.io answers (recorded on 2026-12-01; registry_test.go's fake answers
// the same):
//
//   - a public image: the token request 200 {"token": "…"}; the manifest
//     200, an OCI image index;
//   - a name it shows no stranger, private or not there (it answers both
//     alike): the token request 403
//     {"errors":[{"code":"DENIED","message":"requested access to the resource is denied"}]};
//   - a public image without that tag: the manifest 404
//     {"errors":[{"code":"MANIFEST_UNKNOWN","message":"manifest unknown"}]},
//     which it also answers when the Accept headers leave out the index.

// ghcr is the registry the install guide names. $GHCR names another
// (tests use it).
const ghcr = "https://ghcr.io"

// manifestTypes are what a pull accepts: an image index or a manifest list
// (both images are built for two platforms), or a single image.
var manifestTypes = []string{
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.v2+json",
}

var (
	// A tag as the OCI distribution spec allows it, and an owner as GitHub does.
	tagPattern   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	ownerPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// registryGet makes a GET request with no credentials but header's.
func (c Checker) registryGet(url string, header http.Header) (int, string, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, "", nil, err
	}
	req.Header = header
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, "", nil, err
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), body, nil
}

// said is a registry's answer in a few words: the status, and the code and
// message of its first error.
func said(status int, body []byte) string {
	var v struct {
		Errors []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(body, &v) == nil && len(v.Errors) > 0 {
		return fmt.Sprintf("HTTP %d, %s: %s", status, v.Errors[0].Code, v.Errors[0].Message)
	}
	return fmt.Sprintf("HTTP %d", status)
}

// imagePublic: anyone can pull ghcr.io/<owner>/<name> at the version in
// VERSION, with no account.
func (c Checker) imagePublic(name string) Result {
	owner := strings.ToLower(c.Org)
	image := "ghcr.io/" + owner + "/" + name
	if !ownerPattern.MatchString(owner) {
		return Result{"cannot check", fmt.Sprintf("%q is not an owner ghcr.io knows", c.Org), ""}
	}
	if !tagPattern.MatchString(c.Version) {
		return Result{"cannot check", fmt.Sprintf("whether a stranger can pull %s: VERSION holds no version (%q)", image, c.Version), "cat VERSION"}
	}
	base := c.Registry
	if base == "" {
		base = ghcr
	}
	tokenURL := base + "/token?scope=repository:" + owner + "/" + name + ":pull"
	manifestURL := base + "/v2/" + owner + "/" + name + "/manifests/" + c.Version
	accept := strings.Join(manifestTypes, ", ")
	cmd := fmt.Sprintf(`curl -sS -H "Authorization: Bearer $(curl -sS '%s' | jq -r .token)" -H 'Accept: %s' %s`, tokenURL, accept, manifestURL)

	status, _, body, err := c.registryGet(tokenURL, http.Header{})
	switch {
	case err != nil:
		return Result{"cannot check", "could not ask ghcr.io for a stranger's pull token for " + image + ": " + err.Error(), cmd}
	case status == 401 || status == 403 || status == 404:
		return fail(fmt.Sprintf("%s is not public, or not there: ghcr.io refuses a stranger a pull token (%s). The package's settings → Change visibility → Public", image, said(status, body)), cmd)
	case status != 200:
		return Result{"cannot check", "ghcr.io did not answer the pull token request for " + image + ": " + said(status, body), cmd}
	}
	var tok struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(body, &tok) != nil || tok.Token == "" {
		return Result{"cannot check", "ghcr.io's answer to the pull token request for " + image + " holds no token", cmd}
	}

	status, ctype, body, err := c.registryGet(manifestURL, http.Header{"Authorization": {"Bearer " + tok.Token}, "Accept": {accept}})
	at := image + ":" + c.Version
	switch {
	case err != nil:
		return Result{"cannot check", "could not ask ghcr.io for the manifest of " + at + ": " + err.Error(), cmd}
	case status == 200:
		if mt, _, _ := mime.ParseMediaType(ctype); !slices.Contains(manifestTypes, mt) {
			return Result{"cannot check", fmt.Sprintf("ghcr.io answered for the manifest of %s with %q, not a manifest", at, ctype), cmd}
		}
		return pass(at+" is public: anyone can pull it, with no account", cmd)
	case status == 404:
		return fail(fmt.Sprintf("%s is not there: a stranger gets a pull token for %s, but not this version (%s). VERSION names a version not published yet?", at, image, said(status, body)), cmd)
	case status == 401 || status == 403:
		return fail(fmt.Sprintf("%s is not public: ghcr.io gives a stranger a pull token, then refuses the manifest (%s)", at, said(status, body)), cmd)
	}
	return Result{"cannot check", "ghcr.io did not answer for the manifest of " + at + ": " + said(status, body), cmd}
}
