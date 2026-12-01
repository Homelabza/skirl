// SPDX-License-Identifier: AGPL-3.0-only

// The release pipeline's checks: CI3, which SEC2 fixed (docs/specs/SEC2.md),
// and CI4 to CI8, which SEC3 fixed (docs/specs/SEC3.md), each under its SEC1
// proof's name. The helpers that read workflows: workflow_test.go.

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const ciRepoRoot = "../.."

func ciReadLines(t *testing.T, rel string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ciRepoRoot, rel))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(b), "\n")
}

// shellWords splits a command line as sh does for words: quotes are
// removed and their contents joined to what is next to them
// (refs/tags/v"$VERSION" is refs/tags/v$VERSION).
func shellWords(line string) []string {
	var words []string
	var w strings.Builder
	in, quote := false, byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			w.WriteByte(c)
		case c == '"' || c == '\'':
			quote, in = c, true
		case c == '#' && !in:
			return words // a comment: the shell runs none of it
		case c == ' ' || c == '\t':
			if in {
				words = append(words, w.String())
				w.Reset()
				in = false
			}
		default:
			w.WriteByte(c)
			in = true
		}
	}
	if in {
		words = append(words, w.String())
	}
	return words
}

// attestFlags is the flags of a `gh attestation verify` line, with the
// version written as <VERSION> (VERSION's in docs/install.md, written by
// install-docs; $VERSION in the workflow; 1.0.0 in the tests' own lines);
// a flag without a value has "".
func attestFlags(line string) map[string]string {
	versions := []string{"${VERSION}", "$VERSION", "1.0.0"}
	if b, err := os.ReadFile(filepath.Join(ciRepoRoot, versionFile)); err == nil {
		versions = append([]string{strings.TrimSpace(string(b))}, versions...)
	}
	words := shellWords(strings.TrimSpace(line))
	flags := map[string]string{}
	boolean := map[string]bool{"--deny-self-hosted-runners": true, "--bundle-from-oci": true, "--no-public-good": true}
	for i := 3; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") {
			continue // the artifact
		}
		name, value, has := strings.Cut(w, "=")
		if !has && !boolean[name] && i+1 < len(words) {
			i++
			value = words[i]
		}
		if boolean[name] && value == "true" {
			value = ""
		}
		for _, v := range versions {
			value = strings.ReplaceAll(value, v, "<VERSION>")
		}
		flags[name] = value
	}
	return flags
}

// CI3 (attacker 9: whoever can run any workflow in the repository with
// id-token and attestations write, e.g. a stolen collaborator token on an
// unreviewed branch). docs/install.md tells users that `gh attestation verify`
// proves a file "was built by this repository's release workflow from that
// tag". With --repo alone gh accepts a signer identity matching
// (?i)^https://github.com/homelabza/skirl/ and enforces no source ref, so an
// attestation made by any workflow file on any branch passes.
//
// Passing means: every documented and CI verify command names the signer
// exactly, workflow and tag (--cert-identity is compared whole by every gh
// with attestations; --signer-workflow was a prefix until gh 2.102), the
// ref the run started from (--source-ref) and GitHub's runners
// (--deny-self-hosted-runners: tag runs build only there), and the release's
// own verify job runs the same command as docs/install.md. The workflows
// build the signer's address from GitHub's own names (workflowRepoURL), so
// it is the organisation as the certificate spells it.
func TestSEC1_CI3_AttestationVerifyPinsWorkflowAndTag(t *testing.T) {
	want := map[string]string{
		"--repo":                     "homelabza/skirl",
		"--cert-identity":            signerRepoURL + "/.github/workflows/release.yml@refs/tags/v<VERSION>",
		"--source-ref":               "refs/tags/v<VERSION>",
		"--deny-self-hosted-runners": "",
	}
	for _, rel := range []string{"docs/install.md", ".github/workflows/release.yml", ".github/workflows/promote.yml"} {
		n := 0
		for i, line := range ciReadLines(t, rel) {
			if !strings.HasPrefix(strings.TrimSpace(line), "gh attestation verify") {
				continue
			}
			n++
			got := attestFlags(line)
			if strings.HasPrefix(rel, ".github/") {
				id, built := strings.CutPrefix(got["--cert-identity"], "$"+repoURLVar)
				if !built {
					t.Errorf("%s:%d: --cert-identity %s: build it from $%s, not written out", rel, i+1, got["--cert-identity"], repoURLVar)
				}
				got["--cert-identity"] = signerRepoURL + id
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s:%d: %q\n  checks %v\n  want   %v (the release workflow at the tag, started from the tag, on GitHub's runners)",
					rel, i+1, strings.TrimSpace(line), got, want)
			}
		}
		if n == 0 {
			t.Errorf("%s has no gh attestation verify command", rel)
		}
	}
	// Every step that verifies has the address from GitHub's own names.
	for _, rel := range []string{".github/workflows/release.yml", ".github/workflows/promote.yml"} {
		n := 0
		for name, job := range workflowJobs(t, rel) {
			for _, st := range steps(job) {
				if !strings.Contains(strings.Join(st, "\n"), "gh attestation verify") {
					continue
				}
				n++
				if v := field(st, repoURLVar); v != workflowRepoURL {
					t.Errorf("%s, job %s, step %s: env %s is %q, want %q", rel, name, field(st, "name"), repoURLVar, v, workflowRepoURL)
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: no step runs gh attestation verify", rel)
		}
	}
}

// The signer as the certificate names it. Sigstore's certificate for a
// workflow run carries the workflow's address with the organisation as
// GitHub spells it, Homelabza, and gh attestation verify compares
// --cert-identity letter for letter: written homelabza, the release's own
// verify job refused 1.0.0-rc.1's attestations ("verifying with issuer
// \"sigstore.dev\""). Git, --repo, the API and GitHub's web addresses
// ignore case, so nothing else showed it (docs/security/going-public.md,
// step 10).
const (
	signerOwner   = "Homelabza"
	signerRepoURL = "https://github.com/" + signerOwner + "/skirl"
	// repoURLVar is the step's variable the workflows build the address in,
	// and workflowRepoURL what it is set to: the run's own names.
	repoURLVar      = "REPOSITORY_URL"
	workflowRepoURL = "${{ github.server_url }}/${{ github.repository }}"
)

// signerFlag is a flag that names the signer, and where its value starts.
var signerFlag = regexp.MustCompile(`--(?:cert-identity|signer-workflow)(?:-regex)?(?:=|[ \t]+)`)

// signerProblems is what is wrong with line's signer flags: a value that
// names the owner other than as GitHub spells it, or not at all. A value
// with neither a / nor a $ is the next word of a sentence about the flag.
// A workflow's $REPOSITORY_URL is the run's own name (checked in CI3).
func signerProblems(line string) []string {
	var out []string
	for _, loc := range signerFlag.FindAllStringIndex(line, -1) {
		words := shellWords(line[loc[1]:])
		if len(words) == 0 {
			continue
		}
		v := words[0]
		if !strings.ContainsAny(v, "/$") {
			continue
		}
		v = strings.Replace(v, "$"+repoURLVar, signerRepoURL, 1)
		flag := strings.TrimRight(line[loc[0]:loc[1]], "= \t")
		names := regexp.MustCompile(`(?i)`+signerOwner).FindAllString(v, -1)
		if len(names) == 0 {
			out = append(out, fmt.Sprintf("%s %s does not name the owner, %s", flag, v, signerOwner))
		}
		for _, n := range names {
			if n != signerOwner {
				out = append(out, fmt.Sprintf("%s %s names the owner %s, not %s as the signature does", flag, v, n, signerOwner))
				break
			}
		}
	}
	return out
}

// TestSignerIdentityNamesTheOwnerAsGitHubDoes: every --cert-identity and
// --signer-workflow in the repository (its files and the ones not yet
// added, but what .gitignore leaves out) names the owner Homelabza, so a
// documented or a CI command cannot refuse a good release again.
func TestSignerIdentityNamesTheOwnerAsGitHubDoes(t *testing.T) {
	out, err := exec.Command("git", "-C", ciRepoRoot, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	found := 0
	for _, rel := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		b, err := os.ReadFile(filepath.Join(ciRepoRoot, rel))
		if err != nil || slices.Contains(b, 0) {
			continue // removed from the tree but not yet from the index, or not text
		}
		for i, line := range strings.Split(string(b), "\n") {
			if signerFlag.MatchString(line) {
				found++
			}
			for _, p := range signerProblems(line) {
				t.Errorf("%s:%d: %s", rel, i+1, p)
			}
		}
	}
	if found < 7 { // install.md's three, release.yml's three, promote.yml's one
		t.Errorf("found %d signer flags in the repository: the search finds nothing", found)
	}
	// What it refuses and what it lets be. The flags are put together at
	// run time, so the search above does not find these lines in this file.
	ci, sw := "--cert-"+"identity", "--signer-"+"workflow"
	good := `gh attestation verify f --repo homelabza/skirl ` + ci + ` ` + signerRepoURL + `/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0`
	lower := strings.ToLower(signerOwner)
	for _, line := range []string{
		strings.Replace(good, signerOwner, lower, 1),
		strings.Replace(good, signerOwner, strings.ToUpper(signerOwner), 1),
		`gh attestation verify f ` + ci + `=https://github.com/` + lower + `/skirl/.github/workflows/release.yml@refs/tags/v1`,
		`gh attestation verify f ` + sw + ` ` + lower + `/skirl/.github/workflows/release.yml`,
		`gh attestation verify f ` + ci + `-regex '^https://github\.com/` + lower + `/skirl/'`,
		`gh attestation verify f ` + ci + ` "$IDENTITY"`,
		`gh attestation verify f ` + ci + ` https://github.com/someone/skirl/.github/workflows/release.yml@refs/tags/v1`,
	} {
		if len(signerProblems(line)) == 0 {
			t.Errorf("not refused: %s", line)
		}
	}
	for _, line := range []string{
		good,
		`gh attestation verify f ` + sw + ` ` + signerOwner + `/skirl/.github/workflows/release.yml`,
		`gh attestation verify "$f" --repo homelabza/skirl ` + ci + ` "$` + repoURLVar + `"/.github/workflows/release.yml@refs/tags/v"$VERSION"`,
		"`" + ci + "` takes only the release workflow",
		"(" + ci + " is compared whole by every gh with attestations)",
	} {
		if p := signerProblems(line); len(p) != 0 {
			t.Errorf("refused: %s: %v", line, p)
		}
	}
}

// The commands the checks above must refuse: test.11's, and ones that
// look as if they pin the workflow and tag but do not.
func TestCI3RefusesLooseVerifyCommands(t *testing.T) {
	good := `gh attestation verify f --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners`
	want := attestFlags(good)
	if len(want) != 4 {
		t.Fatalf("attestFlags(%q) = %v", good, want)
	}
	for _, line := range []string{
		`gh attestation verify f --repo homelabza/skirl`,
		`gh attestation verify "$f" --repo "$GITHUB_REPOSITORY"`,
		// The workflow as a prefix, which gh before 2.102 matched as one.
		`gh attestation verify f --repo homelabza/skirl --signer-workflow Homelabza/skirl/.github/workflows/release.yml --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners`,
		`gh attestation verify f --repo homelabza/skirl --cert-identity-regex '^https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0' --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners`,
		`gh attestation verify f --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/heads/main --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners`,
		`gh attestation verify f --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0`,
		`gh attestation verify f --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners=false`,
		`gh attestation verify f --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --deny-self-hosted-runners`,
		`gh attestation verify f --owner homelabza --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners`,
		// Anything more than the four flags, a second identity among them.
		good + ` --cert-identity-regex .`,
		// A comment hiding the flags from the shell.
		`gh attestation verify f --repo homelabza/skirl # --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners`,
	} {
		if reflect.DeepEqual(attestFlags(line), want) {
			t.Errorf("accepted: %s", line)
		}
	}
	for _, line := range []string{
		good,
		`gh attestation verify "oci://$IMAGE:$VERSION" --repo homelabza/skirl --cert-identity https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v"$VERSION" --source-ref refs/tags/v"$VERSION" --deny-self-hosted-runners`,
		`gh attestation verify f --repo=homelabza/skirl --cert-identity=https://github.com/Homelabza/skirl/.github/workflows/release.yml@refs/tags/v${VERSION} --source-ref=refs/tags/v${VERSION} --deny-self-hosted-runners=true`,
	} {
		if got := attestFlags(line); !reflect.DeepEqual(got, want) {
			t.Errorf("refused: %s: %v", line, got)
		}
	}
}

// CI4 (attacker 9: whoever controls a mutable tag of an image or tool the
// release runs). Every executable that builds what is published is pinned
// by digest or checksum, where Dependabot can update it:
//   - every Dockerfile names its images in FROM lines, tag@sha256 (no ARG,
//     which Dependabot cannot read), and has no "# syntax=" frontend
//     fetched by a tag (the frontend is the one built into the BuildKit);
//   - every docker/setup-buildx-action starts the BuildKit image pinned in
//     .github/tools/Dockerfile, not buildx's moby/buildkit:buildx-stable-1;
//   - the release's binaries are built in the Dockerfile's Node and Go
//     images, not by setup-go/setup-node (which check no checksum), and its
//     SBOM by the pinned syft image, not anchore/sbom-action (which fetches
//     syft's installer by tag).
func TestSEC1_CI4_ReleaseBuildToolsPinnedByDigest(t *testing.T) {
	for _, rel := range dockerfiles(t) {
		stages := map[string]bool{}
		for i, line := range ciReadLines(t, rel) {
			if strings.HasPrefix(strings.ReplaceAll(line, " ", ""), "#syntax=") && !strings.Contains(line, "@sha256:") {
				t.Errorf("%s:%d: %q: the BuildKit frontend is fetched by a mutable tag", rel, i+1, line)
			}
		}
		for _, f := range fromImages(t, rel) {
			if !stages[strings.ToLower(f.image)] && !pinnedRef.MatchString(f.image) {
				t.Errorf("%s:%d: FROM %s: want image:tag@sha256:digest in the FROM line itself (Dependabot reads no ARG)", rel, f.n, f.image)
			}
			if f.stage != "" {
				stages[strings.ToLower(f.stage)] = true
			}
		}
	}
	tools := map[string]string{}
	for _, f := range fromImages(t, ".github/tools/Dockerfile") {
		tools[f.stage] = f.image
	}
	if !strings.HasPrefix(tools["buildkit"], "moby/buildkit:") || !pinnedRef.MatchString(tools["buildkit"]) ||
		!strings.HasPrefix(tools["syft"], "anchore/syft:") || !pinnedRef.MatchString(tools["syft"]) {
		t.Errorf(".github/tools/Dockerfile: want moby/buildkit AS buildkit and anchore/syft AS syft, by tag and digest: %v", tools)
	}
	entries, _ := os.ReadDir(filepath.Join(ciRepoRoot, ".github", "workflows"))
	for _, e := range entries {
		rel := ".github/workflows/" + e.Name()
		for name, job := range workflowJobs(t, rel) {
			readsTools := false
			for _, st := range steps(job) {
				if field(st, "id") == "tools" && strings.Contains(field(st, "run"), "scripts/ci/pinned-images.sh .github/tools/Dockerfile") {
					readsTools = true
				}
				if !strings.HasPrefix(field(st, "uses"), "docker/setup-buildx-action@") {
					continue
				}
				opts := field(st, "driver-opts")
				img, _ := strings.CutPrefix(opts, "image=")
				if !pinnedRef.MatchString(img) && (img != "${{ steps.tools.outputs.buildkit }}" || !readsTools) {
					t.Errorf("%s, job %s: setup-buildx-action with driver-opts %q: runs buildx's default moby/buildkit:buildx-stable-1 (a mutable tag); want image=${{ steps.tools.outputs.buildkit }} after the tools step", rel, name, opts)
				}
			}
		}
	}
	release := readRoot(t, ".github/workflows/release.yml")
	if regexp.MustCompile(`uses:\s*anchore/sbom-action@`).MatchString(release) {
		t.Error("release.yml: anchore/sbom-action fetches syft's installer by tag; run the pinned syft image")
	}
	jobs := workflowJobs(t, ".github/workflows/release.yml")
	for _, st := range steps(jobs["binaries"]) {
		if u := field(st, "uses"); strings.HasPrefix(u, "actions/setup-go@") || strings.HasPrefix(u, "actions/setup-node@") {
			t.Errorf("release.yml, binaries: %s downloads a toolchain it checks no checksum of; build in the Dockerfile's images", u)
		}
	}
	if !strings.Contains(strings.Join(jobs["binaries"], "\n"), "scripts/release/build-in-images.sh") ||
		!strings.Contains(strings.Join(jobs["sbom"], "\n"), "steps.tools.outputs.syft") {
		t.Error("release.yml: the binaries must be built by build-in-images.sh and the SBOM by the pinned syft image")
	}
	script := shellCode(readRoot(t, "scripts/release/build-in-images.sh"))
	for _, want := range []string{"stage web", "stage build", "GOTOOLCHAIN=local", "git archive"} {
		if !strings.Contains(script, want) {
			t.Errorf("build-in-images.sh: no %q", want)
		}
	}
}

// pinned-images.sh, which every step that reads .github/tools/Dockerfile
// runs: a tag without its digest, an ARG or an unnamed stage fails the
// step and prints nothing for $GITHUB_OUTPUT, so no step falls back to a
// default image.
func TestPinnedImagesRefusesTags(t *testing.T) {
	script, _ := filepath.Abs(filepath.Join(ciRepoRoot, "scripts", "ci", "pinned-images.sh"))
	sum := "@sha256:" + strings.Repeat("a", 64)
	for content, ok := range map[string]bool{
		"FROM moby/buildkit:v0.35.1" + sum + " AS buildkit\n":                             true,
		"FROM moby/buildkit:v0.35.1 AS buildkit\n":                                        false,
		"FROM moby/buildkit" + sum + " AS buildkit\n":                                     false,
		"FROM ${BUILDKIT} AS buildkit\n":                                                  false,
		"FROM moby/buildkit:v0.35.1" + sum + "\n":                                         false,
		"FROM a/b:1" + sum + " AS a\nFROM moby/buildkit:buildx-stable-1 AS buildkit\n":    false,
		"# FROM moby/buildkit:v0.35.1 AS buildkit\n":                                      false,
		"FROM moby/buildkit:v0.35.1@sha256:" + strings.Repeat("a", 63) + " AS buildkit\n": false,
	} {
		f := filepath.Join(t.TempDir(), "Dockerfile")
		_ = os.WriteFile(f, []byte(content), 0o600)
		out, err := exec.Command("sh", script, f).Output()
		if (err == nil) != ok || (!ok && len(out) > 0) {
			t.Errorf("%q: exit %v, printed %q", content, err, out)
		}
	}
}

// CI5 (attacker 9: a published vulnerability in a base image). Dependabot
// watches every directory holding a Dockerfile, and can read the images
// there: they are in FROM lines (TestSEC1_CI4 checks each), which is all
// its docker ecosystem reads. The deploy examples' own images (the socket
// proxy, cloudflared) are watched by its docker-compose ecosystem.
func TestSEC1_CI5_DependabotWatchesDockerImages(t *testing.T) {
	lines := ciReadLines(t, ".github/dependabot.yml")
	dirs := map[string]map[string]bool{"docker": {}, "docker-compose": {}}
	eco := ""
	for i, l := range lines {
		s := strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(s, "- package-ecosystem:"); ok {
			eco = strings.Trim(strings.TrimSpace(v), `"`)
			continue
		}
		if dirs[eco] == nil {
			continue
		}
		if v, ok := strings.CutPrefix(s, "directory:"); ok {
			dirs[eco][strings.TrimSpace(v)] = true
		}
		if s == "directories:" {
			for _, d := range block(lines, i) {
				if v, ok := strings.CutPrefix(strings.TrimSpace(d), "- "); ok {
					dirs[eco][strings.TrimSpace(v)] = true
				}
			}
		}
	}
	for _, rel := range dockerfiles(t) {
		dir := "/" + filepath.ToSlash(filepath.Dir(rel))
		if dir == "/." {
			dir = "/"
		}
		if !dirs["docker"][dir] {
			t.Errorf("%s: its directory %s is not among the docker ecosystem's in .github/dependabot.yml: its base images never get an update pull request", rel, dir)
		}
	}
	composeDirs, _ := filepath.Glob(filepath.Join(ciRepoRoot, "deploy", "*", "compose*.yml"))
	for _, f := range composeDirs {
		rel, _ := filepath.Rel(ciRepoRoot, f)
		others := false
		for _, l := range ciReadLines(t, rel) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(l), "image:"); ok && !strings.HasPrefix(strings.TrimSpace(v), "ghcr.io/homelabza/") {
				others = true
			}
		}
		if dir := "/" + filepath.ToSlash(filepath.Dir(rel)); others && !dirs["docker-compose"][dir] {
			t.Errorf("%s runs an image that is not Skirl's, and %s is not among the docker-compose ecosystem's directories", rel, dir)
		}
	}
}

// dependabotName is an image's name as Dependabot gives it: without its tag
// or digest, and without its registry (the first part, when it has a dot or
// a port or is localhost). Its docker_compose job logs "Checking if
// homelabza/skirl 1.0.0-rc.1 needs updating" for ghcr.io/homelabza/skirl,
// and wollomatic/socket-proxy for docker.io/wollomatic/socket-proxy.
func dependabotName(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	if first, rest, ok := strings.Cut(ref, "/"); ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		ref = rest
	}
	return ref
}

// The deploy examples' images, as Dependabot's docker-compose ecosystem
// reads them: it may look up only the images that are not Skirl's, each
// named in its allow list as Dependabot names it, and never Skirl's own,
// whose tags do not exist before a release (the job failed with "Image not
// found at ghcr.io" on every run while it only ignored them, and the
// ignore, written with the registry, never matched). No dependency-name of
// the image ecosystems carries a registry, as none would match.
func TestDependabotNamesTheDeployImagesAsItReadsThem(t *testing.T) {
	for ref, want := range map[string]string{
		"ghcr.io/homelabza/skirl:1.0.0-rc.1": "homelabza/skirl",
		"docker.io/wollomatic/socket-proxy:1.14.0@sha256:fead157c4de4092461267092be49c993c2e6dd296a54c89ed04b8c870016b045": "wollomatic/socket-proxy",
		"cloudflare/cloudflared:2026.11.2": "cloudflare/cloudflared",
		"ubuntu:26.04":                     "ubuntu",
		"localhost:5000/skirl:dev":         "skirl",
	} {
		if got := dependabotName(ref); got != want {
			t.Errorf("%s: %q, want %q", ref, got, want)
		}
	}
	lines := ciReadLines(t, ".github/dependabot.yml")
	allowed := map[string]bool{}
	eco := ""
	for i, l := range lines {
		s := strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(s, "- package-ecosystem:"); ok {
			eco = strings.Trim(strings.TrimSpace(v), `"`)
			continue
		}
		if eco != "docker" && eco != "docker-compose" {
			continue
		}
		if v, ok := strings.CutPrefix(strings.TrimPrefix(s, "- "), "dependency-name:"); ok {
			if name := strings.Trim(strings.TrimSpace(v), `"'`); dependabotName(name+":x") != name {
				t.Errorf(".github/dependabot.yml:%d: %s names the registry, and Dependabot names images without it (%s): it matches nothing", i+1, name, dependabotName(name+":x"))
			}
		}
		if eco == "docker-compose" && s == "allow:" {
			for _, d := range block(lines, i) {
				if v, ok := strings.CutPrefix(strings.TrimSpace(d), "- dependency-name:"); ok {
					allowed[strings.Trim(strings.TrimSpace(v), `"'`)] = true
				}
			}
		}
	}
	files, _ := filepath.Glob(filepath.Join(ciRepoRoot, "deploy", "*", "compose*.yml"))
	used := map[string]bool{}
	for _, f := range files {
		rel, _ := filepath.Rel(ciRepoRoot, f)
		for _, l := range ciReadLines(t, rel) {
			v, ok := strings.CutPrefix(strings.TrimSpace(l), "image:")
			if !ok {
				continue
			}
			ref := strings.TrimSpace(v)
			name := dependabotName(ref)
			used[name] = true
			switch skirl := strings.HasPrefix(ref, "ghcr.io/homelabza/"); {
			case skirl && allowed[name]:
				t.Errorf("%s: Dependabot may look up %s, Skirl's own image, whose tags exist only after a release", rel, ref)
			case !skirl && !allowed[name]:
				t.Errorf("%s runs %s, and .github/dependabot.yml's docker-compose ecosystem does not allow %s: it never gets an update pull request", rel, ref, name)
			}
		}
	}
	for name := range allowed {
		if !used[name] {
			t.Errorf(".github/dependabot.yml allows %s, which no deploy example runs", name)
		}
	}
	if len(allowed) == 0 {
		t.Error(".github/dependabot.yml: the docker-compose ecosystem has no allow list, so Dependabot looks up Skirl's own images too")
	}
}

// CI6 (attacker 9: whatever goes wrong in a release run, or anyone but the
// owner). The moving tags (MAJOR.MINOR, MAJOR, latest) change only after
// every job of the release run passed and the owner published its draft:
//   - release.yml pushes each image under its exact version alone, after the
//     binaries and the SBOM passed, and moves no tag;
//   - promote.yml, started only by a published release or by hand, refuses a
//     draft and a release run that did not pass, verifies the images'
//     attestations, moves exactly what MovingTags says and reads the digests
//     back;
//   - no other workflow may write packages.
func TestSEC1_CI6_MovingTagsWaitForTheOwner(t *testing.T) {
	release := readRoot(t, ".github/workflows/release.yml")
	for _, bad := range []string{"docker/metadata-action", "imagetools create", "docker push", ":latest", "type=semver"} {
		if strings.Contains(release, bad) {
			t.Errorf("release.yml has %q: tags other than the exact version would move before the owner publishes the release", bad)
		}
	}
	jobs := workflowJobs(t, ".github/workflows/release.yml")
	want := map[string]string{"image": "${{ env.IMAGE }}:${{ needs.plan.outputs.version }}", "companion-image": "${{ env.COMPANION_IMAGE }}:${{ needs.plan.outputs.version }}"}
	pushes := 0
	for name, job := range jobs {
		for _, st := range steps(job) {
			if field(st, "push") != "true" {
				continue
			}
			pushes++
			if tags := field(st, "tags"); tags != want[name] {
				t.Errorf("release.yml, job %s pushes tags %q; want only %q", name, tags, want[name])
			}
			needs := field(job, "needs")
			if !strings.Contains(needs, "binaries") || !strings.Contains(needs, "sbom") {
				t.Errorf("release.yml, job %s pushes before the binaries and the SBOM passed (needs: %s)", name, needs)
			}
		}
	}
	if pushes != 2 {
		t.Errorf("release.yml: %d steps push an image, want 2 (the server's and the companion's)", pushes)
	}

	promote := ciReadLines(t, ".github/workflows/promote.yml")
	var triggers []string
	for i, l := range promote {
		if l == "on:" {
			for _, tl := range block(promote, i) {
				if indent(tl) == 2 {
					triggers = append(triggers, strings.TrimSpace(tl))
				}
			}
		}
	}
	if strings.Join(triggers, " ") != "release: workflow_dispatch:" || !strings.Contains(strings.Join(promote, "\n"), "types: [published]") {
		t.Errorf("promote.yml starts on %v: want only a published release and workflow_dispatch", triggers)
	}
	pj := workflowJobs(t, ".github/workflows/promote.yml")["tags"]
	script := ""
	for _, st := range steps(pj) {
		script += strings.Join(st, "\n") + "\n"
	}
	order := []string{
		`--jq .draft`, `[ "$draft" != false ]`, // refuses a draft
		`actions/workflows/release.yml/runs`, `conclusion)" = success`, // every job of the run passed
		`go run ./scripts/release moving-tags "$VERSION" $published`, // which tags
		`gh attestation verify "oci://$image@$digest"`,               // the attested images
		`docker buildx imagetools create $args "$image@$digest"`,     // moved to that digest
		`[ "$now" = "$digest" ]`,                                     // and read back
	}
	at := 0
	for _, w := range order {
		i := strings.Index(script[at:], w)
		if i < 0 {
			t.Fatalf("promote.yml: no %q after the checks before it", w)
		}
		at += i + len(w)
	}
	if field(pj, "runs-on") != "ubuntu-latest" {
		t.Errorf("promote.yml runs on %q: a job that writes packages runs on GitHub's runners", field(pj, "runs-on"))
	}
	entries, _ := os.ReadDir(filepath.Join(ciRepoRoot, ".github", "workflows"))
	for _, e := range entries {
		if e.Name() == "release.yml" || e.Name() == "promote.yml" {
			continue
		}
		if strings.Contains(readRoot(t, ".github/workflows/"+e.Name()), "packages: write") {
			t.Errorf(".github/workflows/%s may write packages: only release.yml and promote.yml may", e.Name())
		}
	}
}

// webModules says whether web/node_modules is installed; without it a test
// that needs it skips, but fails in CI, which installs it (ci.yml, go).
func webModules(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(ciRepoRoot, "web", "node_modules", ".bin", "vite")); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("web/node_modules is not installed: CI must run npm ci in web/ before go test")
		}
		t.Skip("web/node_modules is not installed (cd web && npm ci)")
	}
}

// CI7 (attacker 9: a compromised build machine). Two builds of the web app
// from one commit are identical, and named by the commit's time, not the
// clock (web/tools/buildId.ts): the release builds everything twice and
// compares, so nobody can slip a different bundle into one of them.
func TestSEC1_CI7_WebBuildIsReproducible(t *testing.T) {
	webModules(t)
	web := filepath.Join(ciRepoRoot, "web")
	vite, err := filepath.Abs(filepath.Join(web, "node_modules", ".bin", "vite"))
	if err != nil {
		t.Fatal(err)
	}
	const epoch = 1795870667
	build := func() (map[string]string, string) {
		out := t.TempDir()
		cmd := exec.Command(vite, "build", "--outDir", out, "--emptyOutDir", "--logLevel", "error")
		cmd.Dir = web
		cmd.Env = append(os.Environ(), "SOURCE_DATE_EPOCH="+strconv.Itoa(epoch))
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("vite build: %v\n%s", err, b)
		}
		sums := map[string]string{}
		_ = filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, _ := os.ReadFile(p)
			s := sha256.Sum256(b)
			rel, _ := filepath.Rel(out, p)
			sums[rel] = hex.EncodeToString(s[:])
			return nil
		})
		id, _ := os.ReadFile(filepath.Join(out, "build.json"))
		return sums, string(id)
	}
	a, idA := build()
	b, _ := build()
	differ := 0
	names := make([]string, 0, len(a))
	for name := range a {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if sum := a[name]; b[name] != sum {
			differ++
			if differ <= 5 {
				t.Errorf("web build not reproducible: %s differs or is missing in the second build", name)
			}
		}
	}
	if differ > 5 || len(a) != len(b) {
		t.Errorf("web build not reproducible: %d of %d files differ (second build has %d files)", differ, len(a), len(b))
	}
	if want := `{"build":"` + strconv.FormatInt(epoch*1000, 36) + `"}`; idA != want {
		t.Errorf("build.json is %s, want %s: the build is named by SOURCE_DATE_EPOCH, not the clock", idA, want)
	}
}

// The release check rebuilds everything: both builds run build-in-images.sh,
// which starts from git archive and runs npm ci and the web build itself,
// and their SHA256SUMS are compared.
func TestReleaseCheckRebuildsEverything(t *testing.T) {
	job := strings.Join(workflowJobs(t, ".github/workflows/release.yml")["binaries"], "\n")
	if !strings.Contains(job, `run: scripts/release/build-in-images.sh "$VERSION" dist`) ||
		!strings.Contains(job, `scripts/release/build-in-images.sh "$VERSION" "$RUNNER_TEMP/again"`) ||
		!strings.Contains(job, `cmp dist/SHA256SUMS "$RUNNER_TEMP/again/SHA256SUMS"`) {
		t.Error("release.yml, binaries: want build-in-images.sh twice, into dist and $RUNNER_TEMP/again, and the SHA256SUMS compared")
	}
	script := shellCode(readRoot(t, "scripts/release/build-in-images.sh"))
	for _, step := range []string{"npm ci", "npm run build", "go run ./scripts/release build", "git archive"} {
		if !strings.Contains(script, step) {
			t.Errorf("build-in-images.sh does not run %q: the second build would reuse the first's", step)
		}
	}
}

// CI8 (licence). Every Go module the binaries are built from and every
// production package of the web app is named in THIRD_PARTY_NOTICES.md,
// which goes with every archive and is in both images.
func TestSEC1_CI8_NoticesNameEveryShippedDependency(t *testing.T) {
	if names := unnamedDependencies(t, readRoot(t, "THIRD_PARTY_NOTICES.md")); len(names) > 0 {
		t.Errorf("THIRD_PARTY_NOTICES.md does not name %d shipped dependencies, e.g. %v (go run ./scripts/release notices)", len(names), names[:min(8, len(names))])
	}
	// The image and the companion carry it, beside the licence.
	for _, rel := range []string{"Dockerfile", "cmd/skirl-docker/Dockerfile"} {
		if !strings.Contains(readRoot(t, rel), "\nCOPY LICENSE THIRD_PARTY_NOTICES.md /usr/share/doc/skirl/\n") {
			t.Errorf("%s does not copy LICENSE and THIRD_PARTY_NOTICES.md into the image", rel)
		}
	}
	if !slices.Contains(archiveFiles, "THIRD_PARTY_NOTICES.md") || !slices.Contains(archiveFiles, "LICENSE") {
		t.Error("the release archives must carry LICENSE and THIRD_PARTY_NOTICES.md")
	}
}

// unnamedDependencies is every Go module of the binaries and production
// package of the web app that notices does not list ("- name").
func unnamedDependencies(t *testing.T, notices string) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}", "./cmd/skirl", "./cmd/skirl-docker")
	cmd.Dir = ciRepoRoot
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	// A whole line of the list: "- react" is not named by "- react-dom".
	listed := func(name string) bool {
		return strings.Contains(notices, "\n- "+name+"\n") || strings.Contains(notices, "\n- "+name+" (under ")
	}
	missing := map[string]bool{}
	for _, m := range strings.Fields(string(out)) {
		if !listed(m) {
			missing[m] = true
		}
	}
	keys, err := npmPackages(ciRepoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if name := npmName(key); !listed(name) {
			missing["npm:"+name] = true
		}
	}
	names := make([]string, 0, len(missing))
	for m := range missing {
		names = append(names, m)
	}
	sort.Strings(names)
	return names
}

// The notices are current: what `go run ./scripts/release notices` would
// write is what the file holds, licence texts included.
func TestNoticesAreCurrent(t *testing.T) {
	webModules(t)
	current, want, err := Notices(ciRepoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if current != want {
		t.Error("THIRD_PARTY_NOTICES.md is not current: run go run ./scripts/release notices and commit it")
	}
}
