// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// testFuncs is a small stand-in for the function library.
func testFuncs() Funcs {
	return Funcs{
		Map: func(*funcs.Meter) map[string]any {
			return map[string]any{
				"upper":  strings.ToUpper,
				"repeat": func(n int, s string) string { return strings.Repeat(s, min(n, 100_000/max(len(s), 1))) },
			}
		},
		Printable: func(*funcs.Meter, ...any) error { return nil },
	}
}

func begin(t *testing.T, e *Engine, body string) *Render {
	t.Helper()
	r, err := e.Begin(context.Background(), []byte(body), http.Header{"X-Github-Event": {"push"}, "Authorization": {"Bearer s3cret"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

func code(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return 0
}

func TestInlineLikeNtfy(t *testing.T) {
	r := begin(t, New(testFuncs()), `{"a": {"b": "x"}, "n": 3}`)
	for _, c := range []struct{ src, want string }{
		{"{{ .a.b | upper }}", "X"},
		{"  {{ .a.b }}  \n", "x"},                // trimmed
		{`one\n{{ .a.b }}`, "one\nx"},            // a "\n" outside actions is a newline
		{"{{ .missing }}", "<no value>"},         // as ntfy
		{"{{ range 3 }}{{ . }}{{ end }}", "012"}, // range over an integer
		{"{{ .missing.deeper }}", "<no value>"},  // as ntfy: no error
		{"", ""},
	} {
		got, err := r.Inline("message query parameter", c.src)
		if err != nil || got != c.want {
			t.Errorf("%q: %q %v, want %q", c.src, got, err, c.want)
		}
	}
	for _, c := range []struct {
		src  string
		code int
	}{
		{"{{ .a.b", CodeParse},
		{"{{ nosuch }}", CodeParse},
		{"{{ header \"X\" }}", CodeParse}, // Skirl's functions are not inline ntfy
		{"{{ call .f }}", CodeDisallowed},
		{"{{ if html .a }}x{{ end }}", CodeDisallowed},
		{"{{ $x := js .a }}", CodeDisallowed},
		{"{{ urlquery .a }}", CodeDisallowed},
		{`{{ define "x" }}y{{ end }}`, CodeDisallowed},
		{`{{ template "x" }}`, CodeDisallowed},
		{`{{ block "x" . }}y{{ end }}`, CodeDisallowed},
		{"{{ (call .f).x }}", CodeDisallowed},
		{"{{ range .n }}{{ . }}{{ end }}", CodeExecute}, // a JSON number is a float
		{strings.Repeat("x", MaxTemplateBytes+1), CodeTemplateTooLarge},
		{`{{ range 2000 }}{{ repeat 1000 "x" }}{{ end }}`, CodeExecute}, // over 1 MiB of output
	} {
		if _, err := r.Inline("message query parameter", c.src); code(err) != c.code {
			t.Errorf("%.40q: %v, want %d", c.src, err, c.code)
		}
	}
	// Not JSON.
	if _, err := New(testFuncs()).Begin(context.Background(), []byte("not json"), nil); code(err) != CodeNotJSON {
		t.Fatalf("not JSON: %v", err)
	}
	if _, err := New(testFuncs()).Begin(context.Background(), []byte(strings.Repeat(" ", MaxBodyBytes+1)), nil); code(err) != CodeBodyTooLarge {
		t.Fatalf("body: %v", err)
	}
}

// The deadline stops a render, whatever its shape, and is shared by every
// part of one publish. What shows it is what the render returned and what
// it did, not how long it took. How soon after its deadline a render ends
// is the machine's, as is when the timer's goroutine and the render's get
// a CPU: on a loaded machine, renders the deadline stopped ended up to
// 249 ms after they began, where this test's bound was 150. The product's
// bound, the time limit plus 50 ms, is held by
// TestHostileTemplatesAreBounded and TestSEC1_TMPL1_OneCallOutlivesTheDeadline.
//
// Each shape is a billion turns or more of a loop that writes nothing,
// some 30 s at least if nothing stopped it. So a render that ends with the
// deadline's error, not before its deadline and with nothing made, was
// stopped by the deadline. Which watcher sees the deadline first (the
// engine's, the meter's, or the meter's own look at the clock) is the
// machine's order, and each must stop the render the same way: the race
// job runs this 50 times (testdata/repeat_tests.txt).
func TestDeadlineStopsTheRender(t *testing.T) {
	printed := 0
	e := New(Funcs{Map: testFuncs().Map, Printable: func(*funcs.Meter, ...any) error { printed++; return nil }})
	for _, src := range []string{
		"{{ range 1000000000 }}{{ end }}",
		"{{ range 100000 }}{{ range 100000 }}{{ end }}{{ end }}",
		"{{ range 1000000000 }}{{ $x := 1 }}{{ end }}",
		`{{ range 1000000000 }}{{ if eq . -1 }}x{{ end }}{{ end }}`,
	} {
		r := begin(t, e, "{}")
		deadline, _ := r.ctx.Deadline()
		out, err := r.Inline("message query parameter", src)
		ended := time.Now()
		// The stopped render is gone, not running on in the background.
		if n := rendering(); n != 0 {
			t.Errorf("%s: %d goroutines still in a render", src, n)
		}
		// eq's results count against the allocation budget: on a fast
		// machine that bound can stop this render before the deadline.
		if errors.Is(err, funcs.ErrBudget) {
			continue
		}
		if code(err) != CodeTimeout || !errors.Is(err, context.DeadlineExceeded) || out != "" {
			t.Errorf("%s: %q, %v; want nothing and the deadline's error (%d)", src, out, err, CodeTimeout)
		}
		if ended.Before(deadline) {
			t.Errorf("%s: stopped %v before its deadline", src, deadline.Sub(ended))
		}
		// The next part of the same publish has no time left: it renders nothing.
		if out, err := r.Inline("title query parameter", "{{ 1 }}"); code(err) != CodeTimeout || out != "" || printed != 0 {
			t.Errorf("second part: %q, %v, %d values printed", out, err, printed)
		}
	}
}

// rendering counts the goroutines that are running a template.
func rendering() int {
	buf := make([]byte, 1<<16)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			count := 0
			for g := range strings.SplitSeq(string(buf[:n]), "\n\n") {
				if strings.Contains(g, "gotext.(*state).walk(") {
					count++
				}
			}
			return count
		}
		buf = make([]byte, 2*len(buf))
	}
}

func TestAtMostFourRenders(t *testing.T) {
	e := New(testFuncs())
	var held []*Render
	for range MaxRenders {
		r, err := e.Begin(context.Background(), []byte("{}"), nil)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, r)
	}
	// A fifth waits, then is refused...
	start := time.Now()
	if _, err := e.Begin(context.Background(), []byte("{}"), nil); code(err) != CodeBusy || time.Since(start) < QueueWait-100*time.Millisecond {
		t.Fatalf("fifth: %v after %v", err, time.Since(start))
	}
	// ...or gets a slot as soon as one is free.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		r, err := e.Begin(context.Background(), []byte("{}"), nil)
		if err != nil {
			t.Error(err)
			return
		}
		r.Close()
	}()
	time.Sleep(50 * time.Millisecond)
	held[0].Close()
	wg.Wait()
	for _, r := range held[1:] {
		r.Close()
	}
}

// TestRepeatedTestsExist: every name in testdata/repeat_tests.txt, which
// CI's race job runs 50 times, is a test of this package, so the list
// cannot quietly run nothing.
func TestRepeatedTestsExist(t *testing.T) {
	b, err := os.ReadFile("testdata/repeat_tests.txt")
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?m)^func (Test\w+)\(t \*testing\.T\) \{`)
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]bool{}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range fn.FindAllSubmatch(src, -1) {
			tests[string(m[1])] = true
		}
	}
	n := 0
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		n++
		if !tests[l] {
			t.Errorf("testdata/repeat_tests.txt lists %s, which is not a test here", l)
		}
	}
	if n == 0 {
		t.Error("testdata/repeat_tests.txt lists no test")
	}
}

// SEC4 (CodeQL go/incorrect-integer-conversion). Numbers a message carries,
// and numbers written in a template, are held to int's range where an int
// is wanted, never cut to their low bits. On a 32-bit build (linux/arm/v7,
// which Skirl ships) slice's indexes and index's kept the low 32 bits, so
// index 4294967297 was index 1 and a list sliced from 4294967296 was all of
// it, and a 4294967297 written for an int argument was 1 (trunc kept one
// byte, repeat repeated once); each now gives what a 64-bit build gives. A
// float beyond int64 was the machine's (amd64: the lowest int64 at both
// ends, NaN too; arm64: the nearest end, NaN 0) and is arm64's everywhere.
// CI runs this package with GOARCH=386 as well.
func TestSEC4_NumbersBeyondIntAreHeldNotWrapped(t *testing.T) {
	r := begin(t, New(Funcs{Map: funcs.Map, Printable: funcs.Printable}),
		`{"items": [1, 2, 3], "big": "4294967297", "two32": "4294967296", "huge": 1e19, "tiny": -1e19}`)
	for _, c := range []struct{ src, want string }{
		{`{{ trunc 4294967297 "abc" }}`, "abc"},
		{`{{ substr 1 4294967297 "abc" }}`, "bc"},
		{`{{ slice .items 1 }}`, "[2 3]"},
		{`{{ index .items (sub .big .two32) }}`, "2"},
		{`{{ add .huge 0 }}`, "9223372036854775807"},
		{`{{ add .tiny 0 }}`, "-9223372036854775808"},
		{`{{ add (ceil "Inf") 0 }}`, "9223372036854775807"},
		{`{{ add (floor "-Inf") 0 }}`, "-9223372036854775808"},
		{`{{ add (floor "NaN") 0 }}`, "0"},
	} {
		if got, err := r.Inline("message query parameter", c.src); err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.src, got, err, c.want)
		}
	}
	for _, src := range []string{
		`{{ slice .items 0 .big }}`,
		`{{ slice .items .two32 }}`,
		`{{ slice .items 0 .huge }}`,
		`{{ index .items (add .big 0) }}`,
		`{{ index .items (add .two32 0) }}`,
		`{{ repeat 4294967297 "x" }}`,
	} {
		if got, err := r.Inline("message query parameter", src); code(err) != CodeExecute {
			t.Errorf("%s: %q %v, want it refused (as on a 64-bit build)", src, got, err)
		}
	}
}

// A whole number written in a template beyond 32 bits renders as a 64-bit
// build renders it. Where int is 32 bits (linux/arm/v7), Go's text/template
// refused one passed to a function that takes any value, or used as a
// value itself ("3600000000000 overflows int"): durationRound (add
// 3600000000000) was 40045 there and 60m on 64 bits. Now it is a
// gotext.WideInt, which the functions treat as the int it is on 64 bits:
// its value where a number is read, nothing where durationRound and
// duration take only int64 nanoseconds or text, Unix seconds for a date,
// "int" to typeOf and kindOf, and a different type from add's int64 to
// has. Each expectation is what a 64-bit build gives; CI runs this package
// with GOARCH=386 as well.
func TestNumbersBeyond32BitsRenderAsOn64Bits(t *testing.T) {
	r := begin(t, New(Funcs{Map: funcs.Map, Printable: funcs.Printable}), `{}`)
	for _, c := range []struct{ src, want string }{
		{`{{ durationRound (add 3600000000000) }}`, "60m"},
		{`{{ 3600000000000 }} {{ -3600000000000 }}`, "3600000000000 -3600000000000"},
		{`{{ add 3600000000000 1 }} {{ 3600000000000 | add 1 }} {{ mod 3600000000001 2 }}`, "3600000000001 3600000000001 1"},
		{`{{ $n := 3600000000000 }}{{ div $n 1000000000 }} {{ max $n 1 }} {{ $n = sub $n 1 }}{{ $n }}`, "3600 3600000000000 3599999999999"},
		{`{{ printf "%d %v" 3600000000000 -3600000000000 }} {{ toString 3600000000000 }}`, "3600000000000 -3600000000000 3600000000000"},
		{`{{ toJSON (list 3600000000000) }} {{ len (list 3600000000000) }}`, "[3600000000000] 1"},
		{`{{ default 5 3600000000000 }} {{ ternary 3600000000000 0 true }} {{ first (list 3600000000000) }}`, "3600000000000 3600000000000 3600000000000"},
		{`{{ if gt 3600000000000 2147483647 }}more{{ end }} {{ eq 3600000000000 (add 3600000000000 0) }}`, "more true"},
		{`{{ dateInZone "2006-01-02" 4102444800 "UTC" }}`, "2100-01-01"},
		{`{{ durationRound 3600000000000 }} {{ duration 3600000000 }}`, "0s 0s"},
		{`{{ typeOf 3600000000000 }} {{ kindOf 3600000000000 }} {{ kindIs "int" 3600000000000 }}`, "int int true"},
		{`{{ has 3600000000000 (list 3600000000000) }} {{ has 3600000000000 (list (add 3600000000000 0)) }}`, "true false"},
		{`{{ trunc 3600000000000 "abc" }}`, "abc"},
	} {
		if got, err := r.Inline("message query parameter", c.src); err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.src, got, err, c.want)
		}
	}
	for _, src := range []string{
		`{{ index (list 1 2) 3600000000000 }}`,
		`{{ slice (list 1 2) 3600000000000 }}`,
		`{{ 9223372036854775808 }}`, // beyond int64: refused on every build
	} {
		if got, err := r.Inline("message query parameter", src); code(err) != CodeExecute {
			t.Errorf("%s: %q %v, want it refused (as on a 64-bit build)", src, got, err)
		}
	}
}
