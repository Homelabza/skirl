// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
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

// RC4, section 3, item 2: the command that finds the setup token in the log
// is written one way for Docker, one for Compose and one for systemd, in
// every place that gives it: the README, deploy/, the guide, Help and the
// setup wizard (InstallDocs counts any other as stray, so
// TestInstallDocsAreCurrent fails on it). Here, each place gives the forms it
// should, so the search is seen to find them.
func TestSetupTokenCommandIsOneForm(t *testing.T) {
	docker, compose, systemd := SetupTokenCommands["docker"], SetupTokenCommands["compose"], SetupTokenCommands["systemd"]
	for rel, want := range map[string][]string{
		"README.md":                   {docker},
		"deploy/docker-compose.yml":   {compose},
		"deploy/skirl.service":        {systemd},
		installGuide:                  {systemd, docker, compose, systemd},
		"docs/help/diagnostics.md":    {docker, systemd},
		"web/src/setup/StepAdmin.tsx": {docker, systemd},
	} {
		if got := setupTokenCommand.FindAllString(readRoot(t, rel), -1); !slices.Equal(got, want) {
			t.Errorf("%s gives %q to find the setup token; want %q", rel, got, want)
		}
	}
	// The forms the wizard and Help gave until 1.0.0-rc.4, and others a page
	// might give, are stray; a count of the lines, as the guide's check
	// makes, is not one of these commands.
	dir := installDocsTree(t)
	for _, add := range []string{
		"\ndocker logs skirl 2>&1 | grep setup_token\n",
		"\njournalctl -u skirl | grep setup_token\n",
		"\nsudo journalctl -u skirl | grep setup_token | tail -n 1\n",
		"\ndocker logs skirl | grep setup_token | tail -n 1\n",
		"\ndocker compose logs skirl | grep setup_token\n",
		`<CodeBox text="docker logs skirl 2>&1 | grep setup_token | tail -1" />`,
	} {
		file := filepath.Join(dir, "web/src/setup/StepAdmin.tsx")
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append(b, add...), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, stray, err := InstallDocs(dir); err != nil || len(stray) != 1 || !strings.Contains(stray[0], "to find the setup token") {
			t.Errorf("the wizard with %q: %v, %v; want it named", strings.TrimSpace(add), stray, err)
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := setupTokenCommand.FindAllString("sudo journalctl -u skirl -o cat | grep -c 'setup_token=[0-9a-f]\\{64\\}$'\n", -1); len(got) != 0 {
		t.Errorf("a count of the token's lines is taken for the command: %q", got)
	}
}

// installDocsTree copies every file install-docs reads into a new
// directory, as the repository has them: the documents, and the sources of
// Help's facts (VERSION, set by setVersion; go.mod and the migrations;
// custom-skirl.py is in deploy/; published.json, set by publish).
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
	files = append(files, "VERSION", "go.mod", publishedFile)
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

// publish adds version to dir's published.json, as publishing its release
// does (by hand, once the draft is published).
func publish(t *testing.T, dir, version string) {
	t.Helper()
	file := filepath.Join(dir, publishedFile)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Doc      string            `json:"_"`
		Versions []string          `json:"versions"`
		Never    map[string]string `json:"never"`
	}
	if err := json.Unmarshal(b, &table); err != nil {
		t.Fatal(err)
	}
	table.Versions = append(table.Versions, version)
	if b, err = json.MarshalIndent(table, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// What a reader is given, for one version: tag is what to install,
// version what names that one release, previous the one going back names.
func checkInstallDocs(t *testing.T, dir, version, tag, previous string) {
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
	// The systemd path's unit comes from the version's tag, not main, so it
	// is the one written for the binary beside it (RC4, section 3, item 1).
	has("docs/install.md", "\ncurl -fsSLO https://raw.githubusercontent.com/homelabza/skirl/v"+version+"/deploy/skirl.service\n", 1)
	// Upgrading without Docker unpacks this version's archive; going back
	// runs the version published before it, and restores the copy this
	// version made before it changed the database (P1, section 2, item 4).
	same := 0
	if previous == version {
		same = 1 // the first release published: going back names itself
	}
	has("docs/help/upgrading.md", "restart the service, here for "+version+":\n", 1)
	has("docs/help/upgrading.md", "\ntar -xzf skirl_"+version+"_linux_amd64.tar.gz\n", 1)
	has("docs/help/upgrading.md", "\nsudo install -m 0755 skirl_"+version+"_linux_amd64/skirl ", 1+same)
	has("docs/help/upgrading.md", "\nsudo install -m 0755 skirl_"+previous+"_linux_amd64/skirl ", 1+same)
	has("docs/help/upgrading.md", "with the older image (here "+previous+")", 1)
	has("docs/help/upgrading.md", "--entrypoint /skirl ghcr.io/homelabza/skirl:"+previous+" restore --force --data-dir /data /data/backups/skirl-before-"+version+"-20261201T090000Z.db\n", 1)
	has("docs/help/upgrading.md", "set `image: ghcr.io/homelabza/skirl:"+previous+"` in `compose.yml`", 1)
	has("docs/help/upgrading.md", "run the same line with `:"+previous+"` in place of its tag", 1)
	has("docs/help/upgrading.md", "/var/lib/skirl/backups/skirl-before-"+version+"-20261201T090000Z.db\n", 1)
	has("docs/help/upgrading.md", "(`ghcr.io/homelabza/skirl:"+version+"@sha256:…`)", 1)
	// What skirl version prints, and a build that is not VERSION's own (RC1, last pass, 6).
	has("docs/help/commands.md", "```text\nskirl "+version+"\ncommit ", 1)
	has("docs/help/upgrading.md", "as in `"+version+"+97140aeda559`", 1)
	// The guide's sentence on which tags exist when does not change.
	has("docs/install.md", "Which tags exist when: a version's own tag (`1.0.0-rc.1`, `1.0.0`) from the moment its release run publishes it", 1)
	// And no image of Skirl's under a tag that does not exist then: VERSION's
	// own, the tag that moves to it, and on the page that goes back the one
	// published before it.
	for _, rel := range []string{"README.md", "docs/install.md", "deploy/docker-compose.yml", "docs/help/docker.md", "docs/help/backup.md", "docs/help/upgrading.md"} {
		for _, m := range imageRef.FindAllStringSubmatch(read(rel), -1) {
			if m[1] != tag && m[1] != version && (rel != "docs/help/upgrading.md" || m[1] != previous) {
				t.Errorf("VERSION %s: %s names %s", version, rel, m[0])
			}
		}
	}
}

// RC1, section 3: a release candidate's documents name its own version, and
// 1.0.0's the release form, with nothing edited by hand between them:
// install-docs run on a copy of the files, VERSION after VERSION. Going
// back names the version published before (P1, section 2, item 4): each
// step's release is published before the next, as the repository's list
// says 1.0.0-rc.2 was (1.0.0-rc.1 never was).
func TestInstallDocsFollowVERSION(t *testing.T) {
	dir := installDocsTree(t)
	for _, step := range []struct {
		version, tag, previous string
		published              bool
	}{
		{"1.0.0-rc.1", "1.0.0-rc.1", "1.0.0-rc.1", false},
		{"1.0.0-rc.2", "1.0.0-rc.2", "1.0.0-rc.2", false},
		{"1.0.0-rc.3", "1.0.0-rc.3", "1.0.0-rc.2", false},
		{"1.0.0-rc.4", "1.0.0-rc.4", "1.0.0-rc.3", false},
		{"1.0.0-rc.5", "1.0.0-rc.5", "1.0.0-rc.4", false},
		{"1.0.0-rc.6", "1.0.0-rc.6", "1.0.0-rc.5", false},
		{"1.0.0-rc.7", "1.0.0-rc.7", "1.0.0-rc.6", true},
		{"1.0.0", "1", "1.0.0-rc.7", true},
		{"1.0.1-rc.1", "1.0.1-rc.1", "1.0.0", true},
		{"1.0.1", "1", "1.0.0", true},
		{"1.1.0", "1", "1.0.1", true},
		{"2.0.0-rc.1", "2.0.0-rc.1", "1.1.0", true},
		{"2.0.0", "2", "1.1.0", true},
	} {
		changed := setVersion(t, dir, step.version)
		checkInstallDocs(t, dir, step.version, step.tag, step.previous)
		if step.published {
			publish(t, dir, step.version)
		}
		// From one release to the next of the same major version, only
		// the guide's own downloads and attestations change, and the
		// version Help's examples of skirl version print.
		if want := []string{"docs/help/commands.md", "docs/help/upgrading.md", installGuide}; step.version == "1.1.0" && !slices.Equal(changed, want) {
			t.Errorf("1.0.1 → 1.1.0 changed %v, want only %v", changed, want)
		}
	}
}

// RC4, section 3, item 1: CI's install job follows the systemd path with
// the guide's downloads served from the box, each by a -replace built from
// VERSION in the step (the release's files, and deploy/skirl.service at the
// version's tag); the guide runner refuses a -replace that matches nothing
// in the path (scripts/installguide), so the job fails when the guide
// downloads anything else. Here, what the step replaces is what install-docs
// writes, for a release candidate and for a release.
func TestInstallJobServesTheVersionsDownloads(t *testing.T) {
	run := stepRun(t, ".github/workflows/ci.yml", "install", `"Install guide: the binary with systemd"`)
	var olds []string
	words := shellWords(strings.ReplaceAll(run, "\\\n", " "))
	for i, w := range words {
		if w == "-replace" && i+1 < len(words) {
			old, _, _ := strings.Cut(words[i+1], "=>")
			olds = append(olds, old)
		}
	}
	want := []string{"https://github.com/homelabza/skirl/releases/download/v$version/", "https://raw.githubusercontent.com/homelabza/skirl/v$version/deploy/"}
	if !slices.Equal(olds, want) {
		t.Fatalf("ci.yml, the systemd path replaces %q; want %q, each from the version", olds, want)
	}
	dir := installDocsTree(t)
	for _, version := range []string{"1.0.0-rc.4", "1.0.0"} {
		setVersion(t, dir, version)
		b, err := os.ReadFile(filepath.Join(dir, installGuide))
		if err != nil {
			t.Fatal(err)
		}
		_, path, _ := strings.Cut(string(b), "<!-- path: systemd -->")
		path, _, _ = strings.Cut(path, "<!-- /path -->")
		for _, old := range olds {
			if old = strings.ReplaceAll(old, "$version", version); !strings.Contains(path, old) {
				t.Errorf("VERSION %s: the guide's systemd path has no %s, which CI serves from the box", version, old)
			}
		}
		if strings.Contains(path, "githubusercontent.com/homelabza/skirl/main/") {
			t.Errorf("VERSION %s: the guide's systemd path downloads from main", version)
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
		// A release named before it is published: today's going back at a pre-release.
		"docs/help/backup.md": "\nGo back with ghcr.io/homelabza/skirl:1.0.0 restore\n",
		"docs/help/phones.md": "\nhttps://github.com/homelabza/skirl/releases/download/v0.9.0/SHA256SUMS\n",
		// A file of deploy/ from main, or from another version's tag (RC4,
		// section 3, item 1): main's unit may not match the binary installed.
		"docs/install.md":       "\ncurl -fsSLO https://raw.githubusercontent.com/homelabza/skirl/main/deploy/skirl.service\n",
		"docs/reverse-proxy.md": "\nhttps://raw.githubusercontent.com/homelabza/skirl/v0.9.0/deploy/caddy/Caddyfile\n",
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

// P1, section 2, item 4: going back names the newest version published
// before VERSION; for a release, the newest release before it if there is
// one; the first published names itself.
func TestPreviousVersion(t *testing.T) {
	all := []string{"1.0.0-rc.2", "1.0.0-rc.3", "1.0.0", "1.0.1-rc.1", "1.0.1", "1.1.0"}
	for _, c := range []struct {
		version   string
		published []string
		want      string
	}{
		{"1.0.0-rc.3", []string{"1.0.0-rc.2"}, "1.0.0-rc.2"},
		{"1.0.0", all, "1.0.0-rc.3"}, // the last release candidate
		// The day 1.0.0 is published (RC4, section 5): only candidates before
		// it, so going back names the newest of them, which exists as an image
		// and an archive under its own version.
		{"1.0.0", []string{"1.0.0-rc.2", "1.0.0-rc.3", "1.0.0-rc.4"}, "1.0.0-rc.4"},
		{"1.0.0", all[:1], "1.0.0-rc.2"},  // rc.3 not yet listed: the one before, which exists too
		{"1.0.1", all, "1.0.0"},           // a release goes back to a release, not to 1.0.1-rc.1
		{"1.0.1-rc.2", all, "1.0.1-rc.1"}, // a release candidate to the newest of all
		{"1.2.0", all, "1.1.0"},
		{"1.0.0-rc.2", all, "1.0.0-rc.2"}, // nothing published before it
		{"1.0.0-rc.1", nil, "1.0.0-rc.1"},
	} {
		if got := PreviousVersion(c.version, c.published); got != c.want {
			t.Errorf("PreviousVersion(%s, %v) = %s, want %s", c.version, c.published, got, c.want)
		}
	}
	// The repository's own list: 1.0.0-rc.2 is published, 1.0.0-rc.1 never was.
	published, err := ReadPublished(ciRepoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(published, "1.0.0-rc.2") || slices.Contains(published, "1.0.0-rc.1") {
		t.Errorf("published.json lists %v", published)
	}
	if got := PreviousVersion("1.0.0-rc.3", published); got != "1.0.0-rc.2" {
		t.Errorf("1.0.0-rc.3 goes back to %s, want 1.0.0-rc.2", got)
	}
}

// published.json lists only versions the release workflow publishes, each
// once, and none of those it says were never published.
func TestReadPublishedRefuses(t *testing.T) {
	for body, want := range map[string]string{
		`{"versions": ["v1.0.0"]}`:                                   "is not a version the release workflow publishes",
		`{"versions": ["1.0.0-test.14"]}`:                            "is not a version the release workflow publishes",
		`{"versions": ["1.0.0-rc.2", "1.0.0-rc.2"]}`:                 "lists 1.0.0-rc.2 twice",
		`{"versions": ["1.0.0-rc.1"], "never": {"1.0.0-rc.1": "x"}}`: "as published, and as never published",
		`{"versions": "1.0.0"}`:                                      "cannot unmarshal",
	} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(publishedFile)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, publishedFile), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadPublished(dir); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
}
