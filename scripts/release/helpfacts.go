// SPDX-License-Identifier: AGPL-3.0-only

package main

// What Help's example outputs say a build of Skirl is (RC1, last pass, 6):
// the version skirl version prints, the database's schema in skirl
// version, backup, restore and their refusals, the Go it was built with,
// and the Wazuh files' revision the Send tab quotes; and (P1, section 2,
// item 4) the version a person goes back to on the Upgrading page, the one
// published before VERSION (previous.go). Help is the Markdown in
// docs/help, read on GitHub and bundled by the web app as it is
// (web/src/help/pages.ts), so the values are written into the pages, from
// their sources, by install-docs: the step that follows raising VERSION
// already, and now adding a migration, moving go.mod's Go and raising the
// files' REVISION too. helpfacts.json says where each value is;
// web/tools/helpVersions.test.ts reads the same file and fails when a page
// says anything else, or names a version, schema, Go, build or revision in
// an example output that no entry covers. The parts of a page another
// generator writes (<!-- generated:… -->, npm run help-senders and
// TestConfigurationReference) are left to it.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

//go:embed helpfacts.json
var helpFactsJSON []byte

// HelpFacts are what a build of a tree says of itself.
type HelpFacts struct {
	Version       string // VERSION, as a release build prints it
	Schema        int    // the newest migration: store.SchemaVersion
	Go            string // go.mod's toolchain, as runtime.Version writes it: go1.27.4
	FilesRevision int    // deploy/wazuh/custom-skirl.py's REVISION
	Previous      string // the version published before Version (PreviousVersion)
}

const (
	migrationsDir = "internal/store/migrations"
	wazuhScript   = "deploy/wazuh/custom-skirl.py"
)

var (
	// migrationFile is internal/store's migrationName: NNNN_name.sql.
	migrationFile = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)
	goModGo       = regexp.MustCompile(`(?m)^go (\d+\.\d+(?:\.\d+)?)\s*$`)
	goModTool     = regexp.MustCompile(`(?m)^toolchain (go\d+\.\d+(?:\.\d+)?)\s*$`)
	revisionLine  = regexp.MustCompile(`(?m)^REVISION = (\d+)$`)
)

// ReadHelpFacts reads the facts of the tree at root from their sources.
func ReadHelpFacts(root string) (HelpFacts, error) {
	var f HelpFacts
	read := func(rel string) (string, error) {
		b, err := os.ReadFile(filepath.Join(root, rel)) //nolint:gosec // G304: a file of the repository's own
		return string(b), err
	}
	v, err := read(versionFile)
	if err != nil {
		return f, err
	}
	if f.Version = strings.TrimSpace(v); !fileVersionPattern.MatchString(f.Version) {
		return f, fmt.Errorf("%s says %q", versionFile, f.Version)
	}
	entries, err := os.ReadDir(filepath.Join(root, migrationsDir))
	if err != nil {
		return f, err
	}
	for _, e := range entries {
		if m := migrationFile.FindStringSubmatch(e.Name()); m != nil {
			n, _ := strconv.Atoi(m[1])
			f.Schema = max(f.Schema, n)
		}
	}
	if f.Schema == 0 {
		return f, fmt.Errorf("%s: no migration", migrationsDir)
	}
	mod, err := read("go.mod")
	if err != nil {
		return f, err
	}
	if m := goModTool.FindStringSubmatch(mod); m != nil {
		f.Go = m[1]
	} else if m := goModGo.FindStringSubmatch(mod); m != nil {
		f.Go = "go" + m[1]
	} else {
		return f, fmt.Errorf("go.mod names no Go version")
	}
	script, err := read(wazuhScript)
	if err != nil {
		return f, err
	}
	m := revisionLine.FindStringSubmatch(script)
	if m == nil {
		return f, fmt.Errorf("%s has no REVISION line", wazuhScript)
	}
	f.FilesRevision, _ = strconv.Atoi(m[1])
	published, err := ReadPublished(root)
	if err != nil {
		return f, err
	}
	f.Previous = PreviousVersion(f.Version, published)
	return f, nil
}

// value is the fact a helpfacts.json entry's "is" names.
func (f HelpFacts) value(is string) (string, error) {
	switch is {
	case "version":
		return f.Version, nil
	case "schema":
		return strconv.Itoa(f.Schema), nil
	case "newer schema":
		return strconv.Itoa(f.Schema + 1), nil
	case "go":
		return f.Go, nil
	case "files revision":
		return strconv.Itoa(f.FilesRevision), nil
	case "previous version":
		return f.Previous, nil
	}
	return "", fmt.Errorf("helpfacts.json: no fact %q", is)
}

// helpFact is an entry of helpfacts.json. Section, when set, is the text
// of the ## heading the entry holds under (up to the next ## heading): a
// line the same pattern matches elsewhere is another entry's.
type helpFact struct {
	In, Is, Pattern, Section string
	re                       *regexp.Regexp
}

// helpFacts is helpfacts.json, each pattern compiled; each must capture
// exactly the value.
var helpFacts = sync.OnceValues(readHelpFactTable)

func readHelpFactTable() ([]helpFact, error) {
	var table struct{ Facts []helpFact }
	if err := json.Unmarshal(helpFactsJSON, &table); err != nil {
		return nil, fmt.Errorf("helpfacts.json: %w", err)
	}
	for i := range table.Facts {
		h := &table.Facts[i]
		re, err := regexp.Compile(h.Pattern)
		if err != nil {
			return nil, fmt.Errorf("helpfacts.json: %w", err)
		}
		if re.NumSubexp() != 1 || (h.In != "output" && h.In != "page") {
			return nil, fmt.Errorf("helpfacts.json: %q: want one group, and in output or page", h.Pattern)
		}
		if _, err := (HelpFacts{}).value(h.Is); err != nil {
			return nil, err
		}
		h.re = re
	}
	return table.Facts, nil
}

// HelpFactsText is a help page's text with every fact helpfacts.json finds,
// outside the parts another generator writes, set to f's.
func HelpFactsText(text string, f HelpFacts) (string, error) {
	facts, err := helpFacts()
	if err != nil {
		return "", err
	}
	lines := strings.Split(text, "\n")
	fence, generated, section := "", false, ""
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case fence == "" && strings.HasPrefix(line, "## "):
			section = strings.TrimSpace(line[3:])
			continue
		case strings.HasPrefix(line, "<!-- generated:"):
			generated = true
			continue
		case strings.HasPrefix(line, "<!-- end:"):
			generated = false
			continue
		case strings.HasPrefix(trimmed, "```"):
			if fence == "" {
				fence = "```" + strings.TrimPrefix(trimmed, "```")
			} else {
				fence = ""
			}
			continue
		}
		if generated || !strings.ContainsAny(line, "0123456789") {
			continue
		}
		for _, h := range facts {
			if (h.In == "output" && fence != "```text") || (h.Section != "" && h.Section != section) {
				continue
			}
			want, _ := f.value(h.Is)
			lines[i] = replaceGroup(h.re, lines[i], want)
		}
	}
	return strings.Join(lines, "\n"), nil
}

// replaceGroup is line with re's group, in every match, replaced by want.
func replaceGroup(re *regexp.Regexp, line, want string) string {
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(line, -1) {
		b.WriteString(line[last:m[2]])
		b.WriteString(want)
		last = m[3]
	}
	b.WriteString(line[last:])
	return b.String()
}
