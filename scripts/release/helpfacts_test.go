// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// RC1, last pass, 6: the facts install-docs writes into Help are what a
// build of this tree says of itself.
func TestHelpFactsAreTheCode(t *testing.T) {
	f, err := ReadHelpFacts(ciRepoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if f.Schema != store.SchemaVersion() {
		t.Errorf("schema %d, but this skirl carries %d", f.Schema, store.SchemaVersion())
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(ciRepoRoot, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if v := strings.TrimSpace(read(versionFile)); f.Version != v {
		t.Errorf("version %q, VERSION %q", f.Version, v)
	}
	if !regexp.MustCompile(`(?m)^(go |toolchain go)` + regexp.QuoteMeta(strings.TrimPrefix(f.Go, "go")) + `$`).MatchString(read("go.mod")) {
		t.Errorf("Go %q is not go.mod's", f.Go)
	}
	if !strings.Contains(read(wazuhScript), "\nREVISION = "+strconv.Itoa(f.FilesRevision)+"\n") {
		t.Errorf("revision %d is not custom-skirl.py's", f.FilesRevision)
	}
	if _, err := helpFacts(); err != nil {
		t.Fatal(err)
	}
}

// A new migration, another Go and new Wazuh files: install-docs writes each
// where Help's example outputs say it, and leaves the parts another
// generator writes to it.
func TestHelpFactsFollowTheirSources(t *testing.T) {
	dir := installDocsTree(t)
	setVersion(t, dir, "1.0.0-rc.1")
	f, err := ReadHelpFacts(dir)
	if err != nil {
		t.Fatal(err)
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(rel, text string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	has := func(rel, want string, n int) {
		t.Helper()
		if got := strings.Count(read(rel), want); got != n {
			t.Errorf("%s has %q %d times, want %d", rel, want, got, n)
		}
	}
	wazuh := read("docs/help/wazuh.md")

	schema, revision := f.Schema+1, f.FilesRevision+1
	write(filepath.Join(migrationsDir, fmt.Sprintf("%04d_next.sql", schema)), "SELECT 1;\n")
	write("go.mod", goModGo.ReplaceAllString(read("go.mod"), "go 1.28.1"))
	write(wazuhScript, revisionLine.ReplaceAllString(read(wazuhScript), "REVISION = "+strconv.Itoa(revision)))
	changed := setVersion(t, dir, "1.0.0-rc.1")
	if want := []string{"docs/help/backup.md", "docs/help/commands.md", "docs/help/connecting.md", "docs/help/upgrading.md"}; !slices.Equal(changed, want) {
		t.Errorf("changed %v, want %v", changed, want)
	}
	s := strconv.Itoa(schema)
	has("docs/help/commands.md", "\ngo     go1.28.1\nschema "+s+"\n```", 1)
	has("docs/help/backup.md", "(schema "+s+")", 2)
	has("docs/help/backup.md", "migrations make at version "+s+":", 1)
	has("docs/help/upgrading.md", "has schema version "+strconv.Itoa(schema+1)+", but this skirl carries only up to "+s+":", 1)
	has("docs/help/connecting.md", "Its files are revision "+strconv.Itoa(revision)+", the current one", 1)
	// The Wazuh page's files and check are npm run help-senders' to write.
	if read("docs/help/wazuh.md") != wazuh {
		t.Error("install-docs changed docs/help/wazuh.md's generated parts")
	}

	// A toolchain line, when go.mod has one, is the Go that builds.
	write("go.mod", read("go.mod")+"\ntoolchain go1.28.2\n")
	if changed := setVersion(t, dir, "1.0.0-rc.1"); !slices.Equal(changed, []string{"docs/help/commands.md"}) {
		t.Errorf("toolchain: changed %v", changed)
	}
	has("docs/help/commands.md", "\ngo     go1.28.2\n", 1)
}
