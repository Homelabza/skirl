// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/tmpl"
)

// The help map (docs/help/map.json; docs/specs/T2.md, section 1): every
// thing a person can do or be shown, by kind, to the help page and heading
// that explains it. This test finds what the server and the companion
// define — commands, flags, variables, settings, templates and their
// events, Diagnostics' checks, error codes, delivery reasons, device states
// and the companion's settings — and fails when one has no entry, or an
// entry names one that no longer exists. web/tools/helpMap.test.ts does the
// same for what the web app defines, and checks every entry's page and
// heading exist.

const helpMapFile = "../../docs/help/map.json"

func readHelpMap(t *testing.T) map[string]map[string]string {
	t.Helper()
	raw, err := os.ReadFile(helpMapFile)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("%s: %v", helpMapFile, err)
	}
	m := map[string]map[string]string{}
	for kind, v := range top {
		if strings.HasPrefix(kind, "_") {
			continue // a note
		}
		var entries map[string]string
		if err := json.Unmarshal(v, &entries); err != nil {
			t.Fatalf("%s: %s: %v", helpMapFile, kind, err)
		}
		m[kind] = entries
	}
	return m
}

// source is the Go files of a directory, tests left out.
func source(t *testing.T, dir string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	return b.String()
}

// all is every first submatch of re in s, once each, sorted.
func all(re *regexp.Regexp, s string) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}

// helpItems is what the server and the companion define, by kind, as the
// map keys them.
func helpItems(t *testing.T) map[string][]string {
	t.Helper()
	items := map[string][]string{}
	add := func(kind string, keys ...string) {
		for _, k := range keys {
			if !slices.Contains(items[kind], k) {
				items[kind] = append(items[kind], k)
			}
		}
	}
	flagsOf := func(cmd string, fs *flag.FlagSet) {
		fs.VisitAll(func(f *flag.Flag) { add("flag", cmd+" --"+f.Name) })
	}

	// Commands and flags: what run dispatches, and each one's flag set.
	main := source(t, ".")
	sw := main[strings.Index(main, "switch args[0] {"):]
	sw = sw[:strings.Index(sw, "\n\t}\n")]
	for _, c := range all(regexp.MustCompile(`case "([a-z]+)"`), sw) {
		if c == "user" || c == "token" || c == "topic" || c == "template" {
			continue // the admin commands, below
		}
		add("command", "skirl "+c)
	}
	none := func(string) string { return "" }
	var s1, s2, s3, s4, s5, s6, s7, s8 string
	var b1, b2 bool
	serve := serveFlagSet(&s1, &s2, &s3, &s4, &s5, &s6, &s7, &s8, &b1, &b2)
	flagsOf("skirl serve", serve)
	serve.VisitAll(func(f *flag.Flag) { add("variable", envName(f.Name)) })
	for _, e := range envOnly {
		add("variable", e.Name)
	}
	fs, _, _ := backupFlagSet(none)
	flagsOf("skirl backup", fs)
	fs, _, _ = restoreFlagSet(none)
	flagsOf("skirl restore", fs)
	fs, _, _ = healthFlagSet(none)
	flagsOf("skirl health", fs)
	for name := range adminCommands {
		add("command", "skirl "+name)
		group, sub, _ := strings.Cut(name, " ")
		afs := flag.NewFlagSet(name, flag.ContinueOnError)
		afs.String("data-dir", "./data", "data directory")
		var f adminFlags
		f.define(afs, group, sub)
		flagsOf("skirl "+name, afs)
	}

	// Settings: every key the server stores one under.
	key := regexp.MustCompile(`\bKey[A-Z]\w*\s*=\s*"([a-z_.]+)"`)
	add("setting", all(key, source(t, "../../internal/settings"))...)
	add("setting", all(key, source(t, "../../internal/ratelimit"))...)

	// The built-in templates, their other names and their events.
	for _, name := range tmpl.BuiltinNames() {
		add("template", name)
		add("template", tmpl.Aliases(name)...)
		f, _, ok := tmpl.Builtin(name)
		if !ok {
			t.Fatalf("no built-in %s", name)
		}
		for _, e := range f.Events {
			add("event", name+"/"+e.ID)
		}
	}

	// Diagnostics' checks.
	add("check", all(regexp.MustCompile(`Check\{ID:\s*"([a-z-]+)"`), source(t, "../../internal/diagnostics"))...)

	// Every error code the API can answer with.
	add("error", all(regexp.MustCompile(`Code:\s*(\d{5})`), source(t, "../../internal/api"))...)

	// Delivery: each status, each reason a delivery line can give, and each
	// state of a device.
	store := source(t, "../../internal/store")
	for _, s := range all(regexp.MustCompile(`\bDelivery[A-Z]\w*\s*=\s*"([a-z]+)"`), store) {
		add("status", s)
	}
	for _, r := range all(regexp.MustCompile(`\bReason[A-Z]\w*\s*=\s*"([^"]+)"`), source(t, "../../internal/push")) {
		add("status", "reason/"+r)
	}
	for _, s := range all(regexp.MustCompile(`\bDevice(?:Receiving|Waiting|Failing)\s*=\s*"([a-z]+)"`), store) {
		add("status", "device/"+s)
	}

	// The Docker companion: its commands and its settings.
	companion := source(t, "../skirl-docker")
	for _, c := range all(regexp.MustCompile(`case (?:"", )?"([a-z]+)"`), companion) {
		add("companion", "skirl-docker "+c)
	}
	settings := source(t, "../../internal/dockerwatch")
	add("companion", all(regexp.MustCompile(`getenv\("([A-Z_]+)"\)`), settings)...)
	add("companion", all(regexp.MustCompile(`\{"([A-Z_]+)", &s\.`), settings)...)
	add("companion", "label skirl.notify")
	return items
}

func TestHelpMapCoversTheServer(t *testing.T) {
	m := readHelpMap(t)
	items := helpItems(t)
	// Enough of each kind that a pattern that stopped matching is noticed.
	for kind, least := range map[string]int{"command": 20, "flag": 40, "variable": 10, "setting": 20, "template": 10, "event": 40, "check": 5, "error": 60, "status": 12, "companion": 8} {
		if len(items[kind]) < least {
			t.Errorf("found %d of %s in the code, want at least %d: has the code moved? %v", len(items[kind]), kind, least, items[kind])
		}
	}
	for kind, keys := range items {
		for _, k := range keys {
			if m[kind][k] == "" {
				t.Errorf("%s %q has no help entry: add it to docs/help/map.json under %q, with the page and heading that explain it", kind, k, kind)
			}
		}
		for k := range m[kind] {
			if !slices.Contains(keys, k) && !webOwned(kind, k) {
				t.Errorf("docs/help/map.json: %s %q is not in the code any more", kind, k)
			}
		}
	}
}

// webOwned are the entries of these kinds that web/tools/helpMap.test.ts
// finds in the web app: the setup wizard's checks run in the browser, and
// "network" is the app's own text when it cannot reach the server.
func webOwned(kind, key string) bool {
	return (kind == "check" && strings.HasPrefix(key, "setup/")) || (kind == "error" && key == "network")
}
