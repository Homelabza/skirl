// SPDX-License-Identifier: MIT

// Ported from Masterminds/sprig v3.3.0: list.go. Changed for Skirl: bounds on
// list sizes and element comparisons, compact and uniq return nil when empty,
// concat an empty list rather than nil, lower-case error texts; the
// functions run on a Meter (meter.go), so each checks the deadline as it
// goes and counts what it makes; has, without and uniq compare with a
// bounded reflect.DeepEqual (equal.go), and uniq and without find texts,
// numbers and bools through a set; push writes into the room behind a list
// it made instead of copying it, when no other list can see that room.
//
// Copyright (C) 2013-2020 Masterminds

package funcs

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"unsafe"
)

func list(v ...any) []any {
	return v
}

// listValue returns list as a reflect.Value if it is a slice or an array, and
// otherwise an error naming op. A nil list fails the call, as in Sprig.
func listValue(list any, op string) (reflect.Value, error) {
	switch k := reflect.TypeOf(list).Kind(); k {
	case reflect.Slice, reflect.Array:
		return reflect.ValueOf(list), nil
	default:
		return reflect.Value{}, fmt.Errorf("%s type %s", op, k)
	}
}

// elems copies the elements of l from i to j into a new []any.
func (m *Meter) elems(l reflect.Value, i, j int) []any {
	m.reserve(int64(j-i) * 16)
	out := make([]any, j-i)
	for k := i; k < j; k++ {
		if k&1023 == 0 {
			m.check()
		}
		out[k-i] = l.Index(k).Interface()
	}
	return out
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func (m *Meter) push(list any, v any) []any { return must(m.mustPush(list, v)) }

// mustPush returns list with v appended, never changing list itself: a new
// list with room behind it, or, when list is one push made and nothing has
// been pushed onto it yet, list's own array with v in the room behind (no
// list a template holds can see that room, since every list push hands out
// has no capacity beyond its length). Building a list one push at a time
// so costs what the list holds, not the square of it.
func (m *Meter) mustPush(list any, v any) ([]any, error) {
	l, err := listValue(list, "cannot push on")
	if err != nil {
		return nil, err
	}
	n := l.Len()
	var base unsafe.Pointer
	if s, ok := list.([]any); ok && m != nil && len(s) > 0 {
		base = unsafe.Pointer(unsafe.SliceData(s)) //nolint:gosec // G103: the array's address, only compared, never dereferenced
		if full, ok := m.lists[base]; ok && len(full) == len(s) {
			if len(full) < cap(full) {
				full = append(full, v) // into the room: no allocation
				m.lists[base] = full
				return full[:len(full):len(full)], nil
			}
			delete(m.lists, base) // full: the copy below takes its place
		}
	}
	room := 2 * (n + 1)
	if n >= 256 {
		room = n + 1 + (n+1)/4 + 192
	}
	if m == nil {
		room = n + 1
	}
	m.reserve(int64(room) * 16)
	full := make([]any, n+1, room)
	for i := range n {
		if i&1023 == 0 {
			m.check()
		}
		full[i] = l.Index(i).Interface()
	}
	full[n] = v
	if m != nil {
		if m.lists == nil {
			m.lists = map[unsafe.Pointer][]any{}
		}
		m.lists[unsafe.Pointer(unsafe.SliceData(full))] = full //nolint:gosec // G103: as above
		m.add(int64(room-n-1)*16 + 48)                         // the room, and the entry that remembers it
	}
	return full[: n+1 : n+1], nil
}

func (m *Meter) prepend(list any, v any) []any { return must(m.mustPrepend(list, v)) }

// mustPrepend returns a copy of list with v in front.
func (m *Meter) mustPrepend(list any, v any) ([]any, error) {
	l, err := listValue(list, "cannot prepend on")
	if err != nil {
		return nil, err
	}
	return append([]any{v}, m.elems(l, 0, l.Len())...), nil
}

func (m *Meter) chunk(size int, list any) [][]any { return must(m.mustChunk(size, list)) }

// mustChunk splits list into lists of size elements, the last one shorter if
// need be; at most 10,000 of them.
func (m *Meter) mustChunk(size int, list any) ([][]any, error) {
	l, err := listValue(list, "cannot chunk")
	if err != nil {
		return nil, err
	}
	n := l.Len()
	count := int(math.Floor(float64(n-1)/float64(size)) + 1)
	if count > sliceLimit {
		return nil, fmt.Errorf("number of chunks %d exceeds maximum limit of %d", count, sliceLimit)
	}
	m.reserve(int64(count)*24 + int64(n)*16)
	out := make([][]any, count)
	for i := range count {
		clen := size
		if i == count-1 {
			clen = int(math.Floor(math.Mod(float64(n), float64(size))))
			if clen == 0 {
				clen = size
			}
		}
		out[i] = m.elems(l, i*size, i*size+clen)
		m.add(int64(clen)*16 + 24) // the chunk's own list, which the result does not show
	}
	return out, nil
}

func last(list any) any { return must(mustLast(list)) }

// mustLast returns the last element of list, nil if it is empty.
func mustLast(list any) (any, error) {
	l, err := listValue(list, "cannot find last on")
	if err != nil || l.Len() == 0 {
		return nil, err
	}
	return l.Index(l.Len() - 1).Interface(), nil
}

func first(list any) any { return must(mustFirst(list)) }

// mustFirst returns the first element of list, nil if it is empty.
func mustFirst(list any) (any, error) {
	l, err := listValue(list, "cannot find first on")
	if err != nil || l.Len() == 0 {
		return nil, err
	}
	return l.Index(0).Interface(), nil
}

func (m *Meter) rest(list any) []any { return must(m.mustRest(list)) }

// mustRest returns all elements of list but the first, nil if it is empty.
func (m *Meter) mustRest(list any) ([]any, error) {
	l, err := listValue(list, "cannot find rest on")
	if err != nil || l.Len() == 0 {
		return nil, err
	}
	return m.elems(l, 1, l.Len()), nil
}

func (m *Meter) initial(list any) []any { return must(m.mustInitial(list)) }

// mustInitial returns all elements of list but the last, nil if it is empty.
func (m *Meter) mustInitial(list any) ([]any, error) {
	l, err := listValue(list, "cannot find initial on")
	if err != nil || l.Len() == 0 {
		return nil, err
	}
	return m.elems(l, 0, l.Len()-1), nil
}

// sortAlpha sorts the elements of a list, as strslice makes them; anything
// else becomes a one-element list. (A list of texts is sorted in place, as
// in Sprig.)
func (m *Meter) sortAlpha(list any) []string {
	switch reflect.Indirect(reflect.ValueOf(list)).Kind() {
	case reflect.Slice, reflect.Array:
		s := m.strslice(list)
		n := 0
		slices.SortFunc(s, func(a, b string) int {
			if n++; n&1023 == 0 {
				m.check()
			}
			return strings.Compare(a, b)
		})
		return s
	}
	return []string{m.strval(list)}
}

func (m *Meter) reverse(v any) []any { return must(m.mustReverse(v)) }

// mustReverse returns a reversed copy of v.
func (m *Meter) mustReverse(v any) ([]any, error) {
	l, err := listValue(v, "cannot find reverse on")
	if err != nil {
		return nil, err
	}
	out := m.elems(l, 0, l.Len())
	slices.Reverse(out)
	return out, nil
}

func (m *Meter) compact(list any) []any { return must(m.mustCompact(list)) }

// mustCompact returns the non-empty elements of list.
func (m *Meter) mustCompact(list any) ([]any, error) {
	l, err := listValue(list, "cannot compact on")
	if err != nil {
		return nil, err
	}
	m.reserve(int64(l.Len()) * 16)
	var out []any
	for i := range l.Len() {
		if i&1023 == 0 {
			m.check()
		}
		if e := l.Index(i).Interface(); !empty(e) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *Meter) uniq(list any) []any { return must(m.mustUniq(list)) }

// mustUniq returns the elements of list without repeats, in order. At most
// 10,000 elements and 1,000,000 comparisons (ntfy's count: each element
// against those kept so far), and at most compareLimit values visited.
func (m *Meter) mustUniq(list any) ([]any, error) {
	l, err := listValue(list, "cannot find uniq on")
	if err != nil {
		return nil, err
	}
	n := l.Len()
	if n > loopLimit {
		return nil, fmt.Errorf("uniq list length %d exceeds limit of %d", n, loopLimit)
	}
	m.reserve(int64(n) * 16)
	e := m.equaler()
	var out, others []any // others: the kept elements that are not texts, numbers or bools
	basics := map[any]bool{}
	comparisons := 0
	for i := range n {
		v := l.Index(i).Interface()
		comparisons += len(out)
		if comparisons > comparisonLimit {
			return nil, fmt.Errorf("uniq number of comparisons exceeds limit of %d", comparisonLimit)
		}
		e.step()
		if v == nil || isBasic(v) {
			// Equal to a kept element only if it has the same type and
			// value: a set finds it.
			if basics[v] {
				continue
			}
			basics[v] = true
		} else {
			if e.inList(others, v) {
				continue
			}
			others = append(others, v)
		}
		out = append(out, v)
	}
	return out, nil
}

func (m *Meter) without(list any, omit ...any) []any { return must(m.mustWithout(list, omit...)) }

// mustWithout returns the elements of list that are not among omit. At most
// 10,000 elements and 1,000,000 comparisons (elements times omit), and at
// most compareLimit values visited.
func (m *Meter) mustWithout(list any, omit ...any) ([]any, error) {
	l, err := listValue(list, "cannot find without on")
	if err != nil {
		return nil, err
	}
	n := l.Len()
	if n > loopLimit {
		return nil, fmt.Errorf("without list length %d exceeds limit of %d", n, loopLimit)
	}
	if n*len(omit) > comparisonLimit {
		return nil, fmt.Errorf("without number of comparisons exceeds limit of %d", comparisonLimit)
	}
	m.reserve(int64(n) * 16)
	e := m.equaler()
	basics := map[any]bool{}
	var others []any
	for _, o := range omit {
		if o == nil || isBasic(o) {
			basics[o] = true
		} else {
			others = append(others, o)
		}
	}
	out := []any{}
	for i := range n {
		v := l.Index(i).Interface()
		e.step()
		if v == nil || isBasic(v) {
			if basics[v] {
				continue
			}
		} else if e.inList(others, v) {
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

func (m *Meter) has(needle any, haystack any) bool { return must(m.mustHas(needle, haystack)) }

// mustHas reports whether haystack, a list of at most 10,000 elements,
// contains needle, visiting at most compareLimit values. A nil haystack
// contains nothing.
func (m *Meter) mustHas(needle any, haystack any) (bool, error) {
	if haystack == nil {
		return false, nil
	}
	l, err := listValue(haystack, "cannot find has on")
	if err != nil {
		return false, err
	}
	n := l.Len()
	if n > loopLimit {
		return false, fmt.Errorf("has list length %d exceeds limit of %d", n, loopLimit)
	}
	e := m.equaler()
	for i := range n {
		if e.equal(needle, l.Index(i).Interface()) {
			return true, nil
		}
	}
	return false, nil
}

func slice(list any, indices ...any) any { return must(mustSlice(list, indices...)) }

// mustSlice returns list[start:end], from indices; nil for an empty list.
// Unlike the builtin slice it replaces, it takes no strings.
func mustSlice(list any, indices ...any) (any, error) {
	k := reflect.TypeOf(list).Kind()
	if k != reflect.Slice && k != reflect.Array {
		return nil, fmt.Errorf("list should be type of slice or array but %s", k)
	}
	l := reflect.ValueOf(list)
	if l.Len() == 0 {
		return nil, nil
	}
	start, end := 0, l.Len()
	if len(indices) > 0 {
		start = toInt(indices[0])
	}
	if len(indices) > 1 {
		end = toInt(indices[1])
	}
	return l.Slice(start, end).Interface(), nil
}

// concat joins lists into one, of at most 10,000 elements.
func (m *Meter) concat(lists ...any) any {
	total := 0
	for _, l := range lists {
		switch reflect.TypeOf(l).Kind() {
		case reflect.Slice, reflect.Array:
			total += reflect.ValueOf(l).Len()
		}
	}
	if total > sliceLimit {
		panic(fmt.Sprintf("concat result size %d exceeds limit of %d", total, sliceLimit))
	}
	m.reserve(int64(total) * 16)
	out := make([]any, 0, total)
	for _, l := range lists {
		k := reflect.TypeOf(l).Kind()
		if k != reflect.Slice && k != reflect.Array {
			panic(fmt.Sprintf("cannot concat type %s as list", k))
		}
		v := reflect.ValueOf(l)
		for i := range v.Len() {
			out = append(out, v.Index(i).Interface())
		}
	}
	return out
}
