// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The parts of the notices' generator a new dependency could get round
// (SEC1 CI8): a licence under another file name, one with notices beside
// it, a font without its licence, a licence text with backticks in it.
func TestNoticeParts(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := licenceTexts(dir); err == nil {
		t.Error("a module without a licence file was taken")
	}
	write("README.md", "not a licence")
	write("LICENSE-MIT", "Permission is hereby granted, free of charge, to any person")
	text, kind, err := licenceTexts(dir)
	if err != nil || kind != "MIT" || !strings.Contains(text, "Permission is hereby granted") || strings.Contains(text, "not a licence") {
		t.Errorf("LICENSE-MIT alone: %q %q %v", kind, text, err)
	}
	write("LICENSE", "Redistribution and use in source and binary forms ... Neither the name")
	write("PATENTS", "Additional IP Rights Grant")
	write("licence.txt", "a second spelling")
	text, kind, err = licenceTexts(dir)
	if err != nil || kind != "BSD-3-Clause; with LICENSE-MIT, PATENTS, licence.txt" || !strings.Contains(text, "PATENTS:\n\nAdditional IP Rights Grant") {
		t.Errorf("with notices beside it: %q\n%s\n%v", kind, text, err)
	}
	for text, want := range map[string]string{
		"Permission to use, copy, modify, and distribute this software for any purpose":    "ISC",
		"Permission to use, copy, modify, and/or distribute this software for any purpose": "ISC",
		"Apache License\nVersion 2.0, January 2004":                                        "Apache-2.0",
		"SIL OPEN FONT LICENSE Version 1.1":                                                "OFL-1.1",
		"Redistribution and use in source and binary forms, with or without":               "BSD-2-Clause",
		"All rights reserved, nothing granted":                                             "see the text",
	} {
		if got := licenceName(text); got != want {
			t.Errorf("licenceName(%q) = %q, want %q", text, got, want)
		}
	}
	if f := fence("a ``` b ```` c"); f != "`````" {
		t.Errorf("fence = %q", f)
	}

	root := t.TempDir()
	fontDir := filepath.Join(root, "web", "public", "fonts")
	_ = os.MkdirAll(fontDir, 0o750)
	_ = os.WriteFile(filepath.Join(fontDir, "inter-latin.woff2"), []byte("x"), 0o600)
	if _, err := fonts(root); err == nil {
		t.Error("a font without OFL-<name>.txt was taken")
	}
	_ = os.WriteFile(filepath.Join(fontDir, "OFL-inter.txt"), []byte("SIL OPEN FONT LICENSE Version 1.1"), 0o600)
	_ = os.WriteFile(filepath.Join(fontDir, "OFL-orphan.txt"), []byte("SIL OPEN FONT LICENSE Version 1.1"), 0o600)
	if _, err := fonts(root); err == nil {
		t.Error("a licence for no font was taken")
	}
	_ = os.Remove(filepath.Join(fontDir, "OFL-orphan.txt"))
	got, err := fonts(root)
	if err != nil || len(got) != 1 || got[0].name != "inter (inter-latin.woff2)" || got[0].kind != "OFL-1.1" {
		t.Errorf("fonts = %+v, %v", got, err)
	}
	if npmName("node_modules/a/node_modules/@b/c") != "@b/c" || npmName("node_modules/react") != "react" {
		t.Error("npmName")
	}
}

// A dependency added without regenerating the file is found by name, even
// when its name still appears elsewhere (in another module's licence text,
// or as the prefix of another name); one whose licence changed is found by
// TestNoticesAreCurrent.
func TestNoticesMissAnAddedModule(t *testing.T) {
	notices := readRoot(t, "THIRD_PARTY_NOTICES.md")
	for _, name := range []string{"github.com/coder/websocket", "golang.org/x/sys", "react"} {
		doctored := strings.Replace(notices, "- "+name+"\n", "- "+name+"-fork\n", 1)
		if doctored == notices {
			t.Fatalf("the notices do not list %s", name)
		}
		missing := unnamedDependencies(t, doctored)
		if !slices.Contains(missing, name) && !slices.Contains(missing, "npm:"+name) {
			t.Errorf("with %s's line gone, the check found %v", name, missing)
		}
	}
}
