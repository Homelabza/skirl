// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var updateDocs = flag.Bool("update-docs", false, "rewrite the generated parts of the help pages on configuration and commands")

// Where each generated block is: the help pages (docs/specs/T2.md), shown in
// the app and on GitHub.
var configDocs = map[string]string{
	"serve":       "../../docs/help/configuration.md",
	"environment": "../../docs/help/configuration.md",
	"commands":    "../../docs/help/commands.md",
}

// A flag named in a flag's text, written as code in the table, so that a
// phone never breaks it over two lines ("sent by -" / "-trusted-proxies"
// until P1; web/src/styles/help.css keeps a name in code whole).
var flagInText = regexp.MustCompile(`(^|\s)(--[a-z][a-z-]*[a-z])`)

func flagRows(fs *flag.FlagSet, env func(name string) string) string {
	var b strings.Builder
	b.WriteString("| Flag | Environment | Default | What it does |\n|---|---|---|---|\n")
	fs.VisitAll(func(f *flag.Flag) {
		usage, _, _ := strings.Cut(f.Usage, " (env ")
		def := "`" + f.DefValue + "`"
		if f.DefValue == "" {
			def = "none"
		}
		e := "–"
		if name := env(f.Name); name != "" {
			e = "`" + name + "`"
		}
		usage = flagInText.ReplaceAllString(strings.ReplaceAll(usage, "|", "\\|"), "$1`$2`")
		fmt.Fprintf(&b, "| `--%s` | %s | %s | %s |\n", f.Name, e, def, usage)
	})
	return b.String()
}

// configurationReference is what the help pages' generated blocks
// hold, by name: every flag and environment variable, from the code.
func configurationReference() map[string]string {
	none := func(string) string { return "" }
	var s1, s2, s3, s4, s5, s6, s7, s8 string
	var b1, b2 bool
	serve := serveFlagSet(&s1, &s2, &s3, &s4, &s5, &s6, &s7, &s8, &b1, &b2)
	blocks := map[string]string{"serve": flagRows(serve, envName)}

	var env strings.Builder
	env.WriteString("| Environment | What it does |\n|---|---|\n")
	for _, e := range envOnly {
		fmt.Fprintf(&env, "| `%s` | %s |\n", e.Name, e.Usage)
	}
	blocks["environment"] = env.String()

	dataDirEnv := func(name string) string {
		switch name {
		case "data-dir":
			return "SKIRL_DATA_DIR"
		case "listen":
			return "SKIRL_LISTEN"
		}
		return ""
	}
	var cmds strings.Builder
	add := func(name string, fs *flag.FlagSet) {
		fmt.Fprintf(&cmds, "#### skirl %s\n\n", name)
		n := 0
		fs.VisitAll(func(*flag.Flag) { n++ })
		if n == 0 {
			cmds.WriteString("No flags.\n\n")
			return
		}
		cmds.WriteString(flagRows(fs, dataDirEnv) + "\n")
	}
	fs, _, _ := backupFlagSet(none)
	add("backup FILE", fs)
	fs, _, _ = restoreFlagSet(none)
	add("restore FILE", fs)
	fs, _, _ = healthFlagSet(none)
	add("health", fs)
	names := make([]string, 0, len(adminCommands))
	for k := range adminCommands {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, name := range names {
		group, sub, _ := strings.Cut(name, " ")
		afs := adminFlagSet(group, sub)
		var f adminFlags
		f.define(afs, group, sub)
		add(name, afs)
	}
	blocks["commands"] = strings.TrimRight(cmds.String(), "\n") + "\n"
	return blocks
}

// The help pages list every flag and environment variable as the code
// defines them (docs/specs/R1.md, section 6; docs/specs/T2.md). After
// changing a flag:
// go test ./cmd/skirl -run TestConfigurationReference -args -update-docs
func TestConfigurationReference(t *testing.T) {
	docs := map[string]string{}
	for _, file := range configDocs {
		if _, ok := docs[file]; ok {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		docs[file] = string(raw)
	}
	names := make([]string, 0, len(configDocs))
	for name := range configDocs {
		names = append(names, name)
	}
	slices.Sort(names)
	ref := configurationReference()
	for _, name := range names {
		file, want := configDocs[name], ref[name]
		doc := docs[file]
		begin := "<!-- generated:" + name + " -->\n"
		end := "<!-- end:" + name + " -->"
		i, j := strings.Index(doc, begin), strings.Index(doc, end)
		if i < 0 || j < i {
			t.Fatalf("%s has no %q … %q block", file, begin, end)
		}
		got := doc[i+len(begin) : j]
		if got == want {
			continue
		}
		if *updateDocs {
			docs[file] = doc[:i+len(begin)] + want + doc[j:]
			continue
		}
		t.Errorf("%s's %q block differs from the code; run: go test ./cmd/skirl -run TestConfigurationReference -args -update-docs\n--- want\n%s", file, name, want)
	}
	if *updateDocs {
		for file, doc := range docs {
			if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
