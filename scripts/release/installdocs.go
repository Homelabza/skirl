// SPDX-License-Identifier: AGPL-3.0-only

package main

// The image tags and release downloads that the README, deploy/, the
// documents, Help and the web app give a reader (RC1, section 3). They are
// plain text, read on GitHub and embedded in the binary as they are, and
// they come from VERSION:
//
//   - the tag to install and stay on (InstallTag): a pre-release's own
//     version, because no tag that moves ever points at one (MovingTags);
//     from a release on, MAJOR, which promote.yml moves to each release of
//     that major version once it is published, so it stays the same from
//     1.0.0 to the last 1.x;
//   - what only a version's own name can say, in docs/install.md (a
//     download, the tag an attestation names, the image whose digest to look
//     up, the tag deploy/skirl.service is downloaded from): VERSION itself.
//
//	go run ./scripts/release install-docs   write them for VERSION (after raising it), and
//	                                        Help's example outputs' facts (helpfacts.go)
//	go run ./scripts/release doc-images     the names they give Skirl's image, one a line
//
// TestInstallDocsAreCurrent fails when a file differs from what
// install-docs writes, or names a Skirl image or download that VERSION does
// not give, but for the version before it where a page goes back to that one
// (installDocPrevious): so no example names a tag the release process will
// not have published by the time a reader has VERSION. CI's install and restore
// jobs build the image under the doc-images names alone, and fail when a
// page they follow names another (test/installbox/run.sh,
// scripts/ci/docker-restore.sh).

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	imageName    = "ghcr.io/homelabza/skirl"
	installGuide = "docs/install.md"
)

// InstallTag is the tag a reader is given to install and follow for
// version: the version itself for a pre-release, MAJOR for a release
// (MAJOR.MINOR for 0.x, which has no MAJOR tag).
func InstallTag(version string) (string, error) {
	m := fileVersionPattern.FindStringSubmatch(version)
	switch {
	case m == nil:
		return "", fmt.Errorf("%q: want MAJOR.MINOR.PATCH, optionally -test.N or -rc.N", version)
	case m[4] != "":
		return version, nil
	case m[1] == "0":
		return m[1] + "." + m[2], nil
	}
	return m[1], nil
}

// DocImages are the names the documents give Skirl's image for version:
// the install tag's, then the version's own when that differs (the
// attestation and the digest lookup name it).
func DocImages(version string) ([]string, error) {
	tag, err := InstallTag(version)
	if err != nil {
		return nil, err
	}
	names := []string{imageName + ":" + tag}
	if tag != version {
		names = append(names, imageName+":"+version)
	}
	return names, nil
}

// imageRef is one of Skirl's images with a tag: the server's or the
// companion's (ghcr.io/homelabza/skirl-docker).
var imageRef = regexp.MustCompile(`ghcr\.io/homelabza/skirl(?:-docker)?:([0-9A-Za-z_](?:[0-9A-Za-z._-]*[0-9A-Za-z_])?)`)

// followTag is a tag a reader follows: one that moves (latest, MAJOR,
// MAJOR.MINOR) or a pre-release's own. A release's own version (1.0.0) is
// never one: outside docs/install.md it is an example of one release.
var followTag = regexp.MustCompile(`^(latest|[0-9]+|[0-9]+\.[0-9]+|[0-9]+\.[0-9]+\.[0-9]+-(test|rc)\.[0-9]+)$`)

// fullVersion is a version of Skirl, a release's or a pre-release's.
const fullVersion = `[0-9]+\.[0-9]+\.[0-9]+(?:-(?:test|rc)\.[0-9]+)?`

var (
	isFullVersion = regexp.MustCompile(`^` + fullVersion + `$`)
	// composeImage is an image: line of a compose file the guide shows.
	composeImage = regexp.MustCompile(`^\s*image: ghcr\.io/homelabza/skirl(?:-docker)?:`)
	// ownVersion is where docs/install.md names the version itself: the
	// download, the archives and the SBOM, skirl version's answer, the tag
	// an attestation names, the tag the systemd unit is downloaded from, and
	// the reproducible build's argument.
	ownVersion = regexp.MustCompile("(?m)(releases/download/v|skirl_|refs/tags/v|the tag `v|in place of `|raw\\.githubusercontent\\.com/homelabza/skirl/v|build-in-images\\.sh |^skirl )(" + fullVersion + ")")
	// rawFile is a file of the repository downloaded as it is at a ref: a
	// reader is given only the version's tag, so the file (deploy/skirl.service)
	// matches the binary beside it; main's may already be the next version's.
	rawFile = regexp.MustCompile(`raw\.githubusercontent\.com/homelabza/skirl/([^/\s]+)/`)
)

// SetupTokenCommands are the commands a reader is given to find the setup
// token in Skirl's log, one for each way of running it, written so in every
// place that gives one (RC4, section 3, item 2). Until the admin exists every
// start prints a new token and only the newest works, so each prints the last
// line with setup_token= and no other: the one token that works. Skirl logs
// to stderr, which docker logs keeps apart (2>&1); Compose's logs merge
// both. The journal is read as root, since only root and the groups adm and
// systemd-journal may read it, and -o cat leaves out the time, host and
// process each line starts with.
var SetupTokenCommands = map[string]string{
	"docker":  "docker logs skirl 2>&1 | grep setup_token | tail -n 1",
	"compose": "docker compose logs skirl | grep setup_token | tail -n 1",
	"systemd": "sudo journalctl -u skirl -o cat | grep setup_token | tail -n 1",
}

// setupTokenCommand is a command that greps Skirl's log for the setup token:
// in a code block or a comment, to the end of its line; in the app's code, to
// the end of its string.
var setupTokenCommand = regexp.MustCompile("(?:sudo )?(?:docker (?:compose )?logs|journalctl)[^\n\"`|]*\\|[ \t]*grep[ \t]+setup_token\\b[^\n\"`]*")

// setupTokenProblems is what text, the file rel, gives to find the setup
// token that is not one of SetupTokenCommands.
func setupTokenProblems(rel, text string) []string {
	var out []string
	for _, c := range setupTokenCommand.FindAllString(text, -1) {
		known := false
		for _, form := range SetupTokenCommands {
			known = known || c == form
		}
		if known {
			continue
		}
		way := "docker"
		switch {
		case strings.Contains(c, "compose"):
			way = "compose"
		case strings.Contains(c, "journalctl"):
			way = "systemd"
		}
		out = append(out, fmt.Sprintf("%s gives %q to find the setup token: write %q, as every other place does (SetupTokenCommands)", rel, c, SetupTokenCommands[way]))
	}
	return out
}

// replaceTags gives each of text's image references the tag with returns,
// when it returns one; with is given the tag, its line, and whether a digest
// pins it (ghcr.io/homelabza/skirl:1.0.0@sha256:…).
func replaceTags(text string, with func(tag, line string, pinned bool) (string, bool)) string {
	var b strings.Builder
	last := 0
	for _, m := range imageRef.FindAllStringSubmatchIndex(text, -1) {
		start, end := m[2], m[3]
		lineStart := strings.LastIndexByte(text[:start], '\n') + 1
		lineEnd := strings.IndexByte(text[end:], '\n')
		if lineEnd < 0 {
			lineEnd = len(text) - end
		}
		tag, ok := with(text[start:end], text[lineStart:end+lineEnd], end < len(text) && text[end] == '@')
		if !ok {
			continue
		}
		b.WriteString(text[last:start])
		b.WriteString(tag)
		last = end
	}
	b.WriteString(text[last:])
	return b.String()
}

// InstallDocText is text, the file at rel (from the repository's root), as
// install-docs writes it for version. On a page that goes back, Help's
// facts then put the version published before it where it is meant
// (installDocPrevious).
func InstallDocText(rel, text, version string) (string, error) {
	tag, err := InstallTag(version)
	if err != nil {
		return "", err
	}
	if rel != installGuide {
		// Elsewhere a pinned image, or a release's own version, is an example.
		return replaceTags(text, func(old, _ string, pinned bool) (string, bool) {
			return tag, !pinned && followTag.MatchString(old)
		}), nil
	}
	// The guide: its compose files follow the install tag; everything else
	// it names (an attestation, a digest to look up and pin) is the version
	// itself.
	text = replaceTags(text, func(old, line string, pinned bool) (string, bool) {
		switch {
		case composeImage.MatchString(line) && !pinned:
			return tag, true
		case pinned || isFullVersion.MatchString(old):
			return version, true
		}
		return tag, followTag.MatchString(old)
	})
	return ownVersion.ReplaceAllString(text, "${1}"+version), nil
}

// InstallDocFiles are the files, from root, that may give a reader one of
// Skirl's images or downloads: README.md, docs/*.md and docs/help/*.md,
// everything in deploy/, and the web app's TypeScript (the Send tab shows
// the companion's compose file).
func InstallDocFiles(root string) ([]string, error) {
	files := []string{"README.md"}
	for _, pattern := range []string{"docs/*.md", "docs/help/*.md"} {
		m, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			return nil, err
		}
		for _, f := range m {
			rel, _ := filepath.Rel(root, f)
			files = append(files, filepath.ToSlash(rel))
		}
	}
	for _, dir := range []string{"deploy", "web/src", "web/e2e", "web/tools"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || (dir != "deploy" && !strings.HasSuffix(p, ".ts") && !strings.HasSuffix(p, ".tsx")) {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			files = append(files, filepath.ToSlash(rel))
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

// installDocPrevious are the pages that may name the image of the version
// published before VERSION (PreviousVersion, Help's facts): going back to
// it, never as what to install. Every other image they name is VERSION's.
var installDocPrevious = map[string]bool{
	"docs/help/upgrading.md": true,
}

// InstallDocChange is a file install-docs would change.
type InstallDocChange struct{ File, Was, Want string }

// InstallDocs is what install-docs would change under root, for the
// version in root's VERSION (and, in Help's example outputs, the facts
// ReadHelpFacts reads there), and what any file names that VERSION does not
// give (an older install tag left in a page that install-docs does not
// recognise, a download of another version).
func InstallDocs(root string) (version string, changes []InstallDocChange, stray []string, err error) {
	b, err := os.ReadFile(filepath.Join(root, versionFile)) //nolint:gosec // G304: the repository's own VERSION
	if err != nil {
		return "", nil, nil, err
	}
	version = strings.TrimSpace(string(b))
	tag, err := InstallTag(version)
	if err != nil {
		return "", nil, nil, fmt.Errorf("%s: %w", versionFile, err)
	}
	files, err := InstallDocFiles(root)
	if err != nil {
		return "", nil, nil, err
	}
	facts, err := ReadHelpFacts(root)
	if err != nil {
		return "", nil, nil, err
	}
	download := regexp.MustCompile(`releases/download/v(` + fullVersion + `)/`)
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(root, rel)) //nolint:gosec // G304: a file InstallDocFiles found in the repository
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return "", nil, nil, err
		}
		was := string(b)
		want, err := InstallDocText(rel, was, version)
		if err == nil && strings.HasPrefix(rel, "docs/help/") {
			want, err = HelpFactsText(want, facts)
		}
		if err != nil {
			return "", nil, nil, err
		}
		if want != was {
			changes = append(changes, InstallDocChange{rel, was, want})
		}
		for _, m := range imageRef.FindAllStringSubmatch(want, -1) {
			if m[1] != tag && m[1] != version && (!installDocPrevious[rel] || m[0] != imageName+":"+facts.Previous) {
				stray = append(stray, fmt.Sprintf("%s names %s: VERSION %s gives %s (or %s; on the pages that go back, %s, the version published before it)", rel, m[0], version, tag, version, facts.Previous))
			}
		}
		for _, m := range download.FindAllStringSubmatch(want, -1) {
			if m[1] != version {
				stray = append(stray, fmt.Sprintf("%s downloads %s's release: VERSION is %s", rel, m[1], version))
			}
		}
		for _, m := range rawFile.FindAllStringSubmatch(want, -1) {
			if m[1] != "v"+version {
				stray = append(stray, fmt.Sprintf("%s downloads a file of the repository at %s: VERSION %s gives its tag, v%s", rel, m[1], version, version))
			}
		}
		stray = append(stray, setupTokenProblems(rel, want)...)
	}
	return version, changes, slices.Compact(stray), nil
}

// writeInstallDocs is install-docs: it rewrites what InstallDocs finds.
func writeInstallDocs() error {
	version, changes, stray, err := InstallDocs(".")
	if err != nil {
		return err
	}
	for _, c := range changes {
		if err := os.WriteFile(c.File, []byte(c.Want), 0o644); err != nil { //nolint:gosec // G306: a public text file
			return err
		}
		fmt.Fprintf(os.Stderr, "%s written\n", c.File)
	}
	if len(stray) > 0 {
		return fmt.Errorf("left as they are, change them by hand:\n  %s", strings.Join(stray, "\n  "))
	}
	tag, _ := InstallTag(version)
	facts, _ := ReadHelpFacts(".")
	fmt.Fprintf(os.Stderr, "the documents give %s:%s for VERSION %s, and Help's example outputs skirl %s, schema %d, %s and the Wazuh files' revision %d (%d files changed)\n",
		imageName, tag, version, facts.Version, facts.Schema, facts.Go, facts.FilesRevision, len(changes))
	return nil
}
