// SPDX-License-Identifier: MIT

// Ported from Masterminds/sprig v3.3.0: defaults.go and reflect.go. Changed
// for Skirl: the JSON functions are named fromJSON, toJSON and so on, as in
// ntfy; every value they encode must pass CheckPrintable; toPrettyJSON is
// bounded; deepCopy (copystructure) is left out; the JSON functions run on a
// Meter (meter.go), so each counts what it makes before making it, and
// fromJSON decodes at most fromJSONValues values; a number written in a
// template beyond a 32-bit int (gotext.WideInt) is an int to typeOf and
// kindOf, as it is on 64 bits.
//
// Copyright (C) 2013-2020 Masterminds

package funcs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/homelabza/skirl/internal/tmpl/gotext"
)

// defaultValue is default: given[0] unless it is missing or empty, then d.
func defaultValue(d any, given ...any) any {
	if empty(given) || empty(given[0]) {
		return d
	}
	return given[0]
}

// empty reports whether given is nil, zero, false, or an empty string, list
// or dict. A struct is never empty.
func empty(given any) bool {
	g := reflect.ValueOf(given)
	if !g.IsValid() {
		return true
	}
	switch g.Kind() {
	case reflect.Array, reflect.Slice, reflect.Map, reflect.String:
		return g.Len() == 0
	case reflect.Bool:
		return !g.Bool()
	case reflect.Complex64, reflect.Complex128:
		return g.Complex() == 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return g.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return g.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return g.Float() == 0
	case reflect.Struct:
		return false
	default:
		return g.IsNil()
	}
}

// coalesce returns the first non-empty value, or nil.
func coalesce(v ...any) any {
	for _, e := range v {
		if !empty(e) {
			return e
		}
	}
	return nil
}

// all reports whether no value is empty.
func all(v ...any) bool {
	for _, e := range v {
		if empty(e) {
			return false
		}
	}
	return true
}

// anyNonEmpty is any: whether some value is not empty.
func anyNonEmpty(v ...any) bool {
	for _, e := range v {
		if !empty(e) {
			return true
		}
	}
	return false
}

// fromJSONValues bounds what fromJSON decodes, counted as its brackets,
// commas and colons: decoding is one step the deadline cannot interrupt, and
// a text of many small values is the slowest to decode (65,536 of them take a
// few milliseconds). A body is at most 128 KB, which holds about as many.
const fromJSONValues = 1 << 16

var errTooManyValues = fmt.Errorf("fromJSON takes at most %d values", fromJSONValues)

// fromJSON decodes v; nil if it is not JSON. More than fromJSONValues values
// fail the call.
func (m *Meter) fromJSON(v string) any {
	out, err := m.mustFromJSON(v)
	if errors.Is(err, errTooManyValues) {
		panic(err)
	}
	return out
}

func (m *Meter) mustFromJSON(v string) (any, error) {
	values, size := jsonShape(m, v)
	if values > fromJSONValues {
		return nil, errTooManyValues
	}
	m.reserve(size)
	var out any
	err := json.Unmarshal([]byte(v), &out)
	m.add(m.nestedSize(out))
	return out, err
}

// jsonShape counts the values of the JSON text s (its brackets, commas and
// colons outside strings), and estimates what decoding it holds in memory:
// a dict 112 bytes and a list 64 besides their entries, each entry 32, and
// the text itself.
func jsonShape(m *Meter, s string) (values int, size int64) {
	inString, escaped := false, false
	size = int64(len(s)) + 64
	for i := 0; i < len(s); i++ {
		if i&4095 == 0 {
			m.check()
		}
		c := s[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			values++
			size += 112
		case '[':
			values++
			size += 64
		case ',', ':':
			values++
			size += 32
		}
	}
	return values, size
}

// marshal is json.Marshal of a value that passes CheckPrintable: what that
// counted bounds the encoding (one byte of a text can be six, <).
func (m *Meter) marshal(v any) ([]byte, error) {
	units, err := m.printable(v)
	if err != nil {
		return nil, err
	}
	m.reserve(2 * 6 * int64(units))
	return json.Marshal(v)
}

// toJSON encodes v; "" if it cannot be encoded. A value CheckPrintable
// refuses fails the call.
func (m *Meter) toJSON(v any) string {
	out, err := m.marshal(v)
	if errors.Is(err, errCyclic) || errors.Is(err, errTooDeep) || errors.Is(err, errTooLarge) {
		panic(err)
	}
	return string(out)
}

func (m *Meter) mustToJSON(v any) (string, error) {
	out, err := m.marshal(v)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// toPrettyJSON encodes v indented by two spaces; "" if it cannot be encoded.
func (m *Meter) toPrettyJSON(v any) string {
	out, err := m.marshal(v)
	if errors.Is(err, errCyclic) || errors.Is(err, errTooDeep) || errors.Is(err, errTooLarge) {
		panic(err)
	}
	if err != nil {
		return ""
	}
	return must(m.prettyJSON(out))
}

func (m *Meter) mustToPrettyJSON(v any) (string, error) {
	out, err := m.marshal(v)
	if err != nil {
		return "", err
	}
	return m.prettyJSON(out)
}

// toRawJSON encodes v without escaping <, > and &; it fails the call if v
// cannot be encoded.
func (m *Meter) toRawJSON(v any) string {
	return must(m.mustToRawJSON(v))
}

func (m *Meter) mustToRawJSON(v any) (string, error) {
	units, err := m.printable(v)
	if err != nil {
		return "", err
	}
	m.reserve(2 * 6 * int64(units))
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(&v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func ternary(vt any, vf any, v bool) any {
	if v {
		return vt
	}
	return vf
}

// prettyJSON indents compact JSON by two spaces, refusing a result longer
// than stringLimit that is longer than its input. Indenting can multiply the
// size of deeply nested JSON, so the size is worked out before indenting.
func (m *Meter) prettyJSON(compact []byte) (string, error) {
	n := indentedLength(compact)
	if err := stringLengthError("toPrettyJSON", n, len(compact)); err != nil {
		return "", err
	}
	m.reserve(2 * int64(n))
	var buf bytes.Buffer
	if err := json.Indent(&buf, compact, "", "  "); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// indentedLength returns the length of compact JSON once json.Indent has
// indented it by two spaces: each "," and each bracket adds a newline and two
// spaces per level of nesting, each ":" a space. An empty {} or [] is counted
// as if it held something, so the result can be a little high.
func indentedLength(compact []byte) int {
	n, depth := len(compact), 0
	inString, escaped := false, false
	for _, c := range compact {
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
			n += 1 + 2*depth
		case '}', ']':
			depth--
			n += 1 + 2*depth
		case ',':
			n += 1 + 2*depth
		case ':':
			n++
		}
	}
	return n
}

func typeIs(target string, src any) bool { return target == typeOf(src) }

// typeIsLike is typeIs that also accepts a pointer to target.
func typeIsLike(target string, src any) bool {
	t := typeOf(src)
	return target == t || "*"+target == t
}

// typeOf names src's Go type; a WideInt is the int it is on 64 bits.
func typeOf(src any) string {
	if _, ok := src.(gotext.WideInt); ok {
		return "int"
	}
	return fmt.Sprintf("%T", src)
}

func kindIs(target string, src any) bool { return target == kindOf(src) }

// kindOf names src's kind; a WideInt's is int, as on 64 bits.
func kindOf(src any) string {
	if _, ok := src.(gotext.WideInt); ok {
		return "int"
	}
	return reflect.ValueOf(src).Kind().String()
}
