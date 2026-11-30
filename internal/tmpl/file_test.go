// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"errors"
	"strings"
	"testing"
)

func TestNamedTemplates(t *testing.T) {
	src := "event: |\n  {{- if eq (header \"X-GitHub-Event\") \"push\" }}push{{ end }}\nevents:\n  - {id: push, label: Pushes}\n  - {id: star, label: Stars, default: false}\n" +
		"title: '{{ event }} by {{ .who }}{{ .nobody }}'\nmessage: |\n  {{ header \"Authorization\" }}{{ header \"x-forwarded-for\" }}{{ .who }}\n" +
		"priority: '4'\ntags: |\n  a,\n  {{ .who }}, ,\nclick: '{{ .nothing }}'\nactions:\n  - label: Open\n    url: '{{ .u }}'\n  - label: Gone\n    url: '{{ .missing }}'\n"
	f, err := ParseFile(src)
	if err != nil {
		t.Fatal(err)
	}
	r := begin(t, New(testFuncs()), `{"who": "ann", "u": "https://x.example"}`)
	on, _ := f.Selected("")
	got, err := r.File("github", f, on, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Event != "push" || got.Title != "push by ann" || got.Message != "ann" || got.Priority != "4" || strings.Join(got.Tags, "|") != "a|ann" ||
		got.Click != "" || len(got.Actions) != 1 || got.Actions[0].URL != "https://x.example" {
		t.Fatalf("%+v", got)
	}
	// Switched off, or nothing happened: dropped.
	off, _ := f.Selected("star")
	if _, err := begin(t, New(testFuncs()), `{}`).File("github", f, off, ""); !errors.Is(err, ErrDropped) {
		t.Fatalf("off: %v", err)
	}
	if _, err := f.Selected("push,fork"); code(err) != CodeEventsInvalid || !strings.Contains(err.Error(), "valid: push, star") {
		t.Fatalf("unknown: %v", err)
	}
	// Reaching into a missing object is an error in a named template.
	deep, _ := ParseFile("message: '{{ .missing.deeper }}'\n")
	if _, err := begin(t, New(testFuncs()), `{}`).File("d", deep, nil, ""); code(err) != CodeExecute || !strings.Contains(err.Error(), "use dig") {
		t.Fatalf("deep: %v", err)
	}
	// skip drops the publish.
	sk, _ := ParseFile("message: '{{ if .x }}{{ skip }}{{ end }}hello'\n")
	if _, err := begin(t, New(testFuncs()), `{"x": true}`).File("s", sk, nil, ""); !errors.Is(err, ErrDropped) {
		t.Fatalf("skip: %v", err)
	}
	// No priority part: the request's, as a template.
	np, _ := ParseFile("message: 'hi'\n")
	if got, err := begin(t, New(testFuncs()), `{"p": 5}`).File("n", np, nil, "{{ .p }}"); err != nil || got.Priority != "5" {
		t.Fatalf("%+v %v", got, err)
	}
}
