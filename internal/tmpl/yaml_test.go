// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/textsafe"
)

func TestParseYAML(t *testing.T) {
	src := "# comment\ntitle: |\n  {{- if .a }}\n  x\n\n  y{{ end }}\n\nmessage: |-\n  one\n  two\npriority: '{{ if eq .a \"b\" }}5{{ end }}'\nreply: ok\nevent: a\nevents:\n  - {id: a, label: \"Alert, firing\", default: true}\n  - {id: b,   label: 'It''s B', default: false}\nactions:\n  - label: Open\n    url: '{{ .u }}'\n  - label: \"Two\"\n    url: x\n"
	f, err := ParseFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if *f.Title != "{{- if .a }}\nx\n\ny{{ end }}\n" || *f.Message != "one\ntwo" || *f.Priority != `{{ if eq .a "b" }}5{{ end }}` || f.Reply != "ok" {
		t.Fatalf("%q %q %q %q", *f.Title, *f.Message, *f.Priority, f.Reply)
	}
	if len(f.Events) != 2 || f.Events[0] != (EventKind{"a", "Alert, firing", true}) || f.Events[1] != (EventKind{"b", "It's B", false}) {
		t.Fatalf("%+v", f.Events)
	}
	if len(f.Actions) != 2 || f.Actions[0] != (Action{"Open", "{{ .u }}"}) || f.Actions[1] != (Action{"Two", "x"}) {
		t.Fatalf("%+v", f.Actions)
	}
	// An ntfy template file, three parts.
	nt, err := ParseFile("title: |\n  {{ .t }}\nmessage: |\n  {{ .m }}\n")
	if err != nil || *nt.Title != "{{ .t }}\n" || nt.Priority != nil || nt.Reply != "" {
		t.Fatalf("%v %+v", err, nt)
	}
	for _, bad := range []string{
		"title: >\n  folded\n", "unknown: x\n", "title: x\ntitle: y\n", "  title: x\n", "events:\n  - {id: A}\n",
		"actions:\n  - label: x\n", "reply: maybe\n", "events:\n  - {id: a}\n", "title: [a, b]\n", "events:\n  - {id: a, label: \"x}\n",
	} {
		if _, err := ParseFile(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// The drafted built-ins parse (docs/specs/m6c-presets).
func TestDraftsParse(t *testing.T) {
	files, _ := filepath.Glob("../../docs/specs/m6c-presets/*.yml")
	if len(files) != 7 {
		t.Fatalf("%d drafts", len(files))
	}
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		f, err := ParseFile(string(b))
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(p), err)
			continue
		}
		if f.Message == nil || !strings.Contains(*f.Message, "{{") {
			t.Errorf("%s: no message", filepath.Base(p))
		}
	}
}

func TestFormatFileRoundTrip(t *testing.T) {
	s := func(v string) *string { return &v }
	f := &File{
		Title: s("  indented\nfirst line"), Message: s("{{- if .a }}\n  x\n{{ end }}\n"), Priority: s("it's 5"), Tags: s("  padded"),
		Click: s("a\nb"), SequenceID: s("x\n\n"), Event: s("{{ .e }}"), Reply: "ok",
		Events:  []EventKind{{"push", "Pushes, all", true}, {"star", `Stars "too"`, false}},
		Actions: []Action{{"Open it", "{{ .url }}"}, {"Two\nlines", "u"}},
	}
	got, err := ParseFile(FormatFile(f))
	if err != nil {
		t.Fatalf("%v\n%s", err, FormatFile(f))
	}
	same := func(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	if !same(got.Title, f.Title) || !same(got.Message, f.Message) || !same(got.Priority, f.Priority) || !same(got.Tags, f.Tags) ||
		!same(got.Click, f.Click) || !same(got.SequenceID, f.SequenceID) || !same(got.Event, f.Event) || got.Reply != "ok" ||
		len(got.Events) != 2 || got.Events[1] != f.Events[1] || len(got.Actions) != 2 || got.Actions[1] != (Action{"Two lines", "u"}) {
		t.Fatalf("round trip\n%s\n%+v", FormatFile(f), got)
	}
}

// Each block style reads as YAML reads it (the values are what
// gopkg.in/yaml.v3 reads from the same files), and FormatFile writes it back
// so that it reads the same, at the end of the file too. The weekly fuzz run
// found a |+ block that ends the file read with one line break too many:
// the end of the file was taken for an empty line
// (testdata/fuzz/FuzzYAMLTemplate/363b6ecc7d90cfeb; its file has no space
// after the colon, which YAML needs and this reader does not, so it reads as
// the next one). Folded blocks (>, >-, >+) are refused, never half read. A
// last line without a line break is read as if it had one.
func TestBlockScalarsReadAsYAMLAndRoundTrip(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"priority:|+\n 0\n", "0\n"}, // the fuzz run's file
		{"priority: |+\n  0\n", "0\n"},
		{"message: |\n  a\n  b\n\n  c\n", "a\nb\n\nc\n"},
		{"message: |\n  a\n  b\n\n  c\n\n", "a\nb\n\nc\n"},
		{"message: |\n  a\n  b\n\n  c\n\ntitle: x\n", "a\nb\n\nc\n"},
		{"message: |-\n  a\n  b\n\n  c\n", "a\nb\n\nc"},
		{"message: |-\n  a\n  b\n\n  c\n\n\n", "a\nb\n\nc"},
		{"message: |-\n  a\n  b\n\n  c\ntitle: x\n", "a\nb\n\nc"},
		{"message: |+\n  a\n  b\n\n  c\n", "a\nb\n\nc\n"},
		{"message: |+\n  a\n  b\n\n  c\n\n", "a\nb\n\nc\n\n"},
		{"message: |+\n  a\n  b\n\n  c\n\n\n", "a\nb\n\nc\n\n\n"},
		{"message: |+\n  a\n  b\n\n  c\ntitle: x\n", "a\nb\n\nc\n"},
		{"message: |+\n  a\n  b\n\n  c\n\ntitle: x\n", "a\nb\n\nc\n\n"},
		{"message: |2+\n   a\n\n", " a\n\n"},
	} {
		f, err := ParseFile(c.src)
		if err != nil {
			t.Errorf("%q: %v", c.src, err)
			continue
		}
		got := f.Message
		if strings.HasPrefix(c.src, "priority:") {
			got = f.Priority
		}
		if got == nil || *got != c.want {
			t.Errorf("%q reads %q, want %q", c.src, deref(got), c.want)
			continue
		}
		out := FormatFile(f)
		again, err := ParseFile(out)
		if err != nil {
			t.Errorf("%q: FormatFile wrote %q, which does not parse: %v", c.src, out, err)
			continue
		}
		back := again.Message
		if f.Priority != nil {
			back = again.Priority
		}
		if deref(back) != c.want || FormatFile(again) != out {
			t.Errorf("%q: FormatFile wrote %q, which reads %q, want %q", c.src, out, deref(back), c.want)
		}
	}
	for _, h := range []string{">", ">-", ">+"} {
		if _, err := ParseFile("message: " + h + "\n  a\n  b\n"); err == nil || !strings.Contains(err.Error(), `unsupported YAML ">"`) {
			t.Errorf("message: %s: %v, want it refused", h, err)
		}
	}
}

// A file whose last line has no line break reads as the same file with one
// (yaml.go, parseYAML). ntfy v2.38.2 loads such a file too; gopkg.in/yaml.v2
// reads the | and |+ blocks below with no final line break ("a\nb"), and
// both trim what a template renders, so the message is the same. The golden
// run publishes with one on both servers (test/compat,
// TestTemplateFileWithoutFinalLineBreak).
func TestLastLineWithoutLineBreak(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"message: |\n  a\n  b", "a\nb\n"},  // yaml.v2: "a\nb"
		{"message: |+\n  a\n  b", "a\nb\n"}, // yaml.v2: "a\nb"
		{"message: |-\n  a\n  b", "a\nb"},
		{"title: x\nmessage: |\n  a\n  b", "a\nb\n"},
		{"message: a b", "a b"},
		{"message: 'a b'", "a b"},
		{`message: "a b"`, "a b"},
	} {
		f, err := ParseFile(c.src)
		if err != nil {
			t.Errorf("%q: %v", c.src, err)
			continue
		}
		with, err := ParseFile(c.src + "\n")
		if err != nil {
			t.Fatalf("%q with a line break: %v", c.src, err)
		}
		if deref(f.Message) != c.want || deref(with.Message) != c.want || FormatFile(f) != FormatFile(with) {
			t.Errorf("%q reads %q, with a line break %q, want %q for both", c.src, deref(f.Message), deref(with.Message), c.want)
		}
	}
}

// key:value with no space after the colon loads, read as key: value. YAML
// needs the space: without it the line is text, not a key, and ntfy
// v2.38.2 (gopkg.in/yaml.v2) refuses the file (400 40048). Skirl stays
// lenient on purpose (docs/ntfy-compat.md, Message templates; the golden
// run's TestTemplateFileKeyValueWithoutSpace).
func TestKeyValueWithoutSpace(t *testing.T) {
	const without = "title:'{{ .alert }}'\nmessage:|\n  load high\n  on {{ .host }}\npriority:4\ntags:warning,cpu\n" +
		"click:https://grafana.example.com/d/1?a=b:c\nevent:'{{ .kind }}'\nevents:\n  - {id:firing, label:\"Firing\", default:false}\n" +
		"actions:\n  - label:Open\n    url:'{{ .u }}'\n"
	const with = "title: '{{ .alert }}'\nmessage: |\n  load high\n  on {{ .host }}\npriority: 4\ntags: warning,cpu\n" +
		"click: https://grafana.example.com/d/1?a=b:c\nevent: '{{ .kind }}'\nevents:\n  - {id: firing, label: \"Firing\", default: false}\n" +
		"actions:\n  - label: Open\n    url: '{{ .u }}'\n"
	f, err := ParseFile(without)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		part string
		got  *string
		want string
	}{
		{"title", f.Title, "{{ .alert }}"},
		{"message", f.Message, "load high\non {{ .host }}\n"},
		{"priority", f.Priority, "4"},
		{"tags", f.Tags, "warning,cpu"},
		{"click", f.Click, "https://grafana.example.com/d/1?a=b:c"}, // the first colon ends the key
		{"event", f.Event, "{{ .kind }}"},
	} {
		if deref(c.got) != c.want {
			t.Errorf("%s reads %q, want %q", c.part, deref(c.got), c.want)
		}
	}
	if !slices.Equal(f.Events, []EventKind{{"firing", "Firing", false}}) || !slices.Equal(f.Actions, []Action{{"Open", "{{ .u }}"}}) {
		t.Errorf("events %v, actions %v", f.Events, f.Actions)
	}
	// The same file as with the spaces YAML needs.
	g, err := ParseFile(with)
	if err != nil {
		t.Fatal(err)
	}
	if FormatFile(f) != FormatFile(g) {
		t.Errorf("without the spaces:\n%s\nwith them:\n%s", FormatFile(f), FormatFile(g))
	}
}

func deref(s *string) string {
	if s == nil {
		return "<none>"
	}
	return *s
}

// SEC1 XSS5: a part holding what a terminal would act on (a restored
// backup's template, say) is written with Go's escapes, so skirl template
// show prints no control character, and it still reads back the same.
func TestFormatFileEscapesControlCharacters(t *testing.T) {
	s := func(v string) *string { return &v }
	hostile := "\x1b]52;c;ZWNobyBoaQ==\x07\u009b2J \u202egnp.exe\x7f"
	f := &File{Title: s(hostile), Message: s("line one\n" + hostile + "\n\tindented by a tab\n"), Tags: s("\xff"), Event: s("{{ .e }}"),
		Events:  []EventKind{{"push", "Push \u2066" + hostile, true}},
		Actions: []Action{{hostile, "https://example.com/" + hostile}}}
	out := FormatFile(f)
	for i, r := range out {
		if r != '\n' && r != '\t' && (textsafe.Control(r) || r == utf8.RuneError) {
			t.Fatalf("FormatFile wrote %U at %d:\n%q", r, i, out)
		}
	}
	got, err := ParseFile(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if *got.Title != *f.Title || *got.Message != *f.Message || *got.Tags != *f.Tags || got.Events[0] != f.Events[0] || got.Actions[0] != f.Actions[0] {
		t.Fatalf("round trip\n%s\n%+v", out, got)
	}
	// Tabs and newlines alone keep the readable block form.
	if plain := FormatFile(&File{Message: s("a\n\tb\n")}); plain != "message: |\n  a\n  \tb\n" {
		t.Errorf("a block with a tab: %q", plain)
	}
}
