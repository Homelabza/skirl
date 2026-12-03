// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/tmpl/gotext"
)

// ntfySignatures is ntfy v2.38.2's function set: every name with the Go
// type of its function. Templates pass arguments by these types (a JSON
// number is a float64, which an int parameter refuses), so a changed type
// changes what renders.
const ntfySignatures = `
add func(...any) int64
add1 func(any) int64
adler32sum func(string) string
ago func(any) string
all func(...any) bool
any func(...any) bool
append func(any, any) []any
atoi func(string) int
b32dec func(string) string
b32enc func(string) string
b64dec func(string) string
b64enc func(string) string
base func(string) string
biggest func(any, ...any) int64
cat func(...any) string
ceil func(any) float64
chunk func(int, any) [][]any
clean func(string) string
coalesce func(...any) any
compact func(any) []any
concat func(...any) any
contains func(string, string) bool
date func(string, any) string
dateInZone func(string, any, string) string
dateModify func(string, time.Time) time.Time
deepEqual func(any, any) bool
default func(any, ...any) any
dict func(...any) map[string]any
dig func(...any) (any, error)
dir func(string) string
div func(any, any) int64
duration func(any) string
durationRound func(any) string
empty func(any) bool
ext func(string) string
fail func(string) (string, error)
first func(any) any
floor func(any) float64
fromJSON func(string) any
get func(map[string]any, string) any
has func(any, any) bool
hasKey func(map[string]any, string) bool
hasPrefix func(string, string) bool
hasSuffix func(string, string) bool
htmlDate func(any) string
htmlDateInZone func(any, string) string
indent func(int, string) string
initial func(any) []any
isAbs func(string) bool
join func(string, any) string
keys func(...map[string]any) []string
kindIs func(string, any) bool
kindOf func(any) string
last func(any) any
list func(...any) []any
lower func(string) string
max func(any, ...any) int64
maxf func(any, ...any) float64
min func(any, ...any) int64
minf func(any, ...any) float64
mod func(any, any) int64
mul func(any, ...any) int64
mustAppend func(any, any) ([]any, error)
mustChunk func(int, any) ([][]any, error)
mustCompact func(any) ([]any, error)
mustDateModify func(string, time.Time) (time.Time, error)
mustFirst func(any) (any, error)
mustFromJSON func(string) (any, error)
mustHas func(any, any) (bool, error)
mustInitial func(any) ([]any, error)
mustLast func(any) (any, error)
mustPrepend func(any, any) ([]any, error)
mustPush func(any, any) ([]any, error)
mustRegexFind func(string, string) (string, error)
mustRegexFindAll func(string, string, int) ([]string, error)
mustRegexMatch func(string, string) (bool, error)
mustRegexReplaceAll func(string, string, string) (string, error)
mustRegexReplaceAllLiteral func(string, string, string) (string, error)
mustRegexSplit func(string, string, int) ([]string, error)
mustRest func(any) ([]any, error)
mustReverse func(any) ([]any, error)
mustSlice func(any, ...any) (any, error)
mustToDate func(string, string) (time.Time, error)
mustToJSON func(any) (string, error)
mustToPrettyJSON func(any) (string, error)
mustToRawJSON func(any) (string, error)
mustUniq func(any) ([]any, error)
mustWithout func(any, ...any) ([]any, error)
nindent func(int, string) string
now func() time.Time
omit func(map[string]any, ...string) map[string]any
osBase func(string) string
osClean func(string) string
osDir func(string) string
osExt func(string) string
osIsAbs func(string) bool
pick func(map[string]any, ...string) map[string]any
pluck func(string, ...map[string]any) []any
plural func(string, string, int) string
prepend func(any, any) []any
print func(...any) (string, error)
printf func(string, ...any) (string, error)
println func(...any) (string, error)
push func(any, any) []any
quote func(...any) string
randInt func(int, int) int
regexFind func(string, string) string
regexFindAll func(string, string, int) []string
regexMatch func(string, string) bool
regexQuoteMeta func(string) string
regexReplaceAll func(string, string, string) string
regexReplaceAllLiteral func(string, string, string) string
regexSplit func(string, string, int) []string
repeat func(int, string) string
replace func(string, string, string) string
rest func(any) []any
reverse func(any) []any
round func(any, int, ...float64) float64
seq func(...int) string
set func(map[string]any, string, any) map[string]any
sha1sum func(string) string
sha256sum func(string) string
sha512sum func(string) string
slice func(any, ...any) any
sortAlpha func(any) []string
split func(string, string) map[string]string
splitList func(string, string) []string
splitn func(string, int, string) map[string]string
squote func(...any) string
sub func(any, any) int64
substr func(int, int, string) string
ternary func(any, any, bool) any
title func(string) string
toDate func(string, string) time.Time
toDecimal func(any) int64
toJSON func(any) string
toPrettyJSON func(any) string
toRawJSON func(any) string
toString func(any) string
toStrings func(any) []string
trim func(string) string
trimAll func(string, string) string
trimPrefix func(string, string) string
trimSuffix func(string, string) string
trunc func(int, string) string
tuple func(...any) []any
typeIs func(string, any) bool
typeIsLike func(string, any) bool
typeOf func(any) string
uniq func(any) []any
unixEpoch func(time.Time) string
unset func(map[string]any, string) map[string]any
until func(int) []int
untilStep func(int, int, int) []int
upper func(string) string
urlJoin func(map[string]any) string
urlParse func(string) map[string]any
values func(map[string]any) []any
without func(any, ...any) []any
`

func TestMapMatchesNtfy(t *testing.T) {
	m := Map(nil)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(ntfySignatures), "\n") {
		name, sig, _ := strings.Cut(line, " ")
		want[name] = sig
	}
	if len(want) != 159 {
		t.Fatalf("signature list has %d names", len(want))
	}
	for name, sig := range want {
		fn, ok := m[name]
		if !ok {
			t.Errorf("%s is missing", name)
			continue
		}
		if got := strings.ReplaceAll(reflect.TypeOf(fn).String(), "interface {}", "any"); got != sig {
			t.Errorf("%s is %s, want %s", name, got, sig)
		}
	}
	for name := range m {
		if _, ok := want[name]; !ok {
			t.Errorf("%s is not one of ntfy's functions", name)
		}
	}
}

func TestCheckPrintable(t *testing.T) {
	self := map[string]any{}
	self["self"] = self
	viaList := map[string]any{}
	viaList["l"] = []any{1, viaList}
	type node struct{ next *node }
	ring := &node{}
	ring.next = ring
	shared := []any{"x"}
	nested := any(1)
	for range 100 {
		nested = []any{nested}
	}
	big := strings.Repeat("a", printableBudget/4)
	doubling := []any{strings.Repeat("y", 100)}
	for range 20 {
		doubling = []any{doubling, doubling}
	}
	tests := []struct {
		name   string
		values []any
		want   error
	}{
		{"scalars", []any{nil, 1, "s", true, 1.5, []any{}, map[string]any{}}, nil},
		{"self", []any{self}, errCyclic},
		{"cycle through a list", []any{viaList}, errCyclic},
		{"pointer cycle", []any{ring}, errCyclic},
		{"shared is not a cycle", []any{map[string]any{"a": shared, "b": shared}}, nil},
		{"depth 100", []any{nested}, nil},
		{"depth 101", []any{[]any{nested}}, errTooDeep},
		{"budget shared by values", []any{big, big, big}, nil},
		{"budget exceeded", []any{big, big, big, big}, errTooLarge},
		{"shared values charged per reference", []any{doubling}, errTooLarge},
		{"numbers charged", []any{make([]int, printableBudget/(1+printableScalar))}, nil},
		{"numbers over", []any{make([]int, printableBudget/(1+printableScalar)+1)}, errTooLarge},
	}
	for _, tt := range tests {
		if err := CheckPrintable(tt.values...); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
	}
}

func TestPrintfFormatAllowed(t *testing.T) {
	for format, want := range map[string]bool{
		"":                true,
		"plain":           true,
		"%d %s %v":        true,
		"%%":              true,
		"100%% done":      true,
		"%%%d":            true,
		"%-+# 0999.999f":  true,
		"%0000999d":       true,
		"%.d":             true,
		"%5.f":            true,
		"%1000d":          false,
		"%.1000f":         false,
		"%00001000d":      false,
		"%*d":             false,
		"%.*f":            false,
		"%[1]d":           false,
		"%p":              false,
		"%w":              false,
		"%z":              false,
		"%":               false,
		"x%":              false,
		"%5%":             false,
		"%-":              false,
		"%9.9.9f":         false,
		"%\xff":           false,
		"%d%":             false,
		"%v%v%v%v%v%v%v%": false,
	} {
		if got := printfFormatAllowed(format); got != want {
			t.Errorf("%q: got %v, want %v", format, got, want)
		}
	}
}

func TestGuardedPrintf(t *testing.T) {
	if _, err := (*Meter)(nil).guardedPrintf("%v", []any{1}); !errors.Is(err, errPrintfList) {
		t.Errorf("list: %v", err)
	}
	if _, err := (*Meter)(nil).guardedPrintf("%v", map[string]any{}); !errors.Is(err, errPrintfList) {
		t.Errorf("dict: %v", err)
	}
	if _, err := (*Meter)(nil).guardedPrintf("%999999d", 1); !errors.Is(err, errPrintfDirective) {
		t.Errorf("width: %v", err)
	}
	if out, err := (*Meter)(nil).guardedPrintf("%05.1f|%-3s|%x", 3.14159, "a", 255); err != nil || out != "003.1|a  |ff" {
		t.Errorf("got %q, %v", out, err)
	}
}

// Every function treats a gotext.WideInt as an int: a 32-bit build gives
// one for a number written in a template that is an int on 64 bits
// (tmpl's TestNumbersBeyond32BitsRenderAsOn64Bits renders them). Each
// function is called with a number as an int and as a WideInt in each of
// its arguments that takes any value, its other such arguments the same
// number, a list of it, add's int64 of it or a list of that; the results
// must be the same but for the type's name in a refusal. And no function
// takes an unsigned integer, which text/template sets from a number written
// in the template keeping its low bits (evalUnsignedInteger; a signed one
// is held to its range).
func TestWideIntIsAnInt(t *testing.T) {
	m := NewMeter(context.Background(), 64<<20)
	defer m.Close()
	fm := Map(m)
	numbers := []int64{5, 1_700_000_000}
	if math.MaxInt > math.MaxInt32 {
		numbers = append(numbers, 3_600_000_000_000)
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	plain := func(typ reflect.Type) reflect.Value { // an argument that is not the number
		switch typ.Kind() {
		case reflect.String:
			return reflect.ValueOf("2006 %v")
		case reflect.Int:
			return reflect.ValueOf(1)
		case reflect.Bool:
			return reflect.ValueOf(true)
		case reflect.Float64:
			return reflect.ValueOf(0.5)
		case reflect.Map:
			return reflect.ValueOf(map[string]any{"a": 1})
		}
		if typ == reflect.TypeOf(at) {
			return reflect.ValueOf(at)
		}
		return reflect.Zero(typ)
	}
	// A refusal names a value's type or kind: a WideInt's says gotext.WideInt
	// or int64 where an int's says int.
	named := strings.NewReplacer("gotext.WideInt", "int", "type int64", "type int", "but int64", "but int")
	call := func(f reflect.Value, args []reflect.Value) (out string) {
		defer func() {
			if r := recover(); r != nil {
				out = "panic: " + named.Replace(fmt.Sprint(r))
			}
		}()
		for _, v := range f.Call(args) {
			if err, ok := v.Interface().(error); ok {
				out += named.Replace(err.Error()) + "|"
			} else {
				out += fmt.Sprintf("%v|", v)
			}
		}
		return out
	}
	others := []func(x any, n int64) any{
		func(x any, _ int64) any { return x },
		func(x any, _ int64) any { return []any{x} },
		func(_ any, n int64) any { return n },
		func(_ any, n int64) any { return []any{n} },
	}
	for _, name := range slices.Sorted(maps.Keys(fm)) {
		f := reflect.ValueOf(fm[name])
		ft := f.Type()
		in := func(i int) reflect.Type {
			if ft.IsVariadic() && i == ft.NumIn()-1 {
				return ft.In(i).Elem()
			}
			return ft.In(i)
		}
		for i := range ft.NumIn() {
			switch in(i).Kind() {
			case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
				t.Errorf("%s takes a %s", name, in(i))
			}
		}
		if name == "now" || name == "randInt" {
			continue
		}
		args := func(slot int, x any, n int64, other func(any, int64) any) []reflect.Value {
			var a []reflect.Value
			for i := range ft.NumIn() {
				v := plain(in(i))
				if in(i).Kind() == reflect.Interface {
					v = reflect.ValueOf(other(x, n))
					if i == slot {
						v = reflect.ValueOf(x)
					}
				}
				a = append(a, v)
			}
			return a
		}
		for slot := range ft.NumIn() {
			if in(slot).Kind() != reflect.Interface {
				continue
			}
			for _, n := range numbers {
				for _, other := range others {
					for try := 0; ; try++ {
						asInt := call(f, args(slot, int(n), n, other))
						asWide := call(f, args(slot, gotext.WideInt(n), n, other))
						if asInt == asWide || name == "ago" && try == 0 { // ago reads the clock: once more if a second ticked between
							if asInt == asWide {
								break
							}
							continue
						}
						t.Errorf("%s, argument %d, %d: an int gives %.80q, a WideInt %.80q", name, slot, n, asInt, asWide)
						break
					}
				}
			}
		}
	}
}
