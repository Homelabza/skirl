// SPDX-License-Identifier: AGPL-3.0-only

// The first release that is not a candidate (docs/specs/RC4.md, section 5,
// item 1). Every tag so far was a pre-release, so promote.yml has never moved
// 1.0, 1 or latest and GitHub has never marked a release "Latest". These run
// the workflows' own steps for v1.0.0 on the day it is published, in the
// harness of prerelease_test.go, and say what a candidate does differently
// at the same step. What only GitHub can show (the release marked "Latest",
// the moved tags on ghcr.io, gh attestation verify against them) is in
// docs/testing/release-1.0.0.md, to check by hand on the day.

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The releases GitHub lists on the day: rc.1's draft, the six candidates
// published as pre-releases, and 1.0.0 once its draft is published.
var theDay = []string{"v1.0.0-rc.1 draft pre-release", "v1.0.0-rc.2 pre-release", "v1.0.0-rc.3 pre-release", "v1.0.0-rc.4 pre-release", "v1.0.0-rc.5 pre-release", "v1.0.0-rc.6 pre-release", "v1.0.0-rc.7 pre-release"}

// release.yml for the tag v1.0.0, with published.json listing the six
// candidates as GitHub has them: the plan goes ahead and says it is not a
// pre-release, and the draft is created without --prerelease and without
// --latest (gh then sends no make_latest), so publishing it by hand marks it
// "Latest" by GitHub's own rule, the newest by semantic version; a candidate
// can never be "Latest". The dry run of the same tree says the same.
func TestTheFirstReleaseIsDraftedAsARelease(t *testing.T) {
	plan := stepRun(t, ".github/workflows/release.yml", "plan", "Version, and the checks a tag must pass")
	draft := stepRun(t, ".github/workflows/release.yml", "release", "Draft release with the notes from CHANGELOG.md")
	for _, c := range []struct {
		version, prerelease string
		flags               []string // between --verify-tag and --title
		before              []string // published before it, as GitHub and published.json have them
	}{
		{"1.0.0-rc.7", "true", []string{"--prerelease"}, []string{"1.0.0-rc.2", "1.0.0-rc.3", "1.0.0-rc.4", "1.0.0-rc.5", "1.0.0-rc.6"}},
		{"1.0.0", "false", nil, []string{"1.0.0-rc.2", "1.0.0-rc.3", "1.0.0-rc.4", "1.0.0-rc.5", "1.0.0-rc.6", "1.0.0-rc.7"}},
	} {
		tr := newStepTree(t, c.version)
		releases := []gitHubRelease{{Tag: "v1.0.0-rc.1", Draft: true}}
		for _, v := range c.before {
			releases = append(releases, gitHubRelease{Tag: "v" + v})
			if listed, err := ReadPublished(tr.dir); err != nil || !slices.Contains(listed, v) {
				publish(t, tr.dir, v)
			}
		}
		tr.api.lists(releases)
		tag := "v" + c.version
		r := tr.run(t, plan, map[string]string{"EVENT": "push", "REF": "refs/tags/" + tag, "REF_NAME": tag, "SHA": tr.sha, "RUN": "5"})
		wantOutputs(t, "plan of "+tag, r, map[string]string{"publish": "true", "version": c.version, "tag": tag, "prerelease": c.prerelease})
		d := tr.run(t, draft, map[string]string{"TAG": tag, "VERSION": c.version, "PRERELEASE": r.outputs["prerelease"]})
		if d.err != nil || len(d.gh) != 1 {
			t.Fatalf("draft of %s: %v, gh %q\n%s", tag, d.err, d.gh, d.out)
		}
		want := append(append([]string{"release", "create", tag, "--draft", "--verify-tag"}, c.flags...), "--title", "Skirl "+c.version, "--notes-file")
		got := d.gh[0]
		if len(got) != len(want)+2 || !slices.Equal(got[:len(want)], want) || got[len(got)-1] != "dist/*" {
			t.Errorf("draft of %s: gh %q; want exactly %q, the notes file and dist/* (no --latest: GitHub decides at publishing)", tag, got, want)
		}
		// The dry run of this tree (a pull request) says the same.
		dry := tr.run(t, plan, map[string]string{"EVENT": "pull_request", "REF": "refs/pull/9/merge", "REF_NAME": "9/merge", "SHA": tr.sha, "RUN": "42"})
		wantOutputs(t, "dry run of "+c.version, dry, map[string]string{"publish": "false", "version": c.version + "+dryrun.42", "tag": "", "prerelease": c.prerelease})
		if !strings.Contains(dry.summary, "### Dry run "+c.version+"+dryrun.42") {
			t.Errorf("dry run of %s: summary %q", c.version, dry.summary)
		}
	}
}

// promote.yml's checks, against GitHub's list of releases as it is when the
// draft is published, through the step's own jq: the candidates are
// pre-releases and count for nothing, so 1.0.0 moves 1.0, 1 and latest. A
// draft moves nothing (it is refused), and a later release moves only what
// it is the newest of.
func TestPromoteMovesTagsWhenTheReleaseIsPublished(t *testing.T) {
	checks := stepRun(t, ".github/workflows/promote.yml", "tags", "The release is published, and every job of its run passed")
	for _, c := range []struct {
		what, version string
		releases      []string
		tags          string
	}{
		{"1.0.0, the day", "1.0.0", append(slices.Clone(theDay), "v1.0.0"), "1.0 1 latest "},
		{"1.0.0-rc.7, published as a candidate", "1.0.0-rc.7", slices.Clone(theDay), ""},
		{"1.0.1", "1.0.1", append(slices.Clone(theDay), "v1.0.0", "v1.1.0-rc.1 pre-release", "v1.0.1"), "1.0 1 latest "},
		{"1.0.5 after 1.1.0", "1.0.5", append(slices.Clone(theDay), "v1.0.0", "v1.1.0", "v1.0.5"), "1.0 "},
		{"1.0.5, with 1.1.0 still a draft", "1.0.5", append(slices.Clone(theDay), "v1.0.0", "v1.1.0 draft", "v1.0.5"), "1.0 1 latest "},
		{"2.0.0", "2.0.0", append(slices.Clone(theDay), "v1.0.0", "v1.4.0", "v2.0.0"), "2.0 2 latest "},
	} {
		tr := newStepTree(t, c.version)
		r := tr.run(t, checks, map[string]string{"TAG": "v" + c.version, "VERSION": c.version, "FAKE_RELEASES": releasesJSON(t, c.releases...)})
		wantOutputs(t, c.what, r, map[string]string{"tags": c.tags})
	}
	// Still a draft: refused, so nothing moves until the owner publishes it.
	tr := newStepTree(t, "1.0.0")
	r := tr.run(t, checks, map[string]string{"TAG": "v1.0.0", "VERSION": "1.0.0", "FAKE_DRAFT": "true", "FAKE_RELEASES": releasesJSON(t, append(slices.Clone(theDay), "v1.0.0 draft")...)})
	if r.err == nil || !strings.Contains(r.out, "Refusing: the release v1.0.0 is not published (draft: true)") || r.outputs["tags"] != "" {
		t.Errorf("1.0.0 still a draft: %v, %q, tags %q; want it refused", r.err, r.out, r.outputs["tags"])
	}
}

// fakeDocker is docker as promote.yml uses it, against a registry kept in
// $FAKE_REGISTRY, one line per tag ("name:tag digest", the last line for a
// tag wins). imagetools create with one source and nothing else gives the
// tags that source's digest, as buildx pushes the index as it is; with
// anything more it makes a new index, with a digest of its own. Every call
// goes to $CALLS_LOG, one line each. FAKE_REGISTRY_ANSWERS, when set, is the
// digest the registry then gives every tag create writes (a tag moved
// elsewhere at once). A create whose source has FAKE_PUSH_DENIED in it
// fails and writes nothing (the registry refused the push). FAKE_REPUSH,
// "name:tag digest", is that tag pushed again, to that digest, just after
// it is first read (the exact version's tag moved between the check and
// the move).
const fakeDocker = `#!/bin/sh
echo "docker $*" >> "$CALLS_LOG"
case "$1 $2 $3" in
  "login ghcr.io -u") [ "$5" = --password-stdin ] && [ -n "$(cat)" ] || { echo "fake docker: no token on stdin" >&2; exit 9; } ;;
  "buildx imagetools inspect")
    d=$(awk -v r="$4" '$1 == r { d = $2 } END { print d }' "$FAKE_REGISTRY")
    [ -n "$d" ] || { echo "ERROR: $4: not found" >&2; exit 1; }
    [ "$5 $6" = "--format {{.Manifest.Digest}}" ] || { echo "fake docker: inspect $*" >&2; exit 9; }
    [ -z "${FAKE_REPUSH:-}" ] || [ "$4" != "${FAKE_REPUSH%% *}" ] || echo "$FAKE_REPUSH" >> "$FAKE_REGISTRY"
    echo "$d" ;;
  "buildx imagetools create")
    shift 3
    tags="" src="" more=""
    while [ $# -gt 0 ]; do
      case "$1" in
        --tag|-t) tags="$tags $2"; shift 2 ;;
        -*) more="$more $1"; shift ;;
        *) src="$src $1"; shift ;;
      esac
    done
    case "$src" in *"${FAKE_PUSH_DENIED:-no push is denied}"*) echo "ERROR: failed to push:$src: denied" >&2; exit 1 ;; esac
    set -- $src
    d=${1#*@}
    [ $# = 1 ] && [ -z "$more" ] || d=sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee
    [ -z "${FAKE_REGISTRY_ANSWERS:-}" ] || d=$FAKE_REGISTRY_ANSWERS
    for t in $tags; do echo "$t $d" >> "$FAKE_REGISTRY"; done ;;
  *) echo "fake docker: not expected: $*" >&2; exit 9 ;;
esac
`

// registry is what the fake registry holds: each tag's digest.
func registry(t *testing.T, file string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if ref, digest, ok := strings.Cut(l, " "); ok {
			out[ref] = digest
		}
	}
	return out
}

// promote.yml's last step for 1.0.0. First both images are checked, the
// server's and the companion's: the digest 1.0.0 names, and its attestation
// verified with the guide's command. Only then do the tags move: 1.0, 1 and
// latest pointed at the digest that was verified (not looked up again by
// tag) and read back, the server's image and then the companion's. A tag
// names an image index, and an index's digest is the hash of its list of
// the three platforms' manifests, so a moved tag with 1.0.0's digest has
// 1.0.0's three platforms (on ghcr.io, 1.0.0-rc.3's index lists
// linux/amd64, linux/arm64 and linux/arm/v7, and its attestation's subject
// is that index's digest). When a check fails, no tag of either image
// moves, and the step fails naming the image; when a move fails, the step
// fails naming the tags moved so far.
func TestPromoteMovesEachTagToTheAttestedImages(t *testing.T) {
	const wf = ".github/workflows/promote.yml"
	move := stepRun(t, wf, "tags", "Move them to the attested images")
	env := map[string]string{}
	for _, l := range ciReadLines(t, wf) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), ": "); ok && (k == "IMAGE" || k == "COMPANION_IMAGE") && strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "   ") {
			env[k] = v
		}
	}
	server, companion := env["IMAGE"], env["COMPANION_IMAGE"]
	if server != imageName || companion != imageName+"-docker" {
		t.Fatalf("%s: env IMAGE %q, COMPANION_IMAGE %q", wf, server, companion)
	}
	images := []string{server, companion}
	digest := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	before := map[string]string{
		server + ":1.0.0": digest("a"), companion + ":1.0.0": digest("b"),
		server + ":1.0.0-rc.4": digest("c"), companion + ":1.0.0-rc.4": digest("d"),
	}
	// run runs the step against the registry before, less the tags missing.
	run := func(extra map[string]string, missing ...string) (stepResult, map[string]string, []string) {
		tr := newStepTree(t, "1.0.0")
		if err := os.WriteFile(filepath.Join(tr.bin, "docker"), []byte(fakeDocker), 0o700); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		reg, calls := filepath.Join(dir, "registry"), filepath.Join(dir, "calls")
		var lines []string
		for ref, d := range before {
			if !slices.Contains(missing, ref) {
				lines = append(lines, ref+" "+d)
			}
		}
		if err := os.WriteFile(reg, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		e := map[string]string{
			"GH_TOKEN": "the-token", "ACTOR": "owner", "VERSION": "1.0.0", "TAGS": "1.0 1 latest ",
			"REPOSITORY_URL": signerRepoURL, "IMAGE": server, "COMPANION_IMAGE": companion,
			"FAKE_REGISTRY": reg, "CALLS_LOG": calls,
		}
		for k, v := range extra {
			e[k] = v
		}
		r := tr.run(t, move, e)
		b, _ := os.ReadFile(calls)
		return r, registry(t, reg), strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	// moved is the images that have any of the moving tags.
	moved := func(after map[string]string) []string {
		var out []string
		for _, image := range images {
			if slices.ContainsFunc([]string{"1.0", "1", "latest"}, func(tag string) bool { _, ok := after[image+":"+tag]; return ok }) {
				out = append(out, image)
			}
		}
		return out
	}

	// Both pass: every check first, then every move, each image's tags to
	// the digest its check verified.
	r, after, calls := run(nil)
	if r.err != nil {
		t.Fatalf("the move: %v\n%s", r.err, r.out)
	}
	want := []string{"docker login ghcr.io -u owner --password-stdin"}
	for _, image := range images {
		want = append(want,
			"docker buildx imagetools inspect "+image+":1.0.0 --format {{.Manifest.Digest}}",
			// The flag put together, as TestSignerIdentityNamesTheOwnerAsGitHubDoes
			// reads every file for one written out.
			"gh attestation verify oci://"+image+"@"+before[image+":1.0.0"]+" --repo homelabza/skirl --cert-"+"identity "+signerRepoURL+"/.github/workflows/release.yml@refs/tags/v1.0.0 --source-ref refs/tags/v1.0.0 --deny-self-hosted-runners")
	}
	for _, image := range images {
		d := before[image+":1.0.0"]
		want = append(want, "docker buildx imagetools create --tag "+image+":1.0 --tag "+image+":1 --tag "+image+":latest "+image+"@"+d)
		for _, tag := range []string{"1.0", "1", "latest"} {
			want = append(want, "docker buildx imagetools inspect "+image+":"+tag+" --format {{.Manifest.Digest}}")
			if after[image+":"+tag] != d {
				t.Errorf("%s:%s is %q, want %s, the digest of %s:1.0.0", image, tag, after[image+":"+tag], d, image)
			}
			if line := image + ":" + tag + " → " + d; !strings.Contains(r.summary, line) {
				t.Errorf("the summary has no %q: %q", line, r.summary)
			}
		}
		if after[image+":1.0.0-rc.4"] != before[image+":1.0.0-rc.4"] || after[image+":1.0.0"] != d {
			t.Errorf("%s: the exact versions' tags changed: %v", image, after)
		}
	}
	if !slices.Equal(calls, want) {
		t.Errorf("the move's calls, in order (both checks before any move):\n  %s\nwant\n  %s", strings.Join(calls, "\n  "), strings.Join(want, "\n  "))
	}
	if len(after) != len(before)+6 {
		t.Errorf("the registry has %d tags, want %d: %v", len(after), len(before)+6, after)
	}
	if strings.Contains(strings.Join(calls, "\n"), "the-token") {
		t.Error("the token is on a command line: docker login takes it on stdin")
	}

	// The exact version's tag pushed again, to another image, once it has
	// been read: the tags move to the digest that was verified all the same.
	r, after, calls = run(map[string]string{"FAKE_REPUSH": server + ":1.0.0 " + digest("9")})
	if r.err != nil {
		t.Fatalf("the move, 1.0.0 pushed again after its check: %v\n%s", r.err, r.out)
	}
	for _, image := range images {
		for _, tag := range []string{"1.0", "1", "latest"} {
			if d := before[image+":1.0.0"]; after[image+":"+tag] != d {
				t.Errorf("1.0.0 pushed again after its check: %s:%s is %q, want %s, the digest verified", image, tag, after[image+":"+tag], d)
			}
		}
	}
	if after[server+":1.0.0"] != digest("9") || !slices.Equal(calls, want) {
		t.Errorf("1.0.0 pushed again after its check: %s:1.0.0 is %s; calls\n  %s", server, after[server+":1.0.0"], strings.Join(calls, "\n  "))
	}

	// What stops it, and what has moved by then. A check that fails moves
	// nothing. A move that fails can leave the server's tags moved and the
	// companion's not (two repositories, written one tag at a time): the
	// step says which have moved, and running it again (workflow_dispatch)
	// once the cause is fixed moves the rest.
	nothingMoved := ". No tag of either image has moved."
	for _, c := range []struct {
		what    string
		extra   map[string]string
		missing []string // tags not in the registry
		says    []string
		moved   []string // the images whose moving tags were written
	}{
		{"the server's attestation fails", map[string]string{"FAKE_UNATTESTED": server + "@"}, nil,
			[]string{`verifying with issuer "sigstore.dev"`, "::error::Refusing: the attestation of " + server + ":1.0.0 (" + digest("a") + ") does not verify" + nothingMoved}, nil},
		{"the companion's attestation fails", map[string]string{"FAKE_UNATTESTED": companion + "@"}, nil,
			[]string{`verifying with issuer "sigstore.dev"`, "::error::Refusing: the attestation of " + companion + ":1.0.0 (" + digest("b") + ") does not verify" + nothingMoved}, nil},
		{"the companion's 1.0.0 is not in the registry", nil, []string{companion + ":1.0.0"},
			[]string{companion + ":1.0.0: not found", "::error::Refusing: " + companion + ":1.0.0 cannot be read" + nothingMoved}, nil},
		{"a moved tag reads back another digest", map[string]string{"FAKE_REGISTRY_ANSWERS": digest("f")}, nil,
			[]string{"::error::" + server + ":1.0 is " + digest("f") + ", not " + digest("a") + ". Moved and read back: none."}, []string{server}},
		{"the companion's tags cannot be written", map[string]string{"FAKE_PUSH_DENIED": companion + "@"}, nil,
			[]string{"::error::Moving " + companion + "'s tags to " + digest("b") + " failed. Moved and read back: " + server + ":1.0 " + server + ":1 " + server + ":latest.", "Run this workflow again with the tag v1.0.0"}, []string{server}},
	} {
		r, after, calls := run(c.extra, c.missing...)
		if r.err == nil {
			t.Errorf("%s: it passed; want it to fail\n%s", c.what, r.out)
		}
		for _, s := range c.says {
			if !strings.Contains(r.out, s) {
				t.Errorf("%s: the step says %q; want %q in it", c.what, r.out, s)
			}
		}
		if got := moved(after); !slices.Equal(got, c.moved) {
			t.Errorf("%s: the tags of %v moved, want %v\n  %s", c.what, got, c.moved, strings.Join(calls, "\n  "))
		}
		if c.moved == nil && slices.ContainsFunc(calls, func(l string) bool { return strings.Contains(l, "imagetools create") }) {
			t.Errorf("%s: a check failed and it still pushed: %v", c.what, calls)
		}
	}
	// The exact version not published: nothing is verified or moved.
	r, after, _ = run(map[string]string{"VERSION": "1.0.1"})
	if r.err == nil || !strings.Contains(r.out, server+":1.0.1: not found") || len(after) != len(before) {
		t.Errorf("1.0.1 not in the registry: %v, %q, %v; want it to fail with nothing moved", r.err, r.out, after)
	}
}
