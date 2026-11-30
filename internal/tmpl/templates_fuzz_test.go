// SPDX-License-Identifier: AGPL-3.0-only

//go:build fuzz

package tmpl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// Fuzz targets for the engine as Skirl calls it (Engine.Begin/BeginAny,
// Render.Inline/File, the real function map and limits), first written for
// the SEC1 review and held to the engine's three promises since SEC2: each
// exec runs under a watchdog that fails it when
//
//   - time: it is still running fuzzEscape after it started (the product's
//     bound is the 100 ms deadline plus 50 ms, docs/specs/M6c.md:134; the
//     fuzzer keeps every core busy, hence the slack);
//   - memory: the heap grew by more than fuzzPeak while it ran, sampled every
//     millisecond with the collector run often (bounds_test.go's bound is
//     12 MB; the slack is for the collector's lag);
//   - output: a render wrote more than its cap, or failed otherwise than with
//     one of the engine's errors.
//
// The scheduled security workflow runs each for minutes
// (.github/workflows/security.yml); to run one by hand:
//
//	go test -tags fuzz -run '^$' -fuzz '^FuzzTemplateExecute$'     -fuzztime 5m -parallel 2 ./internal/tmpl/
//	go test -tags fuzz -run '^$' -fuzz '^FuzzTemplateRenderInput$' -fuzztime 5m -parallel 2 ./internal/tmpl/
//	go test -tags fuzz -run '^$' -fuzz '^FuzzYAMLTemplate$'        -fuzztime 5m -parallel 2 ./internal/tmpl/
//	go test -tags fuzz -run '^$' -fuzz '^FuzzWazuhPayload$'        -fuzztime 5m -parallel 2 ./internal/tmpl/
//
// Nothing is skipped: the shapes of TMPL1 (one DeepEqual or regex call that
// ran for seconds) and TMPL3 (nested one-item lists) are seeds instead.

const (
	fuzzEscape = Timeout + 400*time.Millisecond
	fuzzPeak   = 24 << 20
)

// fuzzGC makes the collector run often in a fuzz worker, so that the heap
// sampled is about what is held.
var fuzzGC sync.Once

// watch runs fn and fails the exec if it breaks a promise, or with what fn
// reports (fn must not call t itself: an escaped render's goroutine is left
// behind, and the fuzzer stops at the first failure).
func watch(t *testing.T, what string, fn func() string) {
	t.Helper()
	fuzzGC.Do(func() { debug.SetGCPercent(10) })
	heap := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(heap)
	base := heap[0].Value.Uint64()
	peak := uint64(0)
	sample := func() {
		metrics.Read(heap)
		if v := heap[0].Value.Uint64(); v > base {
			peak = max(peak, v-base)
		}
	}
	done := make(chan string, 1)
	start := time.Now()
	go func() { done <- fn() }()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	escape := time.After(fuzzEscape)
	for {
		select {
		case msg := <-done:
			sample()
			if msg != "" {
				t.Fatal(msg)
			}
			if peak > fuzzPeak {
				t.Fatalf("memory escape: %s grew the heap by %.1f MB", what, float64(peak)/1e6)
			}
			return
		case <-tick.C:
			sample()
		case <-escape:
			t.Fatalf("time-limit escape: %s still running after %v", what, time.Since(start).Round(time.Millisecond))
		}
	}
}

func fuzzEngine() *Engine { return New(Funcs{Map: funcs.Map, Printable: funcs.Printable}) }

// fuzzBodies are the recorded and drafted payloads of internal/tmpl/testdata
// (each file's "body", or "body_text"), and builtin_cases.json's bodies.
func fuzzBodies(f *testing.F, dirs ...string) [][]byte {
	f.Helper()
	var out [][]byte
	add := func(m map[string]any) {
		if b, ok := m["body"]; ok {
			if raw, err := json.Marshal(b); err == nil {
				out = append(out, raw)
			}
		}
		if s, ok := m["body_text"].(string); ok {
			out = append(out, []byte(s))
		}
	}
	for _, dir := range dirs {
		_ = filepath.WalkDir(filepath.Join("testdata", dir), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".json") || strings.HasSuffix(p, "snapshots.json") {
				return nil
			}
			raw, err := os.ReadFile(p) //nolint:gosec // G304: the package's own testdata
			if err != nil {
				return nil
			}
			var m map[string]any
			if json.Unmarshal(raw, &m) == nil {
				add(m)
			}
			return nil
		})
	}
	if raw, err := os.ReadFile(filepath.Join("testdata", "builtin_cases.json")); err == nil {
		var cases []map[string]any
		if json.Unmarshal(raw, &cases) == nil {
			for _, c := range cases {
				add(c)
			}
		}
	}
	return out
}

var fuzzTemplateSeeds = []string{
	"{{ .a }}", "{{ range 1000000000 }}{{ end }}", `{{ repeat 9999 "x" }}`, `{{ printf "%999d" 1 }}`,
	`{{ $d := dict }}{{ $_ := set $d "s" $d }}{{ toJSON $d }}`, `{{ range $k, $v := . }}{{ $k }}={{ $v }}{{ end }}`,
	"{{ with .x }}{{ .y.z }}{{ else }}none{{ end }}", `{{ header "X-Test" }}{{ event }}`, `{{ auto "title" }}`,
	`{{ $l := list }}{{ range 100 }}{{ $l = append $l (print "x") }}{{ end }}{{ len $l }}`, `{{ (now).Format "2006" }}`,
	`{{ toPrettyJSON . }}`, `{{ fromJSON (toJSON .) | toJSON }}`, `{{ split "" "abc" }}`, `{{ title "ǅungla ΣΑΣ" }}`,
	`{{ dateInZone "2006" (now) "Europe/Berlin" }}`, `{{ urlParse "http://a/b?c" }}`, `{{ sortAlpha (until 100) }}`,
	`{{ range $i, $e := until 5 }}{{ if eq $i 3 }}{{ break }}{{ end }}{{ $e }}{{ continue }}{{ end }}`,
	`{{ shorten 5 "abcdefgh" }}`, `{{ skip }}`, `{{ b64dec (b64enc "x") }}`, `{{ chunk 2 (list 1 2 3) }}`,
}

// FuzzTemplateExecute: a template the fuzzer writes, against a body it
// writes, inline and as a saved template's part, through the engine Skirl
// publishes with. Any panic, a time-limit or memory escape, an output over
// the cap or an error that is not one of the engine's is a failure. The
// shapes that broke the limits before (tmpl_limits_test.go, bounds_test.go)
// are seeds, against the largest body a publish takes.
func FuzzTemplateExecute(f *testing.F) {
	bodies := fuzzBodies(f, "generic")
	for i, s := range fuzzTemplateSeeds {
		body := []byte(`{"a": {"b": [1, "two", null]}, "x": {"y": {"z": 3}}, "n": [1, 2, 3]}`)
		if len(bodies) > 0 {
			body = bodies[i%len(bodies)]
		}
		f.Add(s, body)
	}
	// Against a small body: a seed that takes the whole deadline makes
	// every input mutated from it slow too, and minimising an input with a
	// 128 KB body takes the fuzzer seconds (tmpl_limits_test.go runs them
	// against the largest body).
	small := []byte(`{"items": [{"name": "item", "value": 12345, "tags": ["a", "b"]}, {"name": "other", "value": 1, "tags": []}]}`)
	for _, c := range deadlineCases {
		f.Add(c.src, small)
	}
	for _, c := range copyPatterns {
		f.Add(c.src, small)
	}
	for _, c := range hostile {
		f.Add(c.src, small)
	}
	e := fuzzEngine()
	f.Fuzz(func(t *testing.T, src string, body []byte) {
		watch(t, "render of "+strconvQuote(src), func() string {
			r, err := e.BeginAny(context.Background(), body, http.Header{"X-Test": {"x"}, "Content-Type": {"application/json"}})
			if err != nil {
				return ""
			}
			defer r.Close()
			for _, m := range []mode{modeInline, modeNamed} {
				out, err := r.render("fuzz", src, m)
				var te *Error
				switch {
				case err == nil:
					if len(out) > MaxOutputBytes {
						return fmt.Sprintf("%d bytes out of %q", len(out), src)
					}
				case errors.Is(err, ErrDropped), errors.As(err, &te):
				default:
					return fmt.Sprintf("an error that is not the engine's: %v from %q", err, src)
				}
			}
			return ""
		})
	})
}

func strconvQuote(s string) string {
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// FuzzTemplateRenderInput: every built-in template (generic, wazuh, docker,
// github, …) against a body the fuzzer writes, as a publish with
// ?template=<name> renders it.
func FuzzTemplateRenderInput(f *testing.F) {
	names := BuiltinNames()
	for i, b := range fuzzBodies(f, "generic", "wazuh", "docker", "recorded") {
		f.Add(uint8(i), b, "")
	}
	f.Add(uint8(0), []byte(`[[1]]`), "")
	f.Add(uint8(1), []byte(`not json at all`), "text/plain")
	f.Add(uint8(2), []byte(`a=1&b=%7B%22c%22%3A2%7D`), "application/x-www-form-urlencoded")
	// TMPL3's shapes: nested one-item lists, and lists of lists as large as
	// a body may be, for every built-in.
	tree := "1"
	for range 4 {
		tree = "[" + strings.Repeat(tree+",", 4) + tree + "]"
	}
	for i := range names {
		f.Add(uint8(i), nested(64), "")
		f.Add(uint8(i), []byte(tree), "")
	}
	e := fuzzEngine()
	f.Fuzz(func(t *testing.T, pick uint8, body []byte, contentType string) {
		name := names[int(pick)%len(names)]
		file, _, _ := Builtin(name)
		watch(t, "built-in "+name+" on "+strconvQuote(string(body)), func() string {
			begin := e.Begin
			if file.AnyBody {
				begin = e.BeginAny
			}
			r, err := begin(context.Background(), body, http.Header{"Content-Type": {contentType}})
			if err != nil {
				return ""
			}
			defer r.Close()
			on, _ := file.Selected("")
			out, err := r.File(name, file, on, "")
			var te *Error
			switch {
			case err == nil:
				if len(out.Actions) > MaxActions {
					return fmt.Sprintf("%s: %d actions", name, len(out.Actions))
				}
			case errors.Is(err, ErrDropped), errors.As(err, &te):
			default:
				return fmt.Sprintf("%s: an error that is not the engine's: %v", name, err)
			}
			return ""
		})
	})
}

// FuzzYAMLTemplate: a template file (ParseFile, which `skirl template set
// --file` and the built-ins use) never panics, and what it reads is written
// back by FormatFile (Admin → Templates' source, `skirl template show`) so
// that it reads the same again.
func FuzzYAMLTemplate(f *testing.F) {
	for _, n := range BuiltinNames() {
		_, src, _ := Builtin(n)
		f.Add(src)
	}
	f.Add("title: |2-\n   x\nmessage: 'a''b'\n")
	f.Add("events:\n  - {id: a, label: \"A\", default: false}\nevent: '{{ .e }}'\nactions:\n  - label: x\n    url: y\n")
	f.Fuzz(func(t *testing.T, src string) {
		var file *File
		watch(t, "ParseFile of "+strconvQuote(src), func() string {
			if ff, err := ParseFile(src); err == nil {
				file = ff
			}
			return ""
		})
		if file == nil {
			return
		}
		again, err := ParseFile(FormatFile(file))
		if err != nil {
			t.Fatalf("FormatFile wrote what ParseFile refuses: %v\nsource %q\nformatted %q", err, src, FormatFile(file))
		}
		// The two differences SEC1 found (testdata/fuzz/FuzzYAMLTemplate/:
		// a part of newlines only, and a carriage return in a block) are
		// written double-quoted since SEC2, and read back the same. A
		// button's label and address are written on one line on purpose
		// (FormatFile: they render to one line anyway), so a line break in
		// one reads back as a space (2b58c25209282462, found by SEC2's run).
		flat := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
		for i := range file.Actions {
			file.Actions[i] = Action{Label: flat.Replace(file.Actions[i].Label), URL: flat.Replace(file.Actions[i].URL)}
		}
		if !reflect.DeepEqual(file, again) {
			t.Fatalf("FormatFile does not read back the same\nsource %q\nformatted %q\nfirst %+v\nagain %+v", src, FormatFile(file), file, again)
		}
	})
}

// FuzzWazuhPayload: a Wazuh alert (what deploy/wazuh/custom-skirl posts)
// through the wazuh built-in and through generic's guess (the capture view,
// under the capture view's limits).
func FuzzWazuhPayload(f *testing.F) {
	for _, b := range fuzzBodies(f, "wazuh") {
		f.Add(b)
	}
	f.Add(nested(64))
	e := fuzzEngine()
	file, _, _ := Builtin("wazuh")
	f.Fuzz(func(t *testing.T, body []byte) {
		watch(t, "wazuh on "+strconvQuote(string(body)), func() string {
			if _, _, err := e.GuessBodies(context.Background(), []Captured{{Body: body, ContentType: "application/json"}}); err != nil {
				return fmt.Sprintf("the capture view's guess: %v", err)
			}
			r, err := e.Begin(context.Background(), body, http.Header{"Content-Type": {"application/json"}})
			if err != nil {
				return ""
			}
			defer r.Close()
			on, _ := file.Selected("")
			_, err = r.File("wazuh", file, on, "")
			var te *Error
			if err != nil && !errors.Is(err, ErrDropped) && !errors.As(err, &te) {
				return fmt.Sprintf("an error that is not the engine's: %v", err)
			}
			return ""
		})
	})
}
