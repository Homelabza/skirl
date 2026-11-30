// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInstallTag(t *testing.T) {
	for version, want := range map[string]string{
		"1.0.0-test.14": "1.0.0-test.14",
		"1.0.0-rc.1":    "1.0.0-rc.1",
		"1.0.0":         "1",
		"1.4.2":         "1",
		"2.0.0-rc.3":    "2.0.0-rc.3",
		"2.0.0":         "2",
		"0.9.1":         "0.9",
	} {
		got, err := InstallTag(version)
		if err != nil || got != want {
			t.Errorf("InstallTag(%q) = %q, %v; want %q", version, got, err, want)
		}
		// The tag the documents follow is one promote.yml moves to this
		// version when it is the newest (scripts/release MovingTags), or,
		// for a pre-release, which moves none, its own.
		moving, err := MovingTags(version, nil)
		switch {
		case strings.Contains(version, "-test."):
			// never published: no tag at all
		case err != nil:
			t.Errorf("MovingTags(%q): %v", version, err)
		case strings.Contains(version, "-rc."):
			if len(moving) != 0 || got != version {
				t.Errorf("%s: moving tags %v, install tag %q: a release candidate has only its own", version, moving, got)
			}
		case !slices.Contains(moving, got):
			t.Errorf("%s: install tag %q is not among the tags that move to it, %v", version, got, moving)
		}
	}
	for _, bad := range []string{"", "1.0", "v1.0.0", "1.0.0+abc", "latest"} {
		if _, err := InstallTag(bad); err == nil {
			t.Errorf("InstallTag(%q): no error", bad)
		}
	}
	if got, _ := DocImages("1.0.0-rc.1"); !slices.Equal(got, []string{"ghcr.io/homelabza/skirl:1.0.0-rc.1"}) {
		t.Errorf("DocImages(1.0.0-rc.1) = %v", got)
	}
	if got, _ := DocImages("1.0.0"); !slices.Equal(got, []string{"ghcr.io/homelabza/skirl:1", "ghcr.io/homelabza/skirl:1.0.0"}) {
		t.Errorf("DocImages(1.0.0) = %v", got)
	}
}

// RC1, section 3: the README, deploy/, the guide, Help and the Send tab
// name the tag VERSION gives, and nothing else of Skirl's; and (RC1, last
// pass, 6) Help's example outputs say the version, schema, Go and files'
// revision of this tree (helpfacts.go).
func TestInstallDocsAreCurrent(t *testing.T) {
	version, changes, stray, err := InstallDocs(ciRepoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		t.Errorf("%s does not say what VERSION %s, the newest migration, go.mod or custom-skirl.py's REVISION gives: run go run ./scripts/release install-docs", c.File, version)
	}
	for _, s := range stray {
		t.Error(s)
	}
}

// installDocsTree copies every file install-docs reads into a new
// directory, as the repository has them: the documents, and the sources of
// Help's facts (VERSION, set by setVersion; go.mod and the migrations;
// custom-skirl.py is in deploy/).
func installDocsTree(t *testing.T) string {
	t.Helper()
	files, err := InstallDocFiles(ciRepoRoot)
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := filepath.Glob(filepath.Join(ciRepoRoot, migrationsDir, "*.sql"))
	if err != nil || len(migrations) == 0 {
		t.Fatalf("migrations: %v %v", migrations, err)
	}
	files = append(files, "VERSION", "go.mod")
	for _, m := range migrations {
		files = append(files, filepath.ToSlash(filepath.Join(migrationsDir, filepath.Base(m))))
	}
	dir := t.TempDir()
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(ciRepoRoot, rel))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// setVersion writes version to dir's VERSION and runs install-docs there,
// as raising VERSION does; it returns the files it changed.
func setVersion(t *testing.T, dir, version string) []string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, versionFile), []byte(version+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, changes, stray, err := InstallDocs(dir)
	if err != nil {
		t.Fatal(err)
	}
	var changed []string
	for _, c := range changes {
		if err := os.WriteFile(filepath.Join(dir, c.File), []byte(c.Want), 0o600); err != nil {
			t.Fatal(err)
		}
		changed = append(changed, c.File)
	}
	if len(stray) > 0 {
		t.Errorf("VERSION %s: %s", version, strings.Join(stray, "; "))
	}
	// Written once, the files are what install-docs writes: a second run changes nothing.
	if _, again, _, _ := InstallDocs(dir); len(again) > 0 {
		t.Errorf("VERSION %s: a second install-docs changes %s", version, again[0].File)
	}
	return changed
}

// What a reader is given, for one version: tag is what to install,
// version what names that one release.
func checkInstallDocs(t *testing.T, dir, version, tag string) {
	t.Helper()
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	has := func(rel, want string, n int) {
		t.Helper()
		if got := strings.Count(read(rel), want); got != n {
			t.Errorf("VERSION %s: %s has %q %d times, want %d", version, rel, want, got, n)
		}
	}
	server, companion := "ghcr.io/homelabza/skirl:"+tag, "ghcr.io/homelabza/skirl-docker:"+tag
	// The README's quick start, the plain compose files, every compose file of the guide.
	has("README.md", "-v skirl-data:/data "+server+"\n", 1)
	has("deploy/docker-compose.yml", "    image: "+server+"\n", 1)
	has("deploy/traefik/compose.yml", "    image: "+server+"\n", 1)
	has("deploy/cloudflare-tunnel/compose.yml", "    image: "+server+"\n", 1)
	has("docs/install.md", "    image: "+server+"\n", 5)
	// The companion: its compose files, Help's copies and the Send tab's.
	has("deploy/docker-companion/compose.yml", "    image: "+companion+"\n", 1)
	has("deploy/docker-companion/compose.safer.yml", "    image: "+companion+"\n", 1)
	has("docs/help/docker.md", "       image: "+companion+"\n", 2)
	has("web/src/topic/dockerCompanion.ts", "export const COMPANION_IMAGE = '"+companion+"'\n", 1)
	// Help's commands that run the image a reader installed.
	has("docs/help/backup.md", ":ro "+server+" restore ", 2)
	has("docs/help/configuration.md", "SKIRL_BASE_URL=https://notify.example.com "+server+"\n", 1)
	has("docs/help/upgrading.md", "docker pull "+server+"\n", 1)
	has("docs/help/upgrading.md", "-v skirl-data:/data "+server+"\n", 1)
	// What only the version itself names: the binary's download and what
	// it says, its attestation, the image whose digest to look up and pin.
	has("docs/install.md", "releases/download/v"+version+"/skirl_"+version+"_linux_amd64.tar.gz\n", 1)
	has("docs/install.md", "releases/download/v"+version+"/SHA256SUMS\n", 1)
	has("docs/install.md", "\nskirl_"+version+"_linux_amd64.tar.gz: OK\n", 1)
	has("docs/install.md", "\nskirl "+version+"\n", 1)
	has("docs/install.md", "gh attestation verify skirl_"+version+"_linux_amd64.tar.gz ", 1)
	has("docs/install.md", "gh attestation verify oci://ghcr.io/homelabza/skirl:"+version+" ", 1)
	has("docs/install.md", "release.yml@refs/tags/v"+version+" --source-ref refs/tags/v"+version+" ", 3)
	has("docs/install.md", "imagetools inspect ghcr.io/homelabza/skirl:"+version+"\n", 1)
	has("docs/install.md", "`image: ghcr.io/homelabza/skirl:"+version+"@sha256:<digest>`", 1)
	has("docs/install.md", "build-in-images.sh "+version+" out", 1)
	// The going-back example stays an older release's, whatever VERSION says.
	has("docs/help/upgrading.md", "ghcr.io/homelabza/skirl:1.0.0 restore", 1)
	// What skirl version prints, and a build that is not VERSION's own (RC1, last pass, 6).
	has("docs/help/commands.md", "```text\nskirl "+version+"\ncommit ", 1)
	has("docs/help/upgrading.md", "as in `"+version+"+97140aeda559`", 1)
	// The guide's sentence on which tags exist when does not change.
	has("docs/install.md", "Which tags exist when: a version's own tag (`1.0.0-rc.1`, `1.0.0`) from the moment its release run publishes it", 1)
	// And no image of Skirl's under a tag that does not exist then.
	for _, rel := range []string{"README.md", "docs/install.md", "deploy/docker-compose.yml", "docs/help/docker.md", "docs/help/backup.md"} {
		for _, m := range imageRef.FindAllStringSubmatch(read(rel), -1) {
			if m[1] != tag && m[1] != version {
				t.Errorf("VERSION %s: %s names %s", version, rel, m[0])
			}
		}
	}
}

// RC1, section 3: a release candidate's documents name its own version, and
// 1.0.0's the release form, with nothing edited by hand between them:
// install-docs run on a copy of the files, VERSION after VERSION.
func TestInstallDocsFollowVERSION(t *testing.T) {
	dir := installDocsTree(t)
	for _, step := range []struct{ version, tag string }{
		{"1.0.0-rc.1", "1.0.0-rc.1"},
		{"1.0.0-rc.2", "1.0.0-rc.2"},
		{"1.0.0", "1"},
		{"1.0.1-rc.1", "1.0.1-rc.1"},
		{"1.0.1", "1"},
		{"1.1.0", "1"},
		{"2.0.0-rc.1", "2.0.0-rc.1"},
		{"2.0.0", "2"},
	} {
		changed := setVersion(t, dir, step.version)
		checkInstallDocs(t, dir, step.version, step.tag)
		// From one release to the next of the same major version, only
		// the guide's own downloads and attestations change, and the
		// version Help's examples of skirl version print.
		if want := []string{"docs/help/commands.md", "docs/help/upgrading.md", installGuide}; step.version == "1.1.0" && !slices.Equal(changed, want) {
			t.Errorf("1.0.1 → 1.1.0 changed %v, want only %v", changed, want)
		}
	}
}

// What install-docs does not write, the test refuses: a page that names an
// image of Skirl's or a download VERSION does not give.
func TestInstallDocsRefuseOtherTags(t *testing.T) {
	dir := installDocsTree(t)
	setVersion(t, dir, "1.0.0-rc.1")
	for rel, add := range map[string]string{
		"README.md":               "\nPinned: ghcr.io/homelabza/skirl:0.9.0@sha256:0123\n",
		"docs/help/start-here.md": "\nAn old one: ghcr.io/homelabza/skirl-docker:0.9.0\n",
		"docs/help/upgrading.md":  "\nThe newest of 1.0: ghcr.io/homelabza/skirl:1.0.4\n",
		"docs/help/phones.md":     "\nhttps://github.com/homelabza/skirl/releases/download/v0.9.0/SHA256SUMS\n",
	} {
		file := filepath.Join(dir, rel)
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append(b, add...), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, stray, err := InstallDocs(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(stray) != 1 || !strings.HasPrefix(stray[0], rel+" ") {
			t.Errorf("%s with %q: %v, want it named", rel, strings.TrimSpace(add), stray)
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A tag that moves, left anywhere, is VERSION's after install-docs.
	file := filepath.Join(dir, "docs/help/commands.md")
	b, _ := os.ReadFile(file)
	if err := os.WriteFile(file, append(b, "\ndocker pull ghcr.io/homelabza/skirl:latest\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed := setVersion(t, dir, "1.0.0-rc.1"); !slices.Equal(changed, []string{"docs/help/commands.md"}) {
		t.Errorf("changed %v", changed)
	}
	if b, _ := os.ReadFile(file); !strings.HasSuffix(string(b), "docker pull ghcr.io/homelabza/skirl:1.0.0-rc.1\n") {
		t.Errorf("docs/help/commands.md ends %q", string(b)[len(b)-60:])
	}
}
