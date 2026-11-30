// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"embed"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// The built-in templates are Skirl's own (docs/specs/M6c.md, section 3),
// not ntfy's: builtin/*.yml, embedded.
//
//go:embed builtin/*.yml
var builtinFS embed.FS

// aliases answer to a built-in by another name: always to that template,
// a server's copy of it included (docs/specs/T3.md, D10).
var aliases = map[string]string{"forgejo": "gitea", "auto": "generic"}

// Canonical is the template a name means: an alias's, else the name's own.
func Canonical(name string) string {
	if a, ok := aliases[name]; ok {
		return a
	}
	return name
}

// Adopt gives a template what goes with its name beyond its parts: generic
// takes a body that is not JSON (its text is the message), and a built-in
// shortens a title or message over the limit instead of refusing it. A
// server's copy of a built-in, under its name, keeps both.
func Adopt(name string, f *File) {
	name = Canonical(name)
	f.AnyBody = name == "generic"
	all, _ := builtins()
	_, f.Fit = all[name]
}

var builtins = sync.OnceValues(func() (map[string]builtin, error) {
	entries, err := builtinFS.ReadDir("builtin")
	if err != nil {
		return nil, err
	}
	out := map[string]builtin{}
	for _, e := range entries {
		src, err := builtinFS.ReadFile("builtin/" + e.Name())
		if err != nil {
			return nil, err
		}
		f, err := ParseFile(string(src))
		if err != nil {
			return nil, fmt.Errorf("built-in %s: %w", e.Name(), err)
		}
		name := strings.TrimSuffix(e.Name(), ".yml")
		f.AnyBody, f.Fit = name == "generic", true // as Adopt
		out[name] = builtin{file: f, source: string(src)}
	}
	return out, nil
})

type builtin struct {
	file   *File
	source string
}

// Builtin returns a built-in template by name (or alias), with its source.
func Builtin(name string) (*File, string, bool) {
	all, err := builtins()
	if err != nil {
		panic(err) // the embedded files are checked by the tests
	}
	b, ok := all[Canonical(name)]
	return b.file, b.source, ok
}

// BuiltinNames lists the built-ins (not their aliases), sorted.
func BuiltinNames() []string {
	all, _ := builtins()
	out := make([]string, 0, len(all))
	for n := range all {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Aliases lists the other names a built-in answers to.
func Aliases(name string) []string {
	var out []string
	for a, n := range aliases {
		if n == name {
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out
}

// namePattern is a name a publish may ask for, as ntfy allows (?template=):
// anything else is "not found".
var namePattern = regexp.MustCompile(`^[-_A-Za-z0-9]+$`)

// customName is a name a custom template may have.
var customName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// IsInline reports a template parameter that means inline: any value ntfy
// reads as a boolean ("yes", "1", "true", and also "no", "0", "false").
func IsInline(v string) bool {
	switch v {
	case "1", "yes", "true", "0", "no", "false":
		return true
	}
	return false
}

// reservedNames cannot be a custom template's: "new" is the address of
// Admin → Templates' page for a new one (/admin/templates/new).
var reservedNames = map[string]bool{"new": true}

// ValidName checks a custom template's name.
func ValidName(name string) error {
	if IsInline(name) {
		return fmt.Errorf("%q means an inline template; pick another name", name)
	}
	if reservedNames[name] {
		return fmt.Errorf("%q is taken by the page for a new template; pick another name", name)
	}
	if b, ok := aliases[name]; ok {
		return fmt.Errorf("%q is another name for the built-in %s; pick another name, or %s to replace it", name, b, b)
	}
	if !customName.MatchString(name) {
		return fmt.Errorf("a name is a-z, 0-9, _ and -, starting with a letter or digit, at most 64")
	}
	return nil
}

// Requestable reports a name a publish may ask for (others are not found).
func Requestable(name string) bool { return namePattern.MatchString(name) }
