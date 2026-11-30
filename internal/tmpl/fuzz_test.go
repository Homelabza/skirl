// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// Fuzz targets (docs/specs/M6c.md, section 1), run in CI for 30 s each:
//
//	go test -run '^$' -fuzz FuzzGuard -fuzztime 30s ./internal/tmpl/
//	go test -run '^$' -fuzz FuzzRender -fuzztime 30s ./internal/tmpl/

var seeds = []string{
	"{{ .a }}", "{{ call .f }}", "{{ (call .f).x }}", "{{ if html . }}x{{ end }}", "{{ $x := js . }}{{ $x }}",
	`{{ define "a" }}x{{ end }}`, `{{ template "a" }}`, `{{ block "b" . }}y{{ end }}`, "{{ urlquery . | print }}",
	"{{ range 1000000000 }}{{ end }}", `{{ repeat 99999 "x" }}`, `{{ printf "%999999d" 1 }}`,
	`{{ $d := dict }}{{ $_ := set $d "s" $d }}{{ $d }}`, `{{ toJSON . }}`, `{{ range $k, $v := . }}{{ $k }}={{ $v }}{{ end }}`,
	"{{ with .x }}{{ .y.z }}{{ else }}none{{ end }}", "{{ header \"X\" }}{{ event }}", "{{ skip }}", "{{", "}}", "{{/* */}}",
}

// FuzzGuard: whatever passes the guard never reaches a refused builtin or
// defines a template, and the guard never panics.
func FuzzGuard(f *testing.F) {
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
		if e.Check(src) != nil {
			return
		}
		// Passed: run it with the refused builtins replaced by tripwires
		// (functions given to Funcs take the builtins' place).
		var reached atomic.Bool
		trip := func(...any) string { reached.Store(true); return "" }
		e.funcs.Map = func(meter *funcs.Meter) map[string]any {
			m := funcs.Map(meter)
			for name := range refusedFuncs {
				m[name] = trip
			}
			return m
		}
		r, err := e.Begin(context.Background(), []byte(`{"a": {"b": [1, "two", null]}, "f": null}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		_, _ = r.render("fuzz", src, modeNamed)
		if reached.Load() {
			t.Fatalf("a refused builtin ran: %q", src)
		}
	})
}

var knownCodes = map[int]bool{CodeTooLarge: true, CodeNotJSON: true, CodeParse: true, CodeDisallowed: true, CodeExecute: true,
	CodeTimeout: true, CodeTemplateTooLarge: true, CodeBodyTooLarge: true}

// FuzzRender: any template against any body ends (within the deadline
// plus 500 ms: the fuzzer keeps every core busy, so the exact bound is
// TestDeadlineStopsTheRender's), writes no more than the output cap, fails
// only with ntfy's codes, and never panics.
func FuzzRender(f *testing.F) {
	for _, s := range seeds {
		f.Add(s, []byte(`{"a": {"b": "c"}, "n": [1, 2, 3]}`))
	}
	f.Add("{{ .x }}", []byte("not json"))
	f.Add("{{ . }}", []byte(`[[[[[[[[[[]]]]]]]]]]`))
	e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
	f.Fuzz(func(t *testing.T, src string, body []byte) {
		start := time.Now()
		r, err := e.Begin(context.Background(), body, http.Header{"X-Test": {"x"}})
		if err != nil {
			if code(err) == 0 {
				t.Fatalf("Begin: %v", err)
			}
			return
		}
		defer r.Close()
		for _, m := range []mode{modeInline, modeNamed} {
			out, err := r.render("fuzz", src, m)
			var te *Error
			switch {
			case err == nil:
				if len(out) > MaxOutputBytes {
					t.Fatalf("%d bytes from %q", len(out), src)
				}
			case errors.Is(err, ErrDropped):
			case errors.As(err, &te):
				if !knownCodes[te.Code] {
					t.Fatalf("code %d from %q", te.Code, src)
				}
			default:
				t.Fatalf("unexpected %v from %q", err, src)
			}
		}
		if took := time.Since(start); took > Timeout+500*time.Millisecond {
			t.Fatalf("%v for %q", took, src)
		}
	})
}
