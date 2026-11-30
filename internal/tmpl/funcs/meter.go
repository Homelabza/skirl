// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"
	"time"
	"unsafe"
)

// A Meter is one publish's limits as its template functions meet them
// (docs/help/templates.md#limits): the deadline, which every loop over a
// value checks as it goes, and the memory budget, which everything a call
// makes is counted against, before it is made where its size is known in
// advance. Map(m) gives the functions bound to m. A nil Meter has neither
// (the reference page's examples, the functions' own tests); each function's
// own bounds still hold.
type Meter struct {
	ctx    context.Context
	stop   atomic.Bool
	unhook func() bool
	// deadline is ctx's, read from the clock every so often as well: the
	// context's timer can fire late on a busy machine (until the scheduler
	// next preempts a goroutine, some 10 ms).
	deadline time.Time
	checks   int
	budget   int64
	spent    int64
	// seen is the most a result at an address has been charged, for
	// results of memoFrom bytes or more and every dict: a value handed back
	// again (a dict after set, a list after an append in place) is charged
	// only what it grew by. Two values alive at once never start at the same
	// address, so the sum of these is at least what is alive.
	seen map[seen]int64
	// lists are the arrays push made, by their start, each with the part of
	// it handed out: the next push onto a list that ends where the handed-out
	// part ends writes into the room behind it instead of copying (no list a
	// template holds can see that room: push hands out lists whose capacity
	// is their length).
	lists map[unsafe.Pointer][]any
}

type seen struct {
	kind reflect.Kind
	addr uintptr
}

// MaxValueBytes bounds one text a function makes, whatever the budget left.
// Every function's work is at most linear in the texts it is given, so this
// also bounds how long one call can take.
const MaxValueBytes = 1 << 20

// memoFrom is the size from which a result's address is remembered.
const memoFrom = 256

// NewMeter is a meter for a publish whose renders end with ctx, and whose
// functions may make budget bytes in all. Close it when the publish is done.
func NewMeter(ctx context.Context, budget int64) *Meter {
	m := &Meter{ctx: ctx, budget: budget}
	if ctx.Done() != nil {
		m.unhook = context.AfterFunc(ctx, func() { m.stop.Store(true) })
	}
	m.deadline, _ = ctx.Deadline()
	return m
}

// Close stops watching the meter's context.
func (m *Meter) Close() {
	if m != nil && m.unhook != nil {
		m.unhook()
	}
}

// Spent is what the publish's functions have made so far, in bytes.
func (m *Meter) Spent() int64 {
	if m == nil {
		return 0
	}
	return m.spent
}

// check ends the call once the render's time is up: the template engine
// turns the panic into the render's error, the context's (40055 for the
// deadline). Every loop over a value a template gave calls it.
func (m *Meter) check() {
	if m == nil {
		return
	}
	if m.stop.Load() {
		if err := m.ctx.Err(); err != nil {
			panic(err)
		}
		panic(context.DeadlineExceeded)
	}
	if m.checks++; m.checks&63 == 0 && !m.deadline.IsZero() && time.Now().After(m.deadline) {
		m.stop.Store(true)
		panic(context.DeadlineExceeded)
	}
}

// Check is check for a function of the template engine's own (tmpl's eq):
// it panics with the context's error once the time is up, which the engine
// turns into the render's error. Call it only from a template function.
func (m *Meter) Check() { m.check() }

// Stopped reports whether the meter's time is up.
func (m *Meter) Stopped() bool { return m != nil && m.stop.Load() }

// ErrBudget is a publish whose functions made more than its budget.
var ErrBudget = errors.New("the template built more than its memory budget")

func (m *Meter) over() error {
	return fmt.Errorf("%w (%d MB)", ErrBudget, m.budget>>20)
}

// errValueTooLarge is a text over MaxValueBytes.
var errValueTooLarge = fmt.Errorf("the template would make a text over %d MB", MaxValueBytes>>20)

// LimitReason is the fixed text of the function limit in err's chain, when
// one stopped a call (ErrBudget is the engine's to say, with its size):
// Skirl's own words, never the template's, so a sender who may not read the
// template may be told it (tmpl.Error.Public, SEC1 TMPL4).
func LimitReason(err error) (string, bool) {
	for _, l := range []error{errValueTooLarge, errPrintfDirective, errPrintfList, errPrintfTooLarge, errTooManyValues,
		errCompareLimit, errCompareDepth, errCyclic, errTooDeep, errTooLarge} {
		if errors.Is(err, l) {
			return l.Error(), true
		}
	}
	return "", false
}

// reserve fails the call, before anything is made, when n more bytes would
// not fit the budget. What the call then makes is charged when it returns.
func (m *Meter) reserve(n int64) {
	if m != nil && n > 0 && m.spent+n > m.budget {
		panic(m.over())
	}
}

// reserveText is reserve for a text of n bytes, which also may not be larger
// than MaxValueBytes.
func (m *Meter) reserveText(n int64) {
	if n > MaxValueBytes {
		panic(errValueTooLarge)
	}
	m.reserve(n)
}

// add charges n bytes a call made that its result does not show (the values
// inside a list fromJSON decoded, the room push keeps behind a list).
func (m *Meter) add(n int64) {
	if m == nil {
		return
	}
	m.spent += n
	if m.spent > m.budget {
		panic(m.over())
	}
}

// Keep counts n bytes the publish keeps (a part's rendered text), and fails
// once the budget is spent.
func (m *Meter) Keep(n int64) error {
	if m == nil {
		return nil
	}
	m.spent += n
	if m.spent > m.budget {
		return m.over()
	}
	return nil
}

// accessors give back a value they were given, or one inside it: nothing new.
var accessors = map[string]bool{
	"index": true, "first": true, "mustFirst": true, "last": true, "mustLast": true, "get": true, "dig": true,
	"default": true, "coalesce": true, "ternary": true,
}

// Charge is the template engine's ResultCheck: it counts a call's result
// against the budget, and fails the render once the budget is spent.
//
// A text costs its length, unless it lies inside a text it was given (trim,
// substr, a value passed through); a list its capacity times its element
// size, unless it lies inside a list it was given (slice); a dict 64 bytes
// an entry, counted again only as it grows. Values the result holds but does
// not show (fromJSON's nested values, chunk's lists) the function charges
// itself (add).
func (m *Meter) Charge(name string, args []reflect.Value, v reflect.Value) error {
	if m == nil {
		return nil
	}
	m.spent += m.cost(name, args, v)
	if m.spent > m.budget {
		return m.over()
	}
	if v = deref(v); v.IsValid() && v.Kind() == reflect.String && v.Len() > MaxValueBytes {
		return errValueTooLarge
	}
	return nil
}

func (m *Meter) cost(name string, args []reflect.Value, v reflect.Value) int64 {
	if accessors[name] {
		return 16
	}
	v = deref(v)
	if !v.IsValid() {
		return 8
	}
	switch v.Kind() {
	case reflect.String:
		n := int64(v.Len())
		if n == 0 {
			return 0
		}
		p := unsafe.Pointer(unsafe.StringData(v.String())) //nolint:gosec // G103: the text's address, only compared, never dereferenced
		if insideArgs(p, n, args) {
			return 0
		}
		return m.fresh(reflect.String, p, n) + 16
	case reflect.Slice:
		n := int64(v.Cap()) * elemSize(v)
		if n == 0 {
			return 24
		}
		p := v.UnsafePointer()
		if insideArgs(p, n, args) {
			return 0
		}
		return m.fresh(reflect.Slice, p, n) + 24
	case reflect.Map:
		return m.dictSize(v) + 16
	}
	return 16
}

// fresh is the cost of n bytes at p that no argument holds: n, or for a
// value seen there before, only what it grew by.
func (m *Meter) fresh(k reflect.Kind, p unsafe.Pointer, n int64) int64 {
	if n < memoFrom {
		return n
	}
	return m.grown(seen{k, uintptr(p)}, n)
}

func (m *Meter) grown(key seen, n int64) int64 {
	prev, ok := m.seen[key]
	switch {
	case !ok:
		if m.seen == nil {
			m.seen = map[seen]int64{}
		}
		m.seen[key] = n
		return n + 48 // and the entry that remembers it
	case n > prev:
		m.seen[key] = n
		return n - prev
	}
	return 0
}

// dictSize is what a dict costs that was not charged before: 64 bytes an
// entry, counted again only as it grows (set adds one entry each time).
func (m *Meter) dictSize(v reflect.Value) int64 {
	return m.grown(seen{reflect.Map, uintptr(v.UnsafePointer())}, int64(v.Len())*64)
}

// insideArgs reports whether the n bytes at p lie inside a text or a list's
// array among args: the result shares their memory.
func insideArgs(p unsafe.Pointer, n int64, args []reflect.Value) bool {
	start := uintptr(p)
	end := start + uintptr(n) //nolint:gosec // G115: n is a value's size, not negative
	for _, a := range args {
		a = deref(a)
		var q uintptr
		var l int64
		switch {
		case !a.IsValid():
			continue
		case a.Kind() == reflect.String:
			q, l = uintptr(unsafe.Pointer(unsafe.StringData(a.String()))), int64(a.Len()) //nolint:gosec // G103: as above
		case a.Kind() == reflect.Slice:
			q, l = uintptr(a.UnsafePointer()), int64(a.Cap())*elemSize(a)
		default:
			continue
		}
		if l > 0 && start >= q && end <= q+uintptr(l) {
			return true
		}
	}
	return false
}

func deref(v reflect.Value) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer) {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

// elemSize is a list's element size in bytes (a few words at most).
func elemSize(v reflect.Value) int64 {
	return int64(v.Type().Elem().Size()) //nolint:gosec // G115: an element's size is a few words
}

// nestedSize is what a decoded JSON value holds in memory below its top
// level (which Charge counts when it is returned), as Charge counts it. It
// checks the deadline as it goes.
func (m *Meter) nestedSize(v any) int64 {
	if m == nil {
		return 0
	}
	n := 0
	var walk func(v any, top bool) int64
	walk = func(v any, top bool) int64 {
		if n++; n&1023 == 0 {
			m.check()
		}
		own := func(size int64) int64 {
			if top {
				return 0
			}
			return size
		}
		switch v := v.(type) {
		case string:
			return own(int64(len(v)) + 16)
		case []any:
			size := own(int64(cap(v))*16 + 24)
			for _, e := range v {
				size += walk(e, false)
			}
			return size
		case map[string]any:
			size := own(int64(len(v))*64 + 48)
			for k, e := range v {
				size += int64(len(k)) + walk(e, false)
			}
			return size
		}
		return own(16)
	}
	return walk(v, true)
}
