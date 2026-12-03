// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"regexp"
	"runtime/metrics"
	"strings"
	"testing"
	"time"
)

// The bounded functions give the answers of what they replace: regexp's own
// loops, reflect.DeepEqual, strings.Trim and strings.ToUpper/ToLower.

// randomPattern is a small regular expression over a, b, newlines and an
// accented letter, with the operators and the empty-width assertions that
// look at the character before a match.
func randomPattern(r *rand.Rand, depth int) string {
	atoms := []string{"a", "b", "é", `\n`, ".", "[ab]", "[^a]", `\w`, `\s`, "^", "$", `\b`, `\B`, `\A`, `\z`, "", "(?:)", `\x{FFFD}`}
	if depth <= 0 {
		return atoms[r.IntN(len(atoms))]
	}
	switch r.IntN(9) {
	case 0:
		return randomPattern(r, depth-1) + randomPattern(r, depth-1)
	case 1:
		return randomPattern(r, depth-1) + "|" + randomPattern(r, depth-1)
	case 2:
		return "(" + randomPattern(r, depth-1) + ")"
	case 3:
		return "(?P<n" + string(rune('a'+r.IntN(3))) + ">" + randomPattern(r, depth-1) + ")"
	case 4:
		return "(?:" + randomPattern(r, depth-1) + ")" + []string{"*", "+", "?", "*?", "+?", "{1,2}", "{0,1}?"}[r.IntN(7)]
	case 5:
		return []string{"(?m)", "(?s)", "(?i)", "(?U)", "(?ms)"}[r.IntN(5)] + randomPattern(r, depth-1)
	case 6:
		return `\Q` + []string{"a.", "b*", "(", ""}[r.IntN(4)] + []string{`\E`, ""}[r.IntN(2)]
	}
	return randomPattern(r, depth-1)
}

func randomText(r *rand.Rand) string {
	parts := []string{"a", "b", "é", "\n", " ", "\xff", "\xe2\x82", "€", "ab", "ba"}
	var b strings.Builder
	for range r.IntN(12) {
		b.WriteString(parts[r.IntN(len(parts))])
	}
	return b.String()
}

// compareRegex checks every regex function against regexp's own answer.
func compareRegex(t *testing.T, pattern, s, repl string) {
	t.Helper()
	re, err := regexp.Compile(pattern)
	if err != nil {
		return
	}
	var m *Meter
	p, err := m.compilePattern(pattern)
	if err != nil {
		return // over the bounds
	}
	var got [][]int
	p.all(s, -1, func(a []int) bool { got = append(got, append([]int(nil), a...)); return true })
	if want := re.FindAllStringSubmatchIndex(s, -1); !reflect.DeepEqual(got, want) {
		t.Fatalf("all %q on %q: got %v, want %v", pattern, s, got, want)
	}
	for _, n := range []int{-1, 0, 1, 2} {
		if got, want := m.findAll(p, s, n), re.FindAllString(s, n); !reflect.DeepEqual(got, want) {
			t.Fatalf("regexFindAll %q %q %d: got %#v, want %#v", pattern, s, n, got, want)
		}
		if got, want := m.splitBy(p, s, n), re.Split(s, n); !reflect.DeepEqual(got, want) {
			t.Fatalf("regexSplit %q %q %d: got %#v, want %#v", pattern, s, n, got, want)
		}
	}
	if got, want := p.first(s), re.FindString(s); got != want {
		t.Fatalf("regexFind %q %q: got %q, want %q", pattern, s, got, want)
	}
	if got, want := p.match(s), re.MatchString(s); got != want {
		t.Fatalf("regexMatch %q %q: got %v, want %v", pattern, s, got, want)
	}
	if replacedLength(p, s, repl, false) <= stringLimit {
		if got, want := m.replaceAll(p, s, repl, false), re.ReplaceAllString(s, repl); got != want {
			t.Fatalf("regexReplaceAll %q %q %q: got %q, want %q", pattern, s, repl, got, want)
		}
	}
	if got, want := m.replaceAll(p, s, repl, true), re.ReplaceAllLiteralString(s, repl); got != want {
		t.Fatalf("regexReplaceAllLiteral %q %q %q: got %q, want %q", pattern, s, repl, got, want)
	}
}

func TestRegexLikeGo(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		compareRegex(t, randomPattern(r, 3), randomText(r), []string{"", "x", "$1", "${na}", "$0$0", "[$2]"}[r.IntN(6)])
	}
	for _, c := range [][2]string{
		{`\bb`, "ab b"}, {`^`, "a\nb"}, {`(?m)^`, "a\nb\n"}, {`\B`, "ab ba"}, {`\Aa`, "aaa"}, {`a*`, "baaab"},
		{`\Qa)`, "a)a)"}, {`(?m)$`, "a\n\nb"}, {``, "é\xffa"}, {`\b`, "é a\xffb"}, {`(a)|b`, "abab"},
	} {
		compareRegex(t, c[0], c[1], "<$1>")
	}
}

// FuzzRegexLikeGo: the regex functions give regexp's answers for any
// pattern, text and replacement.
func FuzzRegexLikeGo(f *testing.F) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 50 {
		f.Add(randomPattern(r, 3), randomText(r), "$1")
	}
	f.Fuzz(func(t *testing.T, pattern, s, repl string) {
		if len(s) > 4096 || len(pattern) > 256 || len(repl) > 64 {
			return
		}
		compareRegex(t, pattern, s, repl)
	})
}

// A search runs through the deadline: one that would take seconds stops.
func TestRegexStopsAtTheDeadline(t *testing.T) {
	for _, c := range []struct{ name, pattern, s string }{
		{"one search, 5,000 instructions", `(?s).{999}.{999}.{999}.{999}.{990}Z`, strings.Repeat("a", 99_990)},
		{"every match reads to the end", `[^z]*z|a`, strings.Repeat("a", 99_990)},
		{"replace, same", `[^z]*z|a`, strings.Repeat("a", 50_000)},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		m := NewMeter(ctx, 4<<20)
		start := time.Now()
		err := catch(func() {
			fm := Map(m)
			switch c.name {
			case "replace, same":
				fm["regexReplaceAllLiteral"].(func(string, string, string) string)(c.pattern, c.s, "")
			case "every match reads to the end":
				fm["regexFindAll"].(func(string, string, int) []string)(c.pattern, c.s, -1)
			default:
				fm["regexMatch"].(func(string, string) bool)(c.pattern, c.s)
			}
		})
		took := time.Since(start)
		m.Close()
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || took > 100*time.Millisecond {
			t.Errorf("%s: %v after %v", c.name, err, took)
		}
	}
}

// catch runs fn and gives what it panicked with, as the template engine
// would see it.
func catch(fn func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
				return
			}
			err = errors.New(r.(string))
		}
	}()
	fn()
	return nil
}

// randomValue is a JSON-like value, with shared parts and, for maps, a
// chance of containing itself.
func randomValue(r *rand.Rand, depth int, pool *[]any) any {
	if len(*pool) > 0 && r.IntN(5) == 0 {
		return (*pool)[r.IntN(len(*pool))]
	}
	var v any
	switch k := r.IntN(10); {
	case depth <= 0 || k < 4:
		v = []any{nil, true, false, 1.0, 2.0, math.NaN(), 0.0, math.Copysign(0, -1), "a", "b", "", int64(1), 1}[r.IntN(13)]
	case k < 7:
		l := make([]any, r.IntN(4))
		for i := range l {
			l[i] = randomValue(r, depth-1, pool)
		}
		v = l
	default:
		d := map[string]any{}
		for range r.IntN(4) {
			d[[]string{"a", "b", "c"}[r.IntN(3)]] = randomValue(r, depth-1, pool)
		}
		if r.IntN(8) == 0 {
			d["self"] = d
		}
		v = d
	}
	*pool = append(*pool, v)
	return v
}

func TestDeepEqualLikeReflect(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	var m *Meter
	for range 50000 {
		var pool []any
		a, b := randomValue(r, 4, &pool), randomValue(r, 4, &pool)
		if r.IntN(3) == 0 {
			b = deepCopyJSON(a)
		}
		if got, want := m.deepEqual(a, b), reflect.DeepEqual(a, b); got != want {
			t.Fatalf("deepEqual(%v, %v) = %v, reflect.DeepEqual says %v", a, b, got, want)
		}
	}
	now := time.Now()
	for _, c := range [][2]any{
		{now, now}, {now, now.Add(0)}, {now.UTC(), now}, {[]int{1}, []int{1}}, {[]string{"a"}, []any{"a"}},
		{map[string]string{"a": "b"}, map[string]string{"a": "b"}}, {now.Location(), time.UTC},
	} {
		if got, want := m.deepEqual(c[0], c[1]), reflect.DeepEqual(c[0], c[1]); got != want {
			t.Errorf("deepEqual(%v, %v) = %v, reflect.DeepEqual says %v", c[0], c[1], got, want)
		}
	}
}

// deepCopyJSON copies a value that does not contain itself (else it is
// returned as is).
func deepCopyJSON(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

// FuzzDeepEqualLikeReflect: deepEqual, has, uniq and without give
// reflect.DeepEqual's answers for any two JSON values, also with parts
// shared.
func FuzzDeepEqualLikeReflect(f *testing.F) {
	f.Add(`{"a":[1,2,{"b":null}]}`, `{"a":[1,2,{"b":null}]}`)
	f.Add(`[1,"1",true,null]`, `[1,1,true,null]`)
	f.Add(`{"a":1,"b":2}`, `{"b":2,"a":1}`)
	f.Fuzz(func(t *testing.T, x, y string) {
		var a, b any
		if json.Unmarshal([]byte(x), &a) != nil || json.Unmarshal([]byte(y), &b) != nil {
			return
		}
		var m *Meter
		pairs := [][2]any{{a, b}, {[]any{a, a, b}, []any{a, b, b}}, {map[string]any{"x": a, "y": a}, map[string]any{"x": b, "y": a}}}
		for _, p := range pairs {
			if got, want := m.deepEqual(p[0], p[1]), reflect.DeepEqual(p[0], p[1]); got != want {
				t.Fatalf("deepEqual(%v, %v) = %v, reflect.DeepEqual says %v", p[0], p[1], got, want)
			}
		}
		list := []any{a, b, a, 1.0, "x", nil, b}
		if got, want := m.has(b, list), slicesContainsDeep(list, b); got != want {
			t.Fatalf("has: %v, want %v", got, want)
		}
		if got, want := m.uniq(list), uniqDeep(list); !reflect.DeepEqual(got, want) {
			t.Fatalf("uniq: %v, want %v", got, want)
		}
		if got, want := m.without(list, b, 1.0), withoutDeep(list, b, 1.0); !reflect.DeepEqual(got, want) {
			t.Fatalf("without: %v, want %v", got, want)
		}
	})
}

func slicesContainsDeep(l []any, v any) bool {
	for _, e := range l {
		if reflect.DeepEqual(v, e) {
			return true
		}
	}
	return false
}

func uniqDeep(l []any) []any {
	var out []any
	for _, e := range l {
		if !slicesContainsDeep(out, e) {
			out = append(out, e)
		}
	}
	return out
}

func withoutDeep(l []any, omit ...any) []any {
	out := []any{}
	for _, e := range l {
		if !slicesContainsDeep(omit, e) {
			out = append(out, e)
		}
	}
	return out
}

// has over many references to one large value stops: by its own bound, or
// at the deadline.
func TestHasIsBounded(t *testing.T) {
	var body any
	_ = json.Unmarshal([]byte(`{"items": [`+strings.TrimSuffix(strings.Repeat(`{"name": "item", "value": 12345, "tags": ["a", "b"]},`, 2400), ",")+`]}`), &body)
	other := deepCopyJSON(body).(map[string]any)
	other["items"].([]any)[2399].(map[string]any)["name"] = "other"
	haystack := make([]any, 10000)
	for i := range haystack {
		haystack[i] = body
	}
	var m *Meter
	start := time.Now()
	if err := catch(func() { m.has(other, haystack) }); !errors.Is(err, errCompareLimit) {
		t.Errorf("has without a meter: %v", err)
	}
	t.Logf("has stopped by its own bound after %v", time.Since(start))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	m = NewMeter(ctx, 4<<20)
	defer m.Close()
	start = time.Now()
	if err := catch(func() { m.has(other, haystack) }); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 60*time.Millisecond {
		t.Errorf("has under a 10 ms deadline: %v after %v", err, time.Since(start))
	}
}

func TestTrimAllLikeGo(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	var m *Meter
	for range 20000 {
		cut, s := randomText(r), randomText(r)+randomText(r)
		if got, want := m.trimAll(cut, s), strings.Trim(s, cut); got != want {
			t.Fatalf("trimAll(%q, %q) = %q, want %q", cut, s, got, want)
		}
	}
	// The cutset that cost seconds: linear now.
	cut := strings.Repeat("é", 30000) + "\xff"
	start := time.Now()
	if got := m.trimAll(cut, strings.Repeat("\xff", 20000)+"x"); got != "x" || time.Since(start) > 50*time.Millisecond {
		t.Errorf("trimAll: %q after %v", got, time.Since(start))
	}
}

func TestUpperLowerInPieces(t *testing.T) {
	m := NewMeter(context.Background(), 64<<20)
	s := strings.Repeat("aȿ\xffΣé€", 30000) // over textPiece, with multi-byte and invalid characters at every offset
	for i := range 7 {
		x := s[i:]
		if m.upper(x) != strings.ToUpper(x) || m.lower(x) != strings.ToLower(x) {
			t.Fatalf("upper or lower in pieces differs at offset %d", i)
		}
	}
}

// push writes into the room behind a list only when nothing else can see
// that room: every list keeps what it held.
func TestPushNeverChangesAList(t *testing.T) {
	m := NewMeter(context.Background(), 64<<20)
	a := m.push([]any{}, 1)
	b := m.push(a, 2)
	c := m.push(a, 3) // a again: must not change b
	d := m.push(b, 4)
	e := m.push(b, 5) // b again: must not change d
	want := map[string][]any{"a": {1}, "b": {1, 2}, "c": {1, 3}, "d": {1, 2, 4}, "e": {1, 2, 5}}
	for name, got := range map[string][]any{"a": a, "b": b, "c": c, "d": d, "e": e} {
		if !reflect.DeepEqual(got, want[name]) {
			t.Errorf("%s = %v, want %v", name, got, want[name])
		}
		if cap(got) != len(got) {
			t.Errorf("%s has room behind it a template could see: cap %d, len %d", name, cap(got), len(got))
		}
	}
	// A list built one push at a time shares one array (no copy each time).
	l := m.push([]any{}, 0)
	for i := range 999 {
		l = m.push(l, i+1)
	}
	if len(l) != 1000 || l[999] != 999 {
		t.Fatalf("built %v", l[len(l)-3:])
	}
	if got := m.Spent(); got > 100_000 {
		t.Errorf("1,000 pushes charged %d bytes", got)
	}
}

// Charge counts copies: a text equal to an argument but not the argument's
// memory, a list copied from another. A list costs its elements' size on
// the build that runs: an interface is two words, 16 bytes on 64 bits and 8
// on 32 (linux/arm/v7, and the GOARCH=386 run in CI).
func TestChargeCountsCopies(t *testing.T) {
	m := NewMeter(context.Background(), 64<<20)
	big := strings.Repeat("x", 100_000)
	arg := []reflect.Value{reflect.ValueOf(big)}
	copied := strings.Clone(big)
	list := 1000 * int64(reflect.TypeFor[any]().Size())
	for _, c := range []struct {
		name   string
		result any
		args   []reflect.Value
		min    int64
		max    int64
	}{
		{"the argument itself", big, arg, 0, 0},
		{"part of the argument", big[10:500], arg, 0, 0},
		{"a copy equal to it", copied, arg, 100_000, 100_100},
		{"a list copied", make([]any, 1000), []reflect.Value{reflect.ValueOf(make([]any, 1000))}, list, list + 100},
		{"a dict", map[string]any{"a": 1, "b": 2}, nil, 128, 300},
		{"an accessor", big, nil, 16, 16},
	} {
		before := m.Spent()
		name := "x"
		if c.name == "an accessor" {
			name = "index"
		}
		if err := m.Charge(name, c.args, reflect.ValueOf(c.result)); err != nil {
			t.Fatal(err)
		}
		if got := m.Spent() - before; got < c.min || got > c.max {
			t.Errorf("%s: charged %d, want %d to %d", c.name, got, c.min, c.max)
		}
	}
	// The same copy handed back again is not charged twice.
	before := m.Spent()
	_ = m.Charge("x", arg, reflect.ValueOf(copied))
	if got := m.Spent() - before; got != 16 {
		t.Errorf("seen again: charged %d", got)
	}
}

func TestFromJSONIsBounded(t *testing.T) {
	var m *Meter
	if err := catch(func() { m.fromJSON("[" + strings.Repeat("1,", fromJSONValues) + "1]") }); !errors.Is(err, errTooManyValues) {
		t.Errorf("too many values: %v", err)
	}
	if v := m.fromJSON(`{"a":[1,2]}`); !reflect.DeepEqual(v, map[string]any{"a": []any{1.0, 2.0}}) {
		t.Errorf("fromJSON: %v", v)
	}
	// What it decodes counts against the budget, all of it.
	m = NewMeter(context.Background(), 1<<20)
	if err := catch(func() { m.fromJSON("[" + strings.TrimSuffix(strings.Repeat("{},", 30000), ",") + "]") }); !errors.Is(err, ErrBudget) {
		t.Errorf("30,000 dicts in 1 MB: %v", err)
	}
}

func TestPrintfIsBounded(t *testing.T) {
	var m *Meter
	args := make([]any, 2000)
	for i := range args {
		args[i] = 1
	}
	if _, err := m.guardedPrintf(strings.Repeat("%999d", 2000), args...); !errors.Is(err, errPrintfTooLarge) {
		t.Errorf("2,000 widths of 999: %v", err)
	}
	if out, err := m.guardedPrintf("%999d", 1); err != nil || len(out) != 999 {
		t.Errorf("one width of 999: %d %v", len(out), err)
	}
}

// untilStep, and seq, which counts with it, stop at the end of int's range:
// the step past the largest int wrapped to the smallest and counted on
// without end, gigabytes in one call that the deadline and the budget do not
// see. Each call here did; each is watched, so that one that runs away again
// ends the test binary at 64 MB, not at the machine's memory.
func TestUntilStepStopsAtTheEndOfInt(t *testing.T) {
	half := math.MaxInt/2 + 1 // 2^62; 2^30 on 32 bits
	for _, c := range []struct {
		name string
		call func() any
		want any
	}{
		{"up to the largest int", func() any { return untilStep(0, math.MaxInt, half) }, []int{0, half}},
		{"down to the smallest", func() any { return untilStep(0, math.MinInt+1, -half-1) }, []int{0, -half - 1}},
		{"seq up to the largest", func() any { return seq(0, half, math.MaxInt-1) }, fmt.Sprint(0, " ", half)},
	} {
		done := make(chan any, 1)
		go func() { done <- c.call() }()
		heap := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		metrics.Read(heap)
		base := heap[0].Value.Uint64()
		for wait := true; wait; {
			select {
			case got := <-done:
				if fmt.Sprint(got) != fmt.Sprint(c.want) {
					t.Errorf("%s: %v, want %v", c.name, got, c.want)
				}
				wait = false
			case <-time.After(time.Millisecond):
				if metrics.Read(heap); heap[0].Value.Uint64() > base+64<<20 {
					panic(c.name + ": untilStep counts on without end")
				}
			}
		}
	}
}
