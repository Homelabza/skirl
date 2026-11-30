// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"fmt"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// hostile templates, each against every bound of docs/specs/M6c.md,
// section 1: none may run past the deadline (plus 50 ms) or grow the heap
// by more than a few megabytes.
// Two of them finish, within every bound: a 99,990-byte result (which the
// publish then refuses as too large, 40041) and 9,000 nested parentheses.
var hostile = []struct{ name, src string }{
	{"deep range nesting", "{{ range 100000 }}{{ range 100000 }}{{ range 100000 }}{{ end }}{{ end }}{{ end }}"},
	{"range over until", "{{ range until 10000 }}{{ range until 10000 }}{{ end }}{{ end }}"},
	{"repeat chain", `{{ repeat 9999 (repeat 10 (repeat 1 "x")) }}`},
	{"repeat into a list", `{{ $l := list }}{{ range 10000 }}{{ $l = append $l (repeat 99999 "x") }}{{ end }}{{ len $l }}`},
	{"repeat into a dict", `{{ $d := dict }}{{ range $i := until 10000 }}{{ $_ := set $d (toString $i) (repeat 99999 "y") }}{{ end }}{{ len $d }}`},
	{"cat growth", `{{ $s := "x" }}{{ range 100 }}{{ $s = cat $s $s }}{{ end }}{{ len $s }}`},
	{"join growth", `{{ $l := list }}{{ range 10000 }}{{ $l = append $l "abcdefghij" }}{{ end }}{{ range 1000 }}{{ $x := join "," $l }}{{ end }}`},
	{"huge printf width", `{{ printf "%999999d" 1 }}`},
	{"printf width per element", `{{ printf "%999v" (list 1 2 3) }}`},
	{"recursion through data", `{{ $d := dict }}{{ $_ := set $d "self" $d }}{{ $d }}`},
	{"recursion through toJSON", `{{ $d := dict }}{{ $_ := set $d "self" $d }}{{ toJSON $d }}`},
	{"shared values expand", `{{ $l := list (repeat 99999 "z") }}{{ range 20 }}{{ $l = concat $l $l }}{{ end }}{{ $l }}`},
	{"toPrettyJSON of the body, many times", `{{ range 100000 }}{{ $x := toPrettyJSON $ }}{{ end }}`},
	{"indent", `{{ indent 100000 "x" }}`},
	{"output flood", `{{ range 1000000 }}{{ repeat 1000 "x" }}{{ end }}`},
	{"regex blow-up", `{{ regexReplaceAll "(a*)*" (repeat 99999 "a") (repeat 1000 "b") }}`},
	{"fromJSON of big text", `{{ range 1000 }}{{ $x := fromJSON (toJSON $) }}{{ end }}`},
	{"deep parens", strings.Repeat("{{ (", 1) + strings.Repeat("(", 9000) + "1" + strings.Repeat(")", 9001) + " }}"},
}

// A body of 128 KB: the largest a publish takes.
var bigBody = `{"items": [` + strings.TrimSuffix(strings.Repeat(`{"name": "item", "value": 12345, "tags": ["a", "b"]},`, 2400), ",") + `]}`

func TestHostileTemplatesAreBounded(t *testing.T) {
	if len(bigBody) > MaxBodyBytes {
		t.Fatalf("body %d", len(bigBody))
	}
	e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
	old := debug.SetGCPercent(10) // garbage is collected soon, so the peak is what is held
	defer debug.SetGCPercent(old)
	for _, c := range hostile {
		peak, total, took, err := measure(t, e, c.src)
		t.Logf("%-38s %-8s peak +%5.1f MB, allocated %6.1f MB, %v", c.name, codeName(err), float64(peak)/1e6, float64(total)/1e6, took.Round(time.Millisecond))
		if took > Timeout+50*time.Millisecond+raceMargin {
			t.Errorf("%s: %v", c.name, took)
		}
		if peak > 12<<20 {
			t.Errorf("%s: the heap grew by %d bytes", c.name, peak)
		}
		if err == nil && c.name != "repeat chain" && c.name != "deep parens" {
			t.Errorf("%s: rendered", c.name)
		}
	}
}

func codeName(err error) string {
	if err == nil {
		return "ok"
	}
	return fmt.Sprint(code(err))
}

// measure renders src once; peak is the most the heap grew while it ran,
// total what it allocated in all.
func measure(t *testing.T, e *Engine, src string) (peak, total uint64, took time.Duration, err error) {
	t.Helper()
	runtime.GC()
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(sample)
	base, allocs := sample[0].Value.Uint64(), sample[1].Value.Uint64()
	var top atomic.Uint64
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		for {
			metrics.Read(s)
			if v := s[0].Value.Uint64(); v > base && v-base > top.Load() {
				top.Store(v - base)
			}
			select {
			case <-done:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	start := time.Now()
	r, err := e.Begin(context.Background(), []byte(bigBody), nil)
	if err == nil {
		_, err = r.Inline("message query parameter", src)
		r.Close()
	}
	took = time.Since(start)
	close(done)
	<-stopped
	metrics.Read(sample)
	return top.Load(), sample[1].Value.Uint64() - allocs, took, err
}
