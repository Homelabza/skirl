// SPDX-License-Identifier: MIT

// Ported from Masterminds/sprig v3.3.0: numeric.go and the arithmetic written
// inline in functions.go. Changed for Skirl: the number conversions are
// written with the standard library instead of spf13/cast (strings parse as
// base-10 integers or as floats, anything unknown is 0, a number beyond the
// type wanted is held to its range rather than wrapped), untilStep is bounded,
// stops at the end of int's range and returns nil when empty, seq inherits
// that bound; toDecimal counts the
// text it prints against the render's Meter (meter.go).
//
// Copyright (C) 2013-2020 Masterminds

package funcs

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"strconv"
	"strings"
)

// toFloat64 converts a number, bool or numeric string (or a pointer to one)
// to float64; anything else is 0.
func toFloat64(v any) float64 {
	if s, ok := v.(string); ok {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0
		}
		return f
	}
	val := reflect.Indirect(reflect.ValueOf(v))
	switch val.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(val.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(val.Uint())
	case reflect.Float32, reflect.Float64:
		return val.Float()
	case reflect.Bool:
		if val.Bool() {
			return 1
		}
	}
	return 0
}

// toInt64 converts a number, bool or base-10 integer string (or a pointer to
// one) to int64, truncating floats; anything else is 0. A float beyond
// int64 is its nearest end and NaN is 0, on every platform (Go leaves that
// conversion to the machine: amd64 gave the lowest int64 for both ends,
// arm64 the nearest).
func toInt64(v any) int64 {
	if s, ok := v.(string); ok {
		i, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0
		}
		return i
	}
	val := reflect.Indirect(reflect.ValueOf(v))
	switch val.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return val.Int()
	case reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return int64(val.Uint()) //nolint:gosec // G115: at most 32 bits, it fits
	case reflect.Uint, reflect.Uint64:
		if u := val.Uint(); u <= math.MaxInt64 {
			return int64(u)
		}
		return math.MaxInt64
	case reflect.Float32, reflect.Float64:
		switch f := val.Float(); {
		case math.IsNaN(f):
			return 0
		case f >= math.MaxInt64: // 2^63: float64 has no MaxInt64
			return math.MaxInt64
		case f <= math.MinInt64:
			return math.MinInt64
		default:
			return int64(f)
		}
	case reflect.Bool:
		if val.Bool() {
			return 1
		}
	}
	return 0
}

// toInt is toInt64 held to int's range. On a 32-bit build (linux/arm/v7)
// int(i) kept a value's low 32 bits, so a slice index of 4294967297 was 1;
// now it is the largest int, out of range there as it is on 64 bits.
func toInt(v any) int {
	switch i := toInt64(v); {
	case i > math.MaxInt:
		return math.MaxInt
	case i < math.MinInt:
		return math.MinInt
	default:
		return int(i)
	}
}

func add1(i any) int64 { return toInt64(i) + 1 }

func add(i ...any) int64 {
	var sum int64
	for _, v := range i {
		sum += toInt64(v)
	}
	return sum
}

func sub(a, b any) int64 { return toInt64(a) - toInt64(b) }

// div fails the call on a division by zero.
func div(a, b any) int64 { return toInt64(a) / toInt64(b) }

// mod fails the call on a division by zero.
func mod(a, b any) int64 { return toInt64(a) % toInt64(b) }

func mul(a any, v ...any) int64 {
	product := toInt64(a)
	for _, b := range v {
		product *= toInt64(b)
	}
	return product
}

// randInt returns a pseudo-random number in [min, max); it fails the call
// unless max > min.
func randInt(min, max int) int {
	return rand.Intn(max-min) + min //nolint:gosec // G404: randInt is a template function for picking, not for secrets
}

func maxInt(a any, i ...any) int64 {
	m := toInt64(a)
	for _, b := range i {
		if v := toInt64(b); v > m {
			m = v
		}
	}
	return m
}

func minInt(a any, i ...any) int64 {
	m := toInt64(a)
	for _, b := range i {
		if v := toInt64(b); v < m {
			m = v
		}
	}
	return m
}

func maxFloat(a any, i ...any) float64 {
	m := toFloat64(a)
	for _, b := range i {
		m = math.Max(m, toFloat64(b))
	}
	return m
}

func minFloat(a any, i ...any) float64 {
	m := toFloat64(a)
	for _, b := range i {
		m = math.Min(m, toFloat64(b))
	}
	return m
}

func until(count int) []int {
	step := 1
	if count < 0 {
		step = -1
	}
	return untilStep(0, count, step)
}

// untilStep counts from start towards stop (exclusive) by step. More than
// 10,000 steps from start to stop fail the call, even in a direction step does
// not go. It stops at the largest or smallest int: the step past it wrapped
// to the other end and counted on without end (untilStep 0
// 9223372036854775807 4611686018427387904; on 32 bits any stop beyond
// 2^31, which an int argument is held to), a list growing by gigabytes in
// one call, which the deadline and the budget do not see.
func untilStep(start, stop, step int) []int {
	var out []int
	if step == 0 {
		return out
	}
	steps := math.Abs(float64(stop)-float64(start)) / math.Abs(float64(step))
	if steps > loopLimit {
		panic(fmt.Sprintf("too many iterations in untilStep; max allowed is %d, got %f", loopLimit, steps))
	}
	if stop < start {
		if step >= 0 {
			return out
		}
		for i := start; i > stop; i += step {
			out = append(out, i)
			if i < math.MinInt-step { // the next would pass the smallest int
				break
			}
		}
		return out
	}
	if step <= 0 {
		return out
	}
	for i := start; i < stop; i += step {
		out = append(out, i)
		if i > math.MaxInt-step { // the next would pass the largest int
			break
		}
	}
	return out
}

func floor(a any) float64 { return math.Floor(toFloat64(a)) }

func ceil(a any) float64 { return math.Ceil(toFloat64(a)) }

// round rounds a to p decimal places, rounding up from rOpt[0] (default .5).
func round(a any, p int, rOpt ...float64) float64 {
	roundOn := .5
	if len(rOpt) > 0 {
		roundOn = rOpt[0]
	}
	pow := math.Pow(10, float64(p))
	digit := pow * toFloat64(a)
	var r float64
	if _, frac := math.Modf(digit); frac >= roundOn {
		r = math.Ceil(digit)
	} else {
		r = math.Floor(digit)
	}
	return r / pow
}

// toDecimal reads v, printed with fmt, as an octal number; 0 if it is not one.
func (m *Meter) toDecimal(v any) int64 {
	units := must(m.printable(v))
	m.reserve(3 * int64(units))
	n, err := strconv.ParseInt(fmt.Sprint(v), 8, 64)
	if err != nil {
		return 0
	}
	return n
}

func atoi(a string) int {
	i, _ := strconv.Atoi(a)
	return i
}

// seq is the Unix seq: seq END, seq START END or seq START STEP END, as a
// space-separated string.
func seq(params ...int) string {
	increment := 1
	switch len(params) {
	case 1:
		start, end := 1, params[0]
		if end < start {
			increment = -1
		}
		return intsString(untilStep(start, end+increment, increment))
	case 2:
		start, end := params[0], params[1]
		if end < start {
			increment = -1
		}
		return intsString(untilStep(start, end+increment, increment))
	case 3:
		start, step, end := params[0], params[1], params[2]
		if end < start {
			increment = -1
			if step > 0 {
				return ""
			}
		}
		return intsString(untilStep(start, end+increment, step))
	}
	return ""
}

func intsString(ints []int) string {
	return strings.Trim(strings.Join(strings.Fields(fmt.Sprint(ints)), " "), "[]")
}
