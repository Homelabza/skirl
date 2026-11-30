// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// The print builtins of text/template format all their arguments inside one
// fmt call, which neither the render deadline nor the output cap can stop, and
// fmt has no cycle detection. These replacements check the arguments first.

var (
	errPrintfDirective = errors.New("printf directive not allowed, only widths and precisions below 1000 and no argument indexes")
	errPrintfList      = errors.New("printf does not accept lists or dicts as arguments")
)

// printfVerbs are the verbs a printf directive may end with. %p (an address)
// is not one of them.
const printfVerbs = "vTtbcdoOqxXUeEfFgGs"

// guardedPrint is print, refusing arguments CheckPrintable refuses.
func (m *Meter) guardedPrint(args ...any) (string, error) {
	units, err := m.printable(args...)
	if err != nil {
		return "", err
	}
	m.reserve(3*int64(units) + int64(len(args)))
	return fmt.Sprint(args...), nil
}

// guardedPrintln is println, refusing arguments CheckPrintable refuses.
func (m *Meter) guardedPrintln(args ...any) (string, error) {
	units, err := m.printable(args...)
	if err != nil {
		return "", err
	}
	m.reserve(3*int64(units) + int64(len(args)) + 1)
	return fmt.Sprintln(args...), nil
}

// guardedPrintf is printf with a restricted format. fmt accepts widths and
// precisions up to a million per directive, so a short format could allocate
// gigabytes; a width taken from an argument (*) or an argument printed several
// times by index (%[1]s) defeats any check of the format alone, and a width
// pads every element of a list. So: every directive must be %% or flags, a
// width and a precision of at most three digits each, and a known verb; lists
// and dicts are refused as arguments; the arguments must pass CheckPrintable.
// The format is checked at call time, so one built during the render is
// covered too. Thousands of directives with wide widths could still make
// many megabytes: a result that could be over MaxValueBytes is refused
// before it is made.
func (m *Meter) guardedPrintf(format string, args ...any) (string, error) {
	if !printfFormatAllowed(format) {
		return "", errPrintfDirective
	}
	for _, a := range args {
		switch reflect.Indirect(reflect.ValueOf(a)).Kind() {
		case reflect.Slice, reflect.Array, reflect.Map:
			return "", errPrintfList
		}
	}
	units, err := m.printable(args...)
	if err != nil {
		return "", err
	}
	n := printfLength(format, len(args), units)
	if n > MaxValueBytes {
		return "", errPrintfTooLarge
	}
	m.reserve(n)
	return fmt.Sprintf(format, args...), nil
}

var errPrintfTooLarge = fmt.Errorf("printf could make a text over %d MB", MaxValueBytes>>20)

// printfLength bounds what an allowed format makes with nargs arguments
// whose CheckPrintable count is units: each directive that takes an
// argument its width and precision and a few hundred bytes (the digits of a
// float's %f), each argument's text four times over (%q, %x), and the rest
// seven times the format (a missing argument's "%!d(MISSING)").
func printfLength(format string, nargs, units int) int64 {
	n := 7*int64(len(format)) + 4*int64(units) + 48*int64(nargs)
	used := 0
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}
		i++
		if i < len(format) && format[i] == '%' {
			continue
		}
		for i < len(format) && strings.IndexByte("-+# 0", format[i]) >= 0 {
			i++
		}
		width, precision := 0, 0
		for ; i < len(format) && format[i] >= '0' && format[i] <= '9'; i++ {
			width = width*10 + int(format[i]-'0')
		}
		if i < len(format) && format[i] == '.' {
			for i++; i < len(format) && format[i] >= '0' && format[i] <= '9'; i++ {
				precision = precision*10 + int(format[i]-'0')
			}
		}
		if used < nargs {
			n += int64(width+precision) + 400
			used++
		}
	}
	return n
}

// printfFormatAllowed reports whether every % in format starts an allowed
// directive: %%, or %, any of the flags "-+# 0", up to three width digits,
// optionally a dot and up to three precision digits, and a verb.
func printfFormatAllowed(format string) bool {
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}
		i++
		if i < len(format) && format[i] == '%' {
			continue
		}
		for i < len(format) && strings.IndexByte("-+# 0", format[i]) >= 0 {
			i++
		}
		var ok bool
		if i, ok = skipDigits(format, i); !ok {
			return false
		}
		if i < len(format) && format[i] == '.' {
			if i, ok = skipDigits(format, i+1); !ok {
				return false
			}
		}
		if i >= len(format) || strings.IndexByte(printfVerbs, format[i]) < 0 {
			return false
		}
	}
	return true
}

// skipDigits returns the index after the run of digits at s[i:], and false if
// the run is longer than three.
func skipDigits(s string, i int) (int, bool) {
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i, i-start <= 3
}
