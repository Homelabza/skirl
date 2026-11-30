// SPDX-License-Identifier: AGPL-3.0-only

// Package funcref makes the template function reference,
// docs/help/template-functions.md, from funcs.Docs (docs/specs/T1a.md,
// section 7): every function with what it does, one example and what the
// example renders to, run through the real engine. go run
// ./scripts/helpfuncs writes the page; a test fails when it is out of date.
package funcref

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/homelabza/skirl/internal/tmpl"
	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// Page is the reference's path in the repository.
const Page = "docs/help/template-functions.md"

// ExampleBody is the message the examples render against.
const ExampleBody = `{
  "title": "Disk almost full",
  "status": "firing",
  "host": {"name": "pve-01", "disk": {"used": 0.93, "free_gb": 41}},
  "tags": ["storage", "pve"],
  "count": 3,
  "started": "2026-11-26T03:12:00Z",
  "url": "https://grafana.example.com/d/disks"
}`

// Problems lists what is wrong with funcs.Docs: a function without an
// entry, an entry without a function, an unknown group, an empty line.
func Problems() []string {
	var out []string
	names := funcs.Names()
	for _, n := range names {
		if _, ok := funcs.Docs[n]; !ok {
			out = append(out, fmt.Sprintf("%s: no entry in funcs.Docs", n))
		}
	}
	for n, d := range funcs.Docs {
		if !slices.Contains(names, n) {
			out = append(out, fmt.Sprintf("%s: an entry in funcs.Docs, but no such function", n))
		}
		if !slices.Contains(funcs.Groups, d.Group) {
			out = append(out, fmt.Sprintf("%s: group %q is not in funcs.Groups", n, d.Group))
		}
		if strings.TrimSpace(d.What) == "" || strings.TrimSpace(d.Example) == "" {
			out = append(out, fmt.Sprintf("%s: What and Example must not be empty", n))
		}
		if !strings.Contains(d.Example, n) {
			out = append(out, fmt.Sprintf("%s: the example does not use it", n))
		}
	}
	slices.Sort(out)
	return out
}

// render is what an example renders to against ExampleBody: as a saved
// template's message for a function only those have, else inline.
func render(e *tmpl.Engine, example string, saved bool) (string, error) {
	r, err := e.Begin(context.Background(), []byte(ExampleBody), http.Header{})
	if err != nil {
		return "", err
	}
	defer r.Close()
	if saved {
		out, err := r.File("example", &tmpl.File{Message: &example}, nil, "")
		if err != nil {
			return "", err
		}
		return out.Message, nil
	}
	return r.Inline("example", example)
}

// Markdown is the reference page. It fails if an example does not render.
func Markdown() (string, error) {
	if p := Problems(); len(p) > 0 {
		return "", fmt.Errorf("funcs.Docs: %s", strings.Join(p, "; "))
	}
	e := tmpl.New(tmpl.Funcs{Map: funcs.Map, Printable: funcs.Printable})
	var b strings.Builder
	b.WriteString(`<!-- Made by go run ./scripts/helpfuncs from internal/tmpl/funcs/docs*.go. Do not edit. -->

# Template functions

Every function a template can use, with one example each. This page is made from Skirl's own code, so it lists exactly what this version has. How templates work, built up from a real message: [Templates](templates.md). Every function stops when a message's time is up, and what each makes counts against the message's memory: [Limits](templates.md#limits).

Each example is run against this message, and the arrow shows what it gives:

` + "```json\n" + ExampleBody + "\n```\n")
	names := funcs.Names()
	for _, g := range funcs.Groups {
		var in []string
		for _, n := range names {
			if funcs.Docs[n].Group == g {
				in = append(in, n)
			}
		}
		if len(in) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n", g)
		for _, n := range in {
			d := funcs.Docs[n]
			fmt.Fprintf(&b, "\n### %s\n\n%s\n\n", n, strings.TrimSpace(d.What))
			b.WriteString(code(d.Example))
			if d.Varies {
				b.WriteString("\n")
				continue
			}
			out, err := render(e, d.Example, slices.Contains(funcs.SavedOnly, n))
			if err != nil {
				return "", fmt.Errorf("%s: the example %q does not render: %w", n, d.Example, err)
			}
			b.WriteString(" → " + code(out) + "\n")
		}
	}
	return b.String(), nil
}

// code is s as inline code, or "(nothing)" when it is empty.
func code(s string) string {
	if s == "" {
		return "(nothing)"
	}
	s = strings.ReplaceAll(s, "\n", "⏎")
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") || strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") {
		return fence + " " + s + " " + fence
	}
	return fence + s + fence
}
