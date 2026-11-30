// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// The SEC1 templates review (TMPL1-3, docs/security/review-2026-11.md),
// fixed in SEC2: these were its proving tests, behind the sec1 build tag,
// and run in every test run now. Each asserts the bound the product states:
// docs/specs/M6c.md:134 "No template can make a publish request take longer
// than the time limit plus 50 ms, use more than a few megabytes"; "a few
// megabytes" is read as the repository's own bound in bounds_test.go, a
// peak heap growth of at most 12 MB.

const sec1PeakLimit = 12 << 20

// inTime reports whether render ends within Timeout + 50 ms of its
// deadline's start: once the slot is held and the body decoded (Begin), as
// the engine counts it, so that decoding a large body on a slow machine (the
// race detector) is not counted. A render over it is run once more before it
// counts, so that a loaded machine's pause is not taken for an escape: a
// call that outlives the deadline does so every time.
func inTime(t *testing.T, name string, begin func() (*Render, error), render func(*Render) (string, error)) {
	t.Helper()
	var took time.Duration
	var out string
	var err error
	for range 2 {
		var r *Render
		if r, err = begin(); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		out, err = render(r)
		took = time.Since(start)
		r.Close()
		if took <= Timeout+50*time.Millisecond {
			break
		}
	}
	t.Logf("%-34s %8v %s", name, took.Round(time.Millisecond), codeName(err))
	if took > Timeout+50*time.Millisecond {
		t.Errorf("TMPL1 %s: one render took %v, the limit is %v + 50 ms", name, took.Round(time.Millisecond), Timeout)
	}
	if err == nil && strings.Contains(name, "(false)") && out != "false" {
		t.Errorf("%s: rendered %.80q, want false", name, out)
	}
}

// TMPL1. Attacker 2 (a sender with a publish-only token, who writes the
// template inline: X-Template: yes, X-Message: <template>); attacker 1 where
// anonymous publishing is on. The deadline was checked between nodes and
// before each call, never inside one, so a single call that did unbounded
// work ran on: DeepEqual-based has/without/uniq counted comparisons, not
// their cost, and a regex of 5000 instructions cost instructions × input.
// Each case is one call (or a few) that took seconds or more; each must end
// within the deadline, with an error or the right answer.
func TestSEC1_TMPL1_OneCallOutlivesTheDeadline(t *testing.T) {
	e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
	for _, c := range deadlineCases {
		inTime(t, c.name, func() (*Render, error) { return e.Begin(context.Background(), []byte(bigBody), nil) },
			func(r *Render) (string, error) { return r.Inline("message query parameter", c.src) })
	}
}

// sec1Shared is a copy of the body that differs in its last item, $a, and a
// list of 1024 references to the body, $l.
const sec1Shared = `{{ $a := fromJSON (toJSON $) }}{{ $_ := set (last $a.items) "name" "other" }}` +
	`{{ $l := list $ }}{{ range 10 }}{{ $l = concat $l $l }}{{ end }}`

// deadlineCases are calls (or a few) that each took seconds or more, run
// against bigBody.
var deadlineCases = []struct{ name, src string }{
	// 1024 DeepEqual comparisons of the 128 KB body with a copy that
	// differs in its last item (one comparison took about 4 ms).
	{"has over DeepEqual (false)", sec1Shared + `{{ has $a $l }}`},
	{"uniq over DeepEqual", sec1Shared + `{{ $l = append $l $a }}{{ len (uniq $l) }}`},
	{"without over DeepEqual", sec1Shared + `{{ len (without $l $a $a $a $a $a $a $a $a) }}`},
	{"deepEqual of shared lists (false)", `{{ $x := list 1 }}{{ $y := list 2 }}{{ range 25 }}{{ $x = list $x $x }}{{ $y = list $y $y }}{{ end }}{{ deepEqual $x $y }}`},
	// 4,995 instructions × 99,990 bytes.
	{"regexMatch", `{{ regexMatch "(?s).{999}.{999}.{999}.{999}.{990}Z" (repeat 9999 "aaaaaaaaaa") }}`},
	// Every match reads to the end of the text: the square of it.
	{"regexFindAll", `{{ len (regexFindAll "[^z]*z|a" (repeat 9999 "aaaaaaaaaa") -1) }}`},
	{"regexReplaceAll", `{{ len (regexReplaceAllLiteral "[^z]*z|a" (repeat 9999 "aaaaaaaaaa") "") }}`},
	{"regexSplit", `{{ len (regexSplit "[^z]*z|a" (repeat 9999 "aaaaaaaaaa") -1) }}`},
	// strings.Trim scans the whole cutset for each character.
	{"trimAll with a long cutset", `{{ $c := print (repeat 9000 "ééé") "\xff" }}{{ len (trimAll $c (repeat 9000 "\xff\xff\xff")) }}`},
	// A range over a dict sorts its keys first.
	{"range over a large dict", `{{ $d := dict }}{{ range $i := until 10000 }}{{ $_ := set $d (toString $i) 1 }}{{ end }}{{ range 1000 }}{{ range $d }}{{ break }}{{ end }}{{ end }}`},
	{"sortAlpha of many texts", `{{ $l := splitList "" (repeat 9999 "qwertyuiop") }}{{ range 1000 }}{{ $x := sortAlpha $l }}{{ end }}`},
	{"title of long texts", `{{ $s := repeat 7000 "ΐaΣb ΐaΣb " }}{{ range 1000 }}{{ $x := title $s }}{{ end }}`},
	{"upper of long texts", `{{ $s := repeat 9999 "ȿȿȿȿȿ" }}{{ range 1000 }}{{ $x := upper $s }}{{ end }}`},
	{"fromJSON of many values", `{{ $j := print "[" (repeat 9999 "{},{},{},") "{}]" }}{{ range 1000 }}{{ $x := fromJSON $j }}{{ end }}`},
	{"toJSON of the body", `{{ range 1000 }}{{ $x := toJSON $ }}{{ end }}`},
	{"printf with many widths", `{{ range 1000 }}{{ $x := printf "%999d%999d%999d%999d%999d%999d%999d%999d" 1 2 3 4 5 6 7 8 }}{{ end }}`},
	{"split into many parts", `{{ range 1000 }}{{ $x := split "" (repeat 9999 "abcde") }}{{ end }}`},
	// The builtin eq compares its first argument with each of the others:
	// 9,000 texts of 100 KB that differ at their end (found by SEC2 trying
	// to get round its own fix).
	{"eq of many long texts", `{{ $a := print (repeat 9999 "xxxxxxxxxx") "1" }}{{ $b := print (repeat 9999 "xxxxxxxxxx") "2" }}{{ range 100 }}{{ $x := eq $a` + strings.Repeat(" $b", 9000) + ` }}{{ end }}`},
}

// TMPL2. Attacker 2 (inline template), 1 where anonymous publishing is on.
// The budget charged a string result nothing when it equalled an argument,
// and a list only beyond its longest list argument; print, cat, printf "%s",
// reverse and concat returned fresh copies all the same, which a list or
// dict then kept alive for the whole render (448 MB in one). Every pattern
// that copies, kept, must stay within a few megabytes.
func TestSEC1_TMPL2_CopiesEscapeTheBudget(t *testing.T) {
	e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
	old := debug.SetGCPercent(10) // as TestHostileTemplatesAreBounded: the peak is what is held
	defer debug.SetGCPercent(old)
	for _, c := range copyPatterns {
		peak, total, took, err := measure(t, e, c.src)
		t.Logf("%-30s peak +%6.1f MB, allocated %6.1f MB, %v (%s)", c.name, float64(peak)/1e6, float64(total)/1e6, took.Round(time.Millisecond), codeName(err))
		if peak > sec1PeakLimit {
			t.Errorf("TMPL2 %s: the heap grew by %.1f MB in one render (bound %d MB)", c.name, float64(peak)/1e6, sec1PeakLimit>>20)
		}
	}
}

const sec1Big = `{{ $big := repeat 9999 "xxxxxxxxxx" }}`

// copyPatterns are templates that keep copies of a large value.
var copyPatterns = []struct{ name, src string }{
	{"printf copies kept in a dict", sec1Big + `{{ $d := dict }}{{ range $i := until 10000 }}{{ $_ := set $d (toString $i) (printf "%s" $big) }}{{ end }}{{ len $d }}`},
	{"cat copies kept in a list", sec1Big + `{{ $l := list }}{{ range 10000 }}{{ $l = append $l (cat $big) }}{{ end }}{{ len $l }}`},
	{"print copies kept in a list", sec1Big + `{{ $l := list }}{{ range 10000 }}{{ $l = append $l (print $big) }}{{ end }}{{ len $l }}`},
	{"reverse copies kept in a list", `{{ $b := until 10000 }}{{ $all := list }}{{ range 10000 }}{{ $all = append $all (reverse $b) }}{{ end }}{{ len $all }}`},
	{"every append kept", `{{ $all := list }}{{ $l := list }}{{ range 10000 }}{{ $l = append $l 1 }}{{ $all = append $all $l }}{{ end }}{{ len $all }}`},
	{"concat copies kept", `{{ $b := until 9999 }}{{ $all := list }}{{ range 10000 }}{{ $all = append $all (concat $b) }}{{ end }}{{ len $all }}`},
	{"toString copies kept", sec1Big + `{{ $all := list }}{{ range 10000 }}{{ $all = append $all (toString (list $big)) }}{{ end }}{{ len $all }}`},
	{"b64enc of b64enc", sec1Big + `{{ $s := $big }}{{ range 30 }}{{ $s = b64enc $s }}{{ end }}{{ len $s }}`},
	{"quote copies kept", sec1Big + `{{ $all := list }}{{ range 10000 }}{{ $all = append $all (quote $big) }}{{ end }}{{ len $all }}`},
	{"toJSON copies kept", `{{ $all := list }}{{ range 10000 }}{{ $all = append $all (toJSON $) }}{{ end }}{{ len $all }}`},
	{"fromJSON copies kept", `{{ $j := toJSON $ }}{{ $all := list }}{{ range 10000 }}{{ $all = append $all (fromJSON $j) }}{{ end }}{{ len $all }}`},
	{"toStrings copies kept", `{{ $n := until 9999 }}{{ $all := list }}{{ range 10000 }}{{ $all = append $all (toStrings $n) }}{{ end }}{{ len $all }}`},
	{"dict keys from values", sec1Big + `{{ $d := dict }}{{ range $i := until 10000 }}{{ $_ := set $d (toString $i) (dict (list $big $i) 1) }}{{ end }}{{ len $d }}`},
	{"split kept", sec1Big + `{{ $all := list }}{{ range 10000 }}{{ $all = append $all (splitList "" $big) }}{{ end }}{{ len $all }}`},
	{"upper and title kept", sec1Big + `{{ $all := list }}{{ range 10000 }}{{ $all = append $all (upper $big) (title $big) }}{{ end }}{{ len $all }}`},
	{"regexReplaceAll kept", sec1Big + `{{ $all := list }}{{ range 10000 }}{{ $all = append $all (regexReplaceAll "y" $big "z") }}{{ end }}{{ len $all }}`},
	{"chunk kept", `{{ $n := until 9999 }}{{ $all := list }}{{ range 10000 }}{{ $all = append $all (chunk 1 $n) }}{{ end }}{{ len $all }}`},
	{"printf widths kept", `{{ $all := list }}{{ range 100000 }}{{ $all = append $all (printf "%999d" 1) }}{{ end }}{{ len $all }}`},
	{"dates kept", sec1Big + `{{ $l := repeat 9999 "2006 Monday " }}{{ $all := list }}{{ range 10000 }}{{ $all = append $all (dateInZone $l (now) "UTC") }}{{ end }}{{ len $all }}`},
}

// Four renders at once, each keeping copies, stay within four times one
// render's bound: what a 512 MiB host must hold for every templated publish
// at once.
func TestSEC2_FourRendersAtOnceFitASmallHost(t *testing.T) {
	e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
	old := debug.SetGCPercent(10)
	defer debug.SetGCPercent(old)
	for _, c := range copyPatterns[:3] {
		runtime.GC()
		sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		metrics.Read(sample)
		base := sample[0].Value.Uint64()
		var top atomic.Uint64
		done := make(chan struct{})
		go func() {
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
		var wg sync.WaitGroup
		for range MaxRenders {
			wg.Go(func() {
				r, err := e.Begin(context.Background(), []byte(bigBody), nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer r.Close()
				_, _ = r.Inline("message query parameter", c.src)
			})
		}
		wg.Wait()
		close(done)
		t.Logf("%-30s four at once: peak +%.1f MB", c.name, float64(top.Load())/1e6)
		if top.Load() > MaxRenders*sec1PeakLimit {
			t.Errorf("%s: four renders at once grew the heap by %.1f MB", c.name, float64(top.Load())/1e6)
		}
	}
}

// nested is depth one-item lists around 1: [[[…[1]…]]].
func nested(depth int) []byte {
	return []byte(strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth))
}

// TMPL3. Attacker 2 (any sender: ?template=generic or auto; or a plain
// publish to a topic whose manager is listening, see the api test).
// guessList guessed a one-item list's item twice, so a body of d nested
// one-item lists cost 2^d calls, and auto, one call, could not be stopped by
// the deadline: 64 levels (129 bytes) never finished. The guess must take
// time in proportion to the body, whatever its shape, and the generic
// template must end within its deadline.
func TestSEC1_TMPL3_GenericIsExponentialInNesting(t *testing.T) {
	body := nested(64)
	start := time.Now()
	GuessBody(body, "application/json")
	if took := time.Since(start); took > 50*time.Millisecond {
		t.Errorf("TMPL3 GuessBody of a %d-byte body took %v", len(body), took.Round(time.Millisecond))
	}
	// Every shape of a body as large as a publish takes: in proportion to
	// its size (a few milliseconds here).
	for name, b := range map[string][]byte{"lists of five": listTree(5), "lists of two": listTree(2), "a long list": []byte("[" + strings.TrimSuffix(strings.Repeat("1,", 60000), ",") + "]")} {
		start := time.Now()
		GuessBody(b, "application/json")
		if took := time.Since(start); took > 100*time.Millisecond {
			t.Errorf("TMPL3 GuessBody of %s (%d bytes) took %v", name, len(b), took.Round(time.Millisecond))
		}
	}

	e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
	f, _, ok := Builtin("generic")
	if !ok {
		t.Fatal("no generic built-in")
	}
	inTime(t, "the generic template", func() (*Render, error) { return e.BeginAny(context.Background(), body, nil) },
		func(r *Render) (string, error) {
			out, err := r.File("generic", f, nil, "")
			if err != nil {
				return "", err
			}
			return out.Message, nil
		})
}

// listTree is lists of width lists, nested as deep as a body may be.
func listTree(width int) []byte {
	leaf := `{"title":"t","message":"` + strings.Repeat("m", 50) + `","status":"firing","id":1}`
	out := leaf
	for {
		parts := make([]string, width)
		for i := range parts {
			parts[i] = out
		}
		next := "[" + strings.Join(parts, ",") + "]"
		if len(next) > MaxBodyBytes {
			return []byte(out)
		}
		out = next
	}
}
