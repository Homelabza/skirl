// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"bytes"
	"errors"
	"reflect"
	"unsafe"
)

// The comparisons of has, without, uniq and deepEqual. Go's reflect.DeepEqual
// gives the answers, but one comparison costs as much as its values are
// large, and a list can hold the same large value thousands of times for
// the price of one: has over 10,000 references to a 128 KB body compared
// for many seconds. This is reflect.DeepEqual written out, with the same
// answer for every value, that counts the values it visits (at most
// compareLimit in one call), checks the deadline as it goes and refuses
// values nested deeper than compareDepth. A text, number, bool or nothing is
// compared directly, and uniq finds repeats of those through a set.

const (
	compareLimit = 1_000_000 // values visited by the comparisons of one call
	compareDepth = 10_000    // as deep as JSON nests (encoding/json's limit)
)

var (
	errCompareLimit = errors.New("too much to compare: more than 1,000,000 values visited in one call")
	errCompareDepth = errors.New("values nested too deeply to compare")
)

// equaler compares values for one call: the visits it has left, and the
// pairs it is comparing or has compared (as reflect.DeepEqual, so a value
// that contains itself is compared once).
type equaler struct {
	m       *Meter
	left    int
	visited map[visit]bool
}

type visit struct {
	a1, a2 unsafe.Pointer
	typ    reflect.Type
}

func (m *Meter) equaler() *equaler { return &equaler{m: m, left: compareLimit} }

// equal is reflect.DeepEqual(x, y). Each comparison starts with no pairs
// remembered: a pair one comparison found unequal is not equal in the next.
func (e *equaler) equal(x, y any) bool {
	clear(e.visited)
	if x == nil || y == nil {
		return x == y
	}
	if b, ok := basicEqual(x, y); ok {
		e.step()
		return b
	}
	v1, v2 := reflect.ValueOf(x), reflect.ValueOf(y)
	if v1.Type() != v2.Type() {
		return false
	}
	return e.deep(v1, v2, 0)
}

// basicEqual compares x and y when one is a text, number or bool: equal
// when they have the same type and value, as reflect.DeepEqual says
// (NaN is not equal to itself). ok is false for other values.
func basicEqual(x, y any) (equal, ok bool) {
	if !isBasic(x) && !isBasic(y) {
		return false, false
	}
	if reflect.TypeOf(x) != reflect.TypeOf(y) {
		return false, true
	}
	return x == y, true // interface equality: same type and ==
}

// isBasic reports a value compared by ==: a bool, number or text (of any
// named type with one of those kinds).
func isBasic(v any) bool {
	switch reflect.TypeOf(v).Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128, reflect.String:
		return true
	}
	return false
}

// step counts one value visited.
func (e *equaler) step() {
	e.left--
	if e.left < 0 {
		panic(errCompareLimit)
	}
	if e.left&255 == 0 {
		e.m.check()
	}
}

// deep is reflect's deepValueEqual: v1 and v2 have the same type.
func (e *equaler) deep(v1, v2 reflect.Value, depth int) bool {
	if !v1.IsValid() || !v2.IsValid() {
		return v1.IsValid() == v2.IsValid()
	}
	if v1.Type() != v2.Type() {
		return false
	}
	if depth > compareDepth {
		panic(errCompareDepth)
	}
	e.step()
	// A pair being compared, or compared already, is equal so far: as
	// reflect.DeepEqual, which this way ends on values that contain
	// themselves. (Remembering a finished pair changes no answer: a pair
	// found unequal ends the whole comparison.)
	switch v1.Kind() {
	case reflect.Map, reflect.Slice, reflect.Pointer:
		if !v1.IsNil() && !v2.IsNil() {
			a1, a2 := v1.UnsafePointer(), v2.UnsafePointer()
			if uintptr(a1) > uintptr(a2) {
				a1, a2 = a2, a1
			}
			k := visit{a1, a2, v1.Type()}
			if e.visited[k] {
				return true
			}
			if e.visited == nil {
				e.visited = map[visit]bool{}
			}
			e.visited[k] = true
		}
	}
	switch v1.Kind() {
	case reflect.Array:
		for i := range v1.Len() {
			if !e.deep(v1.Index(i), v2.Index(i), depth+1) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if v1.IsNil() != v2.IsNil() || v1.Len() != v2.Len() {
			return false
		}
		if v1.UnsafePointer() == v2.UnsafePointer() {
			return true
		}
		if v1.Type().Elem().Kind() == reflect.Uint8 {
			return bytes.Equal(v1.Bytes(), v2.Bytes())
		}
		for i := range v1.Len() {
			if !e.deep(v1.Index(i), v2.Index(i), depth+1) {
				return false
			}
		}
		return true
	case reflect.Interface:
		if v1.IsNil() || v2.IsNil() {
			return v1.IsNil() == v2.IsNil()
		}
		return e.deep(v1.Elem(), v2.Elem(), depth+1)
	case reflect.Pointer:
		if v1.UnsafePointer() == v2.UnsafePointer() {
			return true
		}
		return e.deep(v1.Elem(), v2.Elem(), depth+1)
	case reflect.Struct:
		for i := range v1.NumField() {
			if !e.deep(v1.Field(i), v2.Field(i), depth+1) {
				return false
			}
		}
		return true
	case reflect.Map:
		if v1.IsNil() != v2.IsNil() || v1.Len() != v2.Len() {
			return false
		}
		if v1.UnsafePointer() == v2.UnsafePointer() {
			return true
		}
		for it := v1.MapRange(); it.Next(); {
			val1, val2 := it.Value(), v2.MapIndex(it.Key())
			if !val1.IsValid() || !val2.IsValid() || !e.deep(val1, val2, depth+1) {
				return false
			}
		}
		return true
	case reflect.Func:
		return v1.IsNil() && v2.IsNil()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v1.Int() == v2.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v1.Uint() == v2.Uint()
	case reflect.String:
		return v1.String() == v2.String()
	case reflect.Bool:
		return v1.Bool() == v2.Bool()
	case reflect.Float32, reflect.Float64:
		return v1.Float() == v2.Float()
	case reflect.Complex64, reflect.Complex128:
		return v1.Complex() == v2.Complex()
	case reflect.Chan, reflect.UnsafePointer:
		return v1.Pointer() == v2.Pointer()
	}
	// No other kind can be reached; reflect compares them with ==.
	return v1.Interface() == v2.Interface()
}

// inList reports whether haystack holds needle.
func (e *equaler) inList(haystack []any, needle any) bool {
	for _, h := range haystack {
		if e.equal(needle, h) {
			return true
		}
	}
	return false
}

// deepEqual is the template function: reflect.DeepEqual, bounded.
func (m *Meter) deepEqual(x, y any) bool {
	return m.equaler().equal(x, y)
}
