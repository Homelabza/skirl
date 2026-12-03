// SPDX-License-Identifier: AGPL-3.0-only

// Command vendortemplate writes internal/tmpl/gotext: Go's text/template
// (and internal/fmtsort, which it needs) copied from the running
// toolchain's GOROOT, with three changes for templates written by anyone
// who may publish (docs/specs/M6c.md, section 1):
//
//   - ExecuteContext: a render stops when its context is done. Go's
//     text/template cannot be interrupted (golang/go#31107 was declined), so
//     a {{range}} that writes nothing can run for as long as it likes. The
//     flag is checked at every node walked and before every function call.
//   - PrintCheck: a hook that vets every value before an action prints it
//     (fmt has no cycle detection and expands shared values).
//   - ResultCheck: a hook that sees every function's result, so a render
//     can be held to an allocation budget.
//   - A {{range}} over a dict sorts its keys with fmtsort.SortCheck, which
//     checks the deadline as it sorts.
//   - Integers on a 32-bit build (linux/arm/v7): index refuses an index
//     beyond the list however many bits it has (Go's check looked at the low
//     32, so index 4294967297 was index 1), and a number written in the
//     template for an int argument is held to int's range instead of keeping
//     its low bits, as Skirl's own functions hold theirs (funcs.toInt). A
//     number written in the template that is an int on 64 bits but not on 32
//     (Go refused it there, "overflows int") is a WideInt, which Skirl's
//     functions treat as that int, so a template renders as it does on 64
//     bits.
//
// The same approach as ntfy v2.38.2's template/gotext (which has the first
// two); the changes here are written for Skirl. Each is an exact text
// replacement that must match once, so a Go release that moves the code
// fails here rather than producing a half-patched copy: every file is made
// in memory first, and nothing is written unless all of them were.
//
// The toolchain running must be the one go.mod names (its toolchain line,
// else its go line). With -check nothing is written: it fails when
// internal/tmpl/gotext differs from what it would write (CI runs this).
//
//	go run ./scripts/vendortemplate          (or: make vendor-template)
//	go run ./scripts/vendortemplate -check   (or: make vendor-template-check)
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

const out = "internal/tmpl/gotext"

type change struct{ old, new string }

// changes per file, applied in order.
var changes = map[string][]change{
	"exec.go": {
		{"import (\n\t\"errors\"\n", "import (\n\t\"context\"\n\t\"errors\"\n"},
		{"\t\"strings\"\n\t\"text/template/parse\"\n", "\t\"strings\"\n\t\"sync/atomic\"\n\t\"text/template/parse\"\n"},
		{"\tdepth int        // the height of the stack of executing templates.\n}",
			"\tdepth int        // the height of the stack of executing templates.\n" +
				"\tctx   context.Context // skirl: the render's context\n" +
				"\tstop  *atomic.Bool    // skirl: set when ctx is done; nil if it cannot be\n}"},
		{"\t\tcase writeError:\n\t\t\t*errp = err.Err // Strip the wrapper.\n",
			"\t\tcase writeError:\n\t\t\t*errp = err.Err // Strip the wrapper.\n" +
				"\t\tcase stopError:\n\t\t\t*errp = err.Err // skirl: the context's error, as is.\n"},
		{"func (t *Template) Execute(wr io.Writer, data any) error {\n\treturn t.execute(wr, data)\n}\n\nfunc (t *Template) execute(wr io.Writer, data any) (err error) {",
			"func (t *Template) Execute(wr io.Writer, data any) error {\n\treturn t.execute(context.Background(), wr, data)\n}\n\n" +
				"// ExecuteContext is like Execute, but stops and returns ctx.Err() once ctx\n" +
				"// is done: it is checked at every node and before every function call, so\n" +
				"// no template shape outlives it by more than one call. (skirl)\n" +
				"func (t *Template) ExecuteContext(ctx context.Context, wr io.Writer, data any) error {\n" +
				"\tif err := ctx.Err(); err != nil {\n\t\treturn err\n\t}\n\treturn t.execute(ctx, wr, data)\n}\n\n" +
				"func (t *Template) execute(ctx context.Context, wr io.Writer, data any) (err error) {"},
		{"\tstate := &state{\n\t\ttmpl: t,\n\t\twr:   wr,\n\t\tvars: []variable{{\"$\", value}},\n\t}\n",
			"\tstate := &state{\n\t\ttmpl: t,\n\t\twr:   wr,\n\t\tvars: []variable{{\"$\", value}},\n\t\tctx:  ctx,\n\t}\n" +
				"\tif ctx.Done() != nil { // skirl: one watcher flips a flag that walk and evalCall read\n" +
				"\t\tstate.stop = new(atomic.Bool)\n" +
				"\t\tdefer context.AfterFunc(ctx, func() { state.stop.Store(true) })()\n\t}\n"},
		{"func (s *state) walk(dot reflect.Value, node parse.Node) {\n\ts.at(node)\n",
			"func (s *state) walk(dot reflect.Value, node parse.Node) {\n\ts.at(node)\n\ts.checkStop()\n"},
		{"\tv, err := safeCall(fun, argv)\n\t// If we have an error that is not nil, stop execution and return that\n\t// error to the caller.\n\tif err != nil {\n\t\ts.at(node)\n\t\ts.errorf(\"error calling %s: %w\", name, err)\n\t}\n\treturn unwrap(v)\n",
			"\ts.checkStop()\n\tv, err := safeCall(fun, argv)\n\t// If we have an error that is not nil, stop execution and return that\n\t// error to the caller.\n\tif err != nil {\n\t\ts.at(node)\n\t\ts.errorf(\"error calling %s: %w\", name, err)\n\t}\n" +
				"\tif check := s.tmpl.option.resultCheck; check != nil { // skirl\n" +
				"\t\tif err := check(name, argv, v); err != nil {\n\t\t\ts.at(node)\n\t\t\ts.errorf(\"error calling %s: %w\", name, err)\n\t\t}\n\t}\n" +
				"\treturn unwrap(v)\n"},
		{"\tiface, ok := printableValue(v)\n\tif !ok {\n\t\ts.errorf(\"can't print %s of type %s\", n, v.Type())\n\t}\n",
			"\tiface, ok := printableValue(v)\n\tif !ok {\n\t\ts.errorf(\"can't print %s of type %s\", n, v.Type())\n\t}\n" +
				"\tif check := s.tmpl.option.printCheck; check != nil { // skirl\n" +
				"\t\tif err := check(iface); err != nil {\n\t\t\ts.errorf(\"can't print %s: %w\", n, err)\n\t\t}\n\t}\n"},
		{"\t\tom := fmtsort.Sort(val)\n",
			"\t\tom := fmtsort.SortCheck(val, s.checkStop) // skirl: a long sort stops at the deadline too\n"},
		{"\t\tvalue := reflect.New(typ).Elem()\n\t\tvalue.SetInt(n.Int64)\n",
			"\t\tvalue := reflect.New(typ).Elem()\n\t\tvalue.SetInt(fitInt(typ, n.Int64)) // skirl: held to typ's range, not its low bits\n"},
		{"\t\tn := int(constant.Int64)\n\t\tif int64(n) != constant.Int64 {\n\t\t\ts.errorf(\"%s overflows int\", constant.Text)\n\t\t}\n",
			"\t\tn := int(constant.Int64)\n\t\tif int64(n) != constant.Int64 { // skirl: only where int is 32 bits\n" +
				"\t\t\treturn reflect.ValueOf(WideInt(constant.Int64))\n\t\t}\n"},
		{"func (s *state) printValue(n parse.Node, v reflect.Value) {\n\ts.at(n)\n",
			"func (s *state) printValue(n parse.Node, v reflect.Value) {\n\ts.at(n)\n" +
				"\tif s.tmpl.option.emptyMissing && missingOrNil(v) { // skirl\n\t\treturn\n\t}\n"},
		{"\tif !receiver.IsValid() {\n\t\tif s.tmpl.option.missingKey == mapError { // Treat invalid value as missing map key.\n",
			"\tif !receiver.IsValid() {\n" +
				"\t\tif s.tmpl.option.emptyMissing { // skirl: reaching into a missing value is an error\n" +
				"\t\t\ts.errorf(\"can't read %q of a missing value; use dig for optional fields\", fieldName)\n\t\t}\n" +
				"\t\tif s.tmpl.option.missingKey == mapError { // Treat invalid value as missing map key.\n"},
		{"// ExecuteTemplate applies the template associated with t that has the given name",
			"// stopError carries the context's error out of a stopped render; errRecover\n" +
				"// returns it unwrapped. (skirl)\n" +
				"type stopError struct {\n\tErr error\n}\n\n" +
				"// checkStop ends the render once its context is done. (skirl)\n" +
				"func (s *state) checkStop() {\n\tif s.stop != nil && s.stop.Load() {\n\t\tpanic(stopError{s.ctx.Err()})\n\t}\n}\n\n" +
				"// missingOrNil reports a missing value, or a nil one behind interfaces and\n" +
				"// pointers. (skirl)\n" +
				"func missingOrNil(v reflect.Value) bool {\n" +
				"\tfor v.IsValid() && (v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer) {\n" +
				"\t\tif v.IsNil() {\n\t\t\treturn true\n\t\t}\n\t\tv = v.Elem()\n\t}\n\treturn !v.IsValid()\n}\n\n" +
				"// fitInt is x held to the range of typ, a signed integer type: on a\n" +
				"// 32-bit build a number written for an int argument that does not fit is\n" +
				"// int's nearest end, not its low 32 bits. (skirl)\n" +
				"func fitInt(typ reflect.Type, x int64) int64 {\n" +
				"\tif typ.Bits() == 64 {\n\t\treturn x\n\t}\n" +
				"\thi := int64(1)<<(typ.Bits()-1) - 1\n" +
				"\treturn min(max(x, -hi-1), hi)\n}\n\n" +
				"// WideInt is a whole number written in a template where any value is\n" +
				"// taken, or as a value of its own, that is an int on a 64-bit build but\n" +
				"// beyond a 32-bit build's int (linux/arm/v7), which Go refused (\"overflows\n" +
				"// int\"). Skirl's functions treat it as that int: they read its value as a\n" +
				"// number, and one that tells an int from an int64 by its type (date,\n" +
				"// durationRound, typeOf, has) takes it for an int. A 64-bit build never\n" +
				"// makes one. (skirl)\n" +
				"type WideInt int64\n\n" +
				"// ExecuteTemplate applies the template associated with t that has the given name"},
	},
	"funcs.go": {
		{"func builtins() FuncMap {\n",
			"// Eq is the builtin eq, for a function map that wraps it: it compares its\n" +
				"// first argument with each of the others in turn, and one call with\n" +
				"// thousands of long texts takes longer than a render may. (skirl)\n" +
				"func Eq(arg1 reflect.Value, arg2 ...reflect.Value) (bool, error) {\n\treturn eq(arg1, arg2...)\n}\n\n" +
				"func builtins() FuncMap {\n"},
		{"\tif x < 0 || int(x) < 0 || int(x) > cap {\n",
			"\tif x < 0 || x > int64(cap) { // skirl: every bit of x, not int(x)'s low 32 on a 32-bit build\n"},
	},
	"option.go": {
		{"type option struct {\n\tmissingKey missingKeyAction\n}",
			"type option struct {\n\tmissingKey  missingKeyAction\n" +
				"\temptyMissing bool                                // skirl: a missing or nil value prints as nothing; reaching into one is an error\n" +
				"\tprintCheck  func(any) error                       // skirl: vets a value before an action prints it\n" +
				"\tresultCheck func(name string, args []reflect.Value, v reflect.Value) error // skirl: sees each call's arguments and result\n}\n\n" +
				"// PrintCheck sets a function called with every value before an action\n" +
				"// prints it; an error stops the render. (skirl)\n" +
				"func (t *Template) PrintCheck(check func(any) error) *Template {\n\tt.init()\n\tt.option.printCheck = check\n\treturn t\n}\n\n" +
				"// EmptyMissing makes an action print nothing for a missing or nil value,\n" +
				"// instead of <no value> or <nil>. (skirl)\n" +
				"func (t *Template) EmptyMissing() *Template {\n\tt.init()\n\tt.option.emptyMissing = true\n\treturn t\n}\n\n" +
				"// ResultCheck sets a function called with every function call's\n" +
				"// arguments and result; an error stops the render. (skirl)\n" +
				"func (t *Template) ResultCheck(check func(name string, args []reflect.Value, v reflect.Value) error) *Template {\n\tt.init()\n\tt.option.resultCheck = check\n\treturn t\n}"},
		{"import \"strings\"\n", "import (\n\t\"reflect\"\n\t\"strings\"\n)\n"},
	},
}

// fmtsortChanges: SortCheck, the sort a {{range}} over a dict uses, which
// calls check as it goes so that the deadline stops a long one (a dict of
// 60,000 keys takes some 50 ms to sort).
var fmtsortChanges = map[string][]change{
	"sort.go": {
		{"func Sort(mapValue reflect.Value) SortedMap {\n\tif mapValue.Type().Kind() != reflect.Map {\n",
			"func Sort(mapValue reflect.Value) SortedMap {\n\treturn SortCheck(mapValue, nil)\n}\n\n" +
				"// SortCheck is Sort that calls check (if not nil) every so often as it\n" +
				"// goes, which may panic to stop it. (skirl)\n" +
				"func SortCheck(mapValue reflect.Value, check func()) SortedMap {\n" +
				"\tsteps := 0\n\ttick := func() {\n\t\tif steps++; check != nil && steps&1023 == 0 {\n\t\t\tcheck()\n\t\t}\n\t}\n" +
				"\tif mapValue.Type().Kind() != reflect.Map {\n"},
		{"\tfor iter.Next() {\n\t\tsorted = append(sorted, KeyValue{iter.Key(), iter.Value()})\n\t}\n\tslices.SortStableFunc(sorted, func(a, b KeyValue) int {\n\t\treturn compare(a.Key, b.Key)\n",
			"\tfor iter.Next() {\n\t\ttick()\n\t\tsorted = append(sorted, KeyValue{iter.Key(), iter.Value()})\n\t}\n\tslices.SortStableFunc(sorted, func(a, b KeyValue) int {\n\t\ttick()\n\t\treturn compare(a.Key, b.Key)\n"},
	},
}

func main() {
	check := flag.Bool("check", false, "write nothing; fail if "+out+" differs from what would be written")
	flag.Parse()
	log.SetFlags(0)
	root := goroot()
	version := runtime.Version()
	if want := goModToolchain(); version != want {
		log.Fatalf("vendortemplate: running %s, but go.mod names %s; run it with that toolchain", version, want)
	}
	files := list("text/template")
	for f := range changes {
		if !slices.Contains(files, f) {
			log.Fatalf("vendortemplate: %s is no longer part of text/template in %s; the changes need rewriting", f, version)
		}
	}
	// Everything in memory first: a change that no longer applies stops it
	// before anything is written.
	gen := map[string][]byte{}
	for _, f := range files {
		gen[filepath.Join(out, f)] = render(filepath.Join(root, "src", "text", "template", f), "gotext", version, changes[f])
	}
	fmtsortFiles := list("internal/fmtsort")
	for f := range fmtsortChanges {
		if !slices.Contains(fmtsortFiles, f) {
			log.Fatalf("vendortemplate: %s is no longer part of internal/fmtsort in %s; the changes need rewriting", f, version)
		}
	}
	for _, f := range fmtsortFiles {
		gen[filepath.Join(out, "fmtsort", f)] = render(filepath.Join(root, "src", "internal", "fmtsort", f), "fmtsort", version, fmtsortChanges[f])
	}
	// Go's licence, from GOROOT (or beside it, where a package manager put it).
	license, err := os.ReadFile(filepath.Join(root, "LICENSE")) //nolint:gosec // G304: the toolchain's own file
	if err != nil {
		license, err = os.ReadFile(filepath.Join(root, "..", "LICENSE")) //nolint:gosec // G304: as above
	}
	if err != nil || !bytes.Contains(license, []byte("The Go Authors")) {
		log.Fatalf("vendortemplate: Go's LICENSE not found next to GOROOT %s", root)
	}
	gen[filepath.Join(out, "LICENSE")] = license

	stale := existing()
	for p := range gen {
		delete(stale, p)
	}
	if *check {
		var diff []string
		for p, b := range gen {
			if have, err := os.ReadFile(p); err != nil || !bytes.Equal(have, b) { //nolint:gosec // G304: a fixed path in this repo
				diff = append(diff, p)
			}
		}
		for p := range stale {
			diff = append(diff, p+" (not made by "+version+")")
		}
		if len(diff) > 0 {
			slices.Sort(diff)
			log.Fatalf("vendortemplate: %s does not match %s's text/template with Skirl's changes:\n  %s\nRun make vendor-template and commit the result.", out, version, strings.Join(diff, "\n  "))
		}
		fmt.Printf("%s matches %s\n", out, version)
		return
	}
	if err := os.MkdirAll(filepath.Join(out, "fmtsort"), 0o750); err != nil {
		log.Fatal(err)
	}
	for p, b := range gen {
		if err := os.WriteFile(p, b, 0o600); err != nil {
			log.Fatal(err)
		}
	}
	for p := range stale {
		if err := os.Remove(p); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("%s: text/template and internal/fmtsort from %s\n", out, version)
}

// goModToolchain is the Go release go.mod names: its toolchain line, else its
// go line.
func goModToolchain() string {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		log.Fatalf("vendortemplate: run it from the repository root: %v", err)
	}
	if m := regexp.MustCompile(`(?m)^toolchain\s+(go\S+)\s*$`).FindSubmatch(b); m != nil {
		return string(m[1])
	}
	if m := regexp.MustCompile(`(?m)^go\s+(\S+)\s*$`).FindSubmatch(b); m != nil {
		return "go" + string(m[1])
	}
	log.Fatal("vendortemplate: go.mod has no go line")
	return ""
}

// existing is the files now in out, so ones a new Go no longer has go too.
func existing() map[string]bool {
	have := map[string]bool{}
	for _, dir := range []string{out, filepath.Join(out, "fmtsort")} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && (strings.HasSuffix(e.Name(), ".go") || e.Name() == "LICENSE") {
				have[filepath.Join(dir, e.Name())] = true
			}
		}
	}
	return have
}

func goroot() string {
	b, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		log.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// list is a standard package's non-test Go files.
func list(pkg string) []string {
	b, err := exec.Command("go", "list", "-f", `{{join .GoFiles " "}}`, pkg).Output() //nolint:gosec // G204: fixed package names
	if err != nil {
		log.Fatal(err)
	}
	return strings.Fields(string(b))
}

// render is one file of the copy, with its changes applied and formatted.
func render(from, pkg, version string, cs []change) []byte {
	src, err := os.ReadFile(from) //nolint:gosec // G304: files of the toolchain's GOROOT
	if err != nil {
		log.Fatal(err)
	}
	s := string(src)
	s = strings.Replace(s, "\npackage template\n", "\npackage "+pkg+"\n", 1)
	s = strings.Replace(s, "\npackage fmtsort\n", "\npackage "+pkg+"\n", 1)
	s = strings.ReplaceAll(s, "\t\"internal/fmtsort\"\n", "")
	if strings.Contains(string(src), "\"internal/fmtsort\"") {
		s = strings.Replace(s, "\t\"text/template/parse\"\n)", "\t\"text/template/parse\"\n\n\t\"github.com/homelabza/skirl/internal/tmpl/gotext/fmtsort\"\n)", 1)
	}
	for _, c := range cs {
		if n := strings.Count(s, c.old); n != 1 {
			log.Fatalf("vendortemplate: nothing written: in %s's %s a change matches %d times, want 1 (rewrite it for this Go):\n%s", version, from, n, c.old)
		}
		s = strings.Replace(s, c.old, c.new, 1)
	}
	var b bytes.Buffer
	b.WriteString("// SPDX-License-Identifier: BSD-3-Clause\n\n")
	fmt.Fprintf(&b, "// Code generated by scripts/vendortemplate from %s's %s; DO NOT EDIT.\n\n", version, strings.TrimPrefix(filepath.Dir(from), filepath.Dir(filepath.Dir(filepath.Dir(from)))+"/"))
	b.WriteString(s)
	src, err = format.Source(b.Bytes())
	if err != nil {
		log.Fatalf("vendortemplate: nothing written: %s: %v", from, err)
	}
	return src
}
