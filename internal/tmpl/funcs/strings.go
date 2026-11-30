// SPDX-License-Identifier: MIT

// Ported from Masterminds/sprig v3.3.0: strings.go, crypto.go (the checksums)
// and the string functions written inline in functions.go. Changed for Skirl:
// size limits, CheckPrintable on every value printed with fmt, no third-party
// modules; the functions run on a Meter (meter.go), so each counts what it
// makes before making it and checks the deadline in its loops; trimAll
// with a cutset that is not ASCII looks each character up in a set (Go's
// strings.Trim scans the whole cutset for each one).
//
// Copyright (C) 2013-2020 Masterminds

package funcs

import (
	"crypto/sha1" //nolint:gosec // G505: sha1sum is a template function (a checksum), not for security
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash/adler32"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (m *Meter) b64enc(v string) string {
	m.reserve(int64(base64.StdEncoding.EncodedLen(len(v))))
	return base64.StdEncoding.EncodeToString([]byte(v))
}

// b64dec returns the decoding error's text in place of an invalid input.
func (m *Meter) b64dec(v string) string {
	m.reserve(2 * int64(base64.StdEncoding.DecodedLen(len(v))))
	data, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return err.Error()
	}
	return string(data)
}

func (m *Meter) b32enc(v string) string {
	m.reserve(int64(base32.StdEncoding.EncodedLen(len(v))))
	return base32.StdEncoding.EncodeToString([]byte(v))
}

// b32dec returns the decoding error's text in place of an invalid input.
func (m *Meter) b32dec(v string) string {
	m.reserve(2 * int64(base32.StdEncoding.DecodedLen(len(v))))
	data, err := base32.StdEncoding.DecodeString(v)
	if err != nil {
		return err.Error()
	}
	return string(data)
}

// quote double-quotes each non-nil value with %q and joins them with spaces.
func (m *Meter) quote(str ...any) string {
	units := must(m.printable(str...)) // all at once: each value must not get its own budget
	m.reserve(4*int64(units) + 2*int64(len(str)))
	out := make([]string, 0, len(str))
	for _, s := range str {
		if s != nil {
			out = append(out, fmt.Sprintf("%q", m.strval(s)))
		}
	}
	return strings.Join(out, " ")
}

// squote single-quotes each non-nil value, without escaping, and joins them
// with spaces.
func (m *Meter) squote(str ...any) string {
	units := must(m.printable(str...))
	m.reserve(3*int64(units) + 3*int64(len(str)))
	out := make([]string, 0, len(str))
	for _, s := range str {
		if s != nil {
			out = append(out, fmt.Sprintf("'%v'", s))
		}
	}
	return strings.Join(out, " ")
}

// cat joins the non-nil values, printed with %v, with spaces.
func (m *Meter) cat(v ...any) string {
	v = removeNilElements(v)
	units := must(m.printable(v...))
	m.reserve(3 * int64(units))
	parts := make([]string, len(v))
	n := 0
	for i, s := range v {
		parts[i] = fmt.Sprintf("%v", s)
		n += len(parts[i]) + 1
	}
	if err := stringLengthError("cat", n-1, 0); err != nil {
		panic(err)
	}
	return strings.Join(parts, " ")
}

// indent puts spaces (at most 100) before every line of v.
func (m *Meter) indent(spaces int, v string) string {
	if spaces > indentLimit {
		panic(fmt.Sprintf("indent %d exceeds limit of %d", spaces, indentLimit))
	}
	n := len(v) + (strings.Count(v, "\n")+1)*spaces
	if err := stringLengthError("indent", n, len(v)); err != nil {
		panic(err)
	}
	m.reserveText(int64(n) + 1)
	pad := strings.Repeat(" ", spaces)
	return pad + strings.ReplaceAll(v, "\n", "\n"+pad)
}

func (m *Meter) nindent(spaces int, v string) string {
	return "\n" + m.indent(spaces, v)
}

// replace replaces every old in src with new.
func (m *Meter) replace(old, new, src string) string {
	n := len(src) + strings.Count(src, old)*(len(new)-len(old))
	checkResultLength(n)
	m.reserve(int64(n))
	return strings.ReplaceAll(src, old, new)
}

func plural(one, many string, count int) string {
	if count == 1 {
		return one
	}
	return many
}

// strslice turns v into a list of strings: a list's non-nil elements, each
// with strval; nothing for nil; v itself otherwise.
func (m *Meter) strslice(v any) []string {
	if s, ok := v.([]string); ok {
		return s
	}
	units := must(m.printable(v)) // the whole list at once
	val := reflect.ValueOf(v)
	switch val.Kind() {
	case reflect.Array, reflect.Slice:
		// The list, and the texts made of values that are not texts
		// (which its result does not show).
		m.reserve(int64(val.Len())*16 + 3*int64(units))
		out := make([]string, 0, val.Len())
		made := int64(0)
		for i := range val.Len() {
			if i&1023 == 0 {
				m.check()
			}
			if e := val.Index(i).Interface(); e != nil {
				s := m.strval(e)
				if _, isText := e.(string); !isText {
					made += int64(len(s)) + 16
				}
				out = append(out, s)
			}
		}
		m.add(made)
		return out
	}
	if v == nil {
		return []string{}
	}
	return []string{m.strval(v)}
}

func (m *Meter) toStrings(v any) []string { return m.strslice(v) }

func removeNilElements(v []any) []any {
	out := make([]any, 0, len(v))
	for _, e := range v {
		if e != nil {
			out = append(out, e)
		}
	}
	return out
}

// strval is toString: v as a string, printed with %v unless it is a string,
// bytes, an error or a Stringer.
func (m *Meter) strval(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case []byte:
		m.reserve(int64(len(v)))
		return string(v)
	case error:
		return v.Error()
	case fmt.Stringer:
		return v.String()
	}
	units := must(m.printable(v))
	m.reserve(3 * int64(units))
	return fmt.Sprintf("%v", v)
}

// trunc keeps the first c bytes of s, or the last -c if c is negative.
func trunc(c int, s string) string {
	if c < 0 && len(s)+c > 0 {
		return s[len(s)+c:]
	}
	if c >= 0 && len(s) > c {
		return s[:c]
	}
	return s
}

// join joins the elements of v, as strslice makes them, with sep.
func (m *Meter) join(sep string, v any) string {
	elems := m.strslice(v)
	n := 0
	if len(elems) > 0 {
		n = (len(elems) - 1) * len(sep)
		for _, e := range elems {
			n += len(e)
		}
	}
	checkResultLength(n)
	m.reserve(int64(n))
	return strings.Join(elems, sep)
}

// parts is how many strings.Split(s, sep) makes, at most n when n > 0.
func parts(sep, s string, n int) int {
	c := utf8.RuneCountInString(s)
	if sep != "" {
		c = strings.Count(s, sep) + 1
	}
	if n > 0 && c > n {
		c = n
	}
	return c
}

// split splits orig at each sep into a dict keyed _0, _1, ...
func (m *Meter) split(sep, orig string) map[string]string {
	m.reserve(int64(parts(sep, orig, -1)) * (16 + 64 + 16))
	return m.dictOfParts(strings.Split(orig, sep))
}

// dictOfParts is the dict split and splitn give, keyed _0, _1, ...; its keys
// are charged here (each about 16 bytes), its entries when it is returned.
func (m *Meter) dictOfParts(ps []string) map[string]string {
	m.reserve(int64(len(ps)) * (64 + 16))
	m.add(int64(len(ps)) * 16)
	res := make(map[string]string, len(ps))
	for i, v := range ps {
		if i&1023 == 0 {
			m.check()
		}
		res["_"+strconv.Itoa(i)] = v
	}
	return res
}

func (m *Meter) splitList(sep, orig string) []string {
	m.reserve(int64(parts(sep, orig, -1)) * 16)
	return strings.Split(orig, sep)
}

// splitn splits orig at sep into at most n parts, in a dict keyed _0, _1, ...
func (m *Meter) splitn(sep string, n int, orig string) map[string]string {
	m.reserve(int64(parts(sep, orig, n)) * (16 + 64 + 16))
	return m.dictOfParts(strings.SplitN(orig, sep, n))
}

// substr returns s[start:end]: s[:end] if start is negative, s[start:] if end
// is negative or past the end. Indexes out of range fail the call.
func substr(start, end int, s string) string {
	if start < 0 {
		return s[:end]
	}
	if end < 0 || end > len(s) {
		return s[start:]
	}
	return s[start:end]
}

// repeat repeats str count times: at most 10,000 times, and less than 100,000
// bytes in all.
func (m *Meter) repeat(count int, str string) string {
	if count > loopLimit {
		panic(fmt.Sprintf("repeat count %d exceeds limit of %d", count, loopLimit))
	}
	if count*len(str) >= stringLimit {
		panic(fmt.Sprintf("repeat count %d with string length %d exceeds limit of %d", count, len(str), stringLimit))
	}
	m.reserve(int64(max(count, 0) * len(str)))
	return strings.Repeat(str, count)
}

// The functions below take their arguments in the reverse order of the
// strings functions they call, which suits pipelines: {{ .s | trimAll "-" }}.

// trimAll is strings.Trim(s, cutset). A cutset that is not ASCII is made
// into a set first: strings.Trim looks each character up in the cutset
// itself, which costs the cutset's length for each one.
func (m *Meter) trimAll(cutset, s string) string {
	if s == "" || cutset == "" {
		return s
	}
	ascii := true
	for i := 0; i < len(cutset) && ascii; i++ {
		ascii = cutset[i] < utf8.RuneSelf
	}
	if ascii {
		return strings.Trim(s, cutset)
	}
	// The set: one bit per character up to the largest in the cutset. An
	// invalid byte of the cutset is U+FFFD, as it is in s: strings.Trim
	// treats the two alike.
	top := rune(0)
	for i, r := range cutset {
		if i&4095 == 0 {
			m.check()
		}
		top = max(top, r)
	}
	set := make([]uint64, top/64+1)
	for _, r := range cutset {
		set[r/64] |= 1 << (r % 64)
	}
	in := func(r rune) bool { return r <= top && set[r/64]&(1<<(r%64)) != 0 }
	for n := 0; len(s) > 0; n++ {
		if n&4095 == 0 {
			m.check()
		}
		r, w := rune(s[len(s)-1]), 1
		if r >= utf8.RuneSelf {
			r, w = utf8.DecodeLastRuneInString(s)
		}
		if !in(r) {
			break
		}
		s = s[:len(s)-w]
	}
	for n := 0; len(s) > 0; n++ {
		if n&4095 == 0 {
			m.check()
		}
		r, w := utf8.DecodeRuneInString(s)
		if !in(r) {
			break
		}
		s = s[w:]
	}
	return s
}

func trimPrefix(prefix, s string) string { return strings.TrimPrefix(s, prefix) }
func trimSuffix(suffix, s string) string { return strings.TrimSuffix(s, suffix) }
func contains(substr, s string) bool     { return strings.Contains(s, substr) }
func hasPrefix(prefix, s string) bool    { return strings.HasPrefix(s, prefix) }
func hasSuffix(suffix, s string) bool    { return strings.HasSuffix(s, suffix) }

// upper and lower map s a piece at a time, checking the deadline between
// pieces; each character is mapped on its own, so the answer is the same
// as for the whole. A character can grow by half (U+023F to U+2C7E).
func (m *Meter) upper(s string) string { return m.mapText(strings.ToUpper, s) }
func (m *Meter) lower(s string) string { return m.mapText(strings.ToLower, s) }

const textPiece = 64 << 10

func (m *Meter) mapText(f func(string) string, s string) string {
	m.reserve(int64(len(s)) + int64(len(s))/2)
	if m == nil || len(s) <= textPiece {
		return f(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	for len(s) > 0 {
		m.check()
		n := min(textPiece, len(s))
		for n < len(s) && !utf8.RuneStart(s[n]) {
			n++ // a piece ends where a character starts
		}
		b.WriteString(f(s[:n]))
		s = s[n:]
	}
	return b.String()
}

func sha1sum(input string) string {
	sum := sha1.Sum([]byte(input)) //nolint:gosec // G401: as above
	return hex.EncodeToString(sum[:])
}

func sha256sum(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

func sha512sum(input string) string {
	sum := sha512.Sum512([]byte(input))
	return hex.EncodeToString(sum[:])
}

func adler32sum(input string) string {
	return strconv.FormatUint(uint64(adler32.Checksum([]byte(input))), 10)
}
