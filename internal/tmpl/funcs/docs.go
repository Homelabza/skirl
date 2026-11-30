// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import "sort"

// Doc describes one template function for the reference page,
// docs/help/template-functions.md, which is made from Docs (go run
// ./scripts/helpfuncs) so that it cannot drift from the code: a test fails
// when a function has no entry, an entry names no function, an example
// does not render, or the page differs from what Docs makes.
type Doc struct {
	// Group is the section of the page it is listed in (Groups).
	Group string
	// What it does, in one plain sentence.
	What string
	// Example is a template using it; the page shows what it renders to,
	// against the example message (docs/help/template-functions.md).
	Example string
	// Varies: the result changes from run to run (the clock, chance), so
	// the page shows the example without its result.
	Varies bool
}

// Docs are every function's entry, by name: docs_text.go and docs_data.go.
var Docs = merge(docsText, docsData)

func merge(parts ...map[string]Doc) map[string]Doc {
	out := map[string]Doc{}
	for _, p := range parts {
		for k, v := range p {
			out[k] = v
		}
	}
	return out
}

// Groups are the sections of the reference, in order.
var Groups = []string{
	"Text",
	"Numbers",
	"Lists",
	"Dictionaries",
	"Dates and times",
	"Defaults and conditions",
	"Comparisons and logic",
	"Regular expressions",
	"JSON and encoding",
	"Types",
	"Paths",
	"Printing",
	"Errors",
	"Saved templates only",
}

// Builtins are the functions of Go's text/template that a template may use
// besides Map (internal/tmpl refuses call, html, js and urlquery; print,
// printf, println and slice are Map's own).
var Builtins = []string{"and", "or", "not", "len", "index", "eq", "ne", "lt", "le", "gt", "ge"}

// SavedOnly are the functions only a saved template (Admin → Templates)
// has, not one given in a publish (internal/tmpl: header, skip, event, auto, shorten).
var SavedOnly = []string{"header", "skip", "event", "auto", "shorten"}

// Names are every function a template may call, sorted.
func Names() []string {
	m := Map(nil)
	out := make([]string, 0, len(m)+len(Builtins)+len(SavedOnly))
	for name := range m {
		out = append(out, name)
	}
	out = append(out, Builtins...)
	out = append(out, SavedOnly...)
	sort.Strings(out)
	return out
}
