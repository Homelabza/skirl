// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"errors"
	"net/http"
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
// part of one publish.
func TestDeadlineStopsTheRender(t *testing.T) {
	e := New(testFuncs())
	for _, src := range []string{
		"{{ range 1000000000 }}{{ end }}",
		"{{ range 100000 }}{{ range 100000 }}{{ end }}{{ end }}",
		"{{ range 1000000000 }}{{ $x := 1 }}{{ end }}",
		`{{ range 1000000000 }}{{ if eq . -1 }}x{{ end }}{{ end }}`,
	} {
		r := begin(t, e, "{}")
		start := time.Now()
		_, err := r.Inline("message query parameter", src)
		took := time.Since(start)
		// eq's results count against the allocation budget: on a fast
		// machine that bound can stop this render just before the deadline.
		// Either is in time.
		if budget := code(err) == CodeExecute && strings.Contains(err.Error(), "the template built more than"); budget && took <= Timeout+50*time.Millisecond {
			continue
		}
		if code(err) != CodeTimeout || took > Timeout+50*time.Millisecond {
			t.Errorf("%s: %v after %v", src, err, took)
		}
		// The next part of the same publish has no time left.
		if _, err := r.Inline("title query parameter", "{{ 1 }}"); code(err) != CodeTimeout {
			t.Errorf("second part: %v", err)
		}
	}
	// The stopped renders are gone, not running on in the background.
	time.Sleep(20 * time.Millisecond)
	if n := runtime.NumGoroutine(); n > 20 {
		t.Errorf("%d goroutines", n)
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
