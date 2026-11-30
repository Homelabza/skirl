// SPDX-License-Identifier: AGPL-3.0-only

// Package funcs is the function library of Skirl's message templates: the
// same names, argument orders, argument types and results as ntfy v2.38.2's
// template functions, so a template written for ntfy renders identically.
//
// Most functions are ported from Masterminds/sprig v3.3.0 (MIT, see
// LICENSE.sprig); the files holding ported code say so in their header. The
// rest is written for Skirl. Every function that can build a large value is
// bounded, and every function that prints or encodes a value refuses one that
// references itself or would expand past a size bound (see CheckPrintable). A
// function that hits a bound panics or returns an error, which the template
// executor turns into a render error.
//
// The functions run on a Meter (meter.go), one per publish: every loop over
// a value a template gave checks the publish's deadline as it goes, so no
// call outlives it, and what a call makes is counted against the publish's
// memory budget, before it is made where its size is known in advance. The
// calls the deadline cannot interrupt (Go's json, fmt, sort of a dict's keys
// when printing, time's Format and Parse, path) are bounded by their input:
// CheckPrintable for what is printed or encoded, MaxValueBytes for a text.
//
// Nothing here reads the environment, files or the network. The only clock
// readers are now and the date functions that fall back to the current time,
// as in ntfy.
package funcs

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Bounds on what a single function call may build or do. They are ntfy's.
const (
	loopLimit       = 10_000    // iterations of until, untilStep and seq; repeat count; list length for uniq, without, has
	stringLimit     = 100_000   // length of a string built by repeat, cat, indent, replace, join, regexReplaceAll, toPrettyJSON
	sliceLimit      = 10_000    // length of a list built by chunk, concat and keys
	indentLimit     = 100       // spaces of indent and nindent
	comparisonLimit = 1_000_000 // element comparisons in one call of uniq or without
)

// Map returns a new map of the template functions, keyed by name, ready for
// Template.Funcs, bound to m (nil: no deadline and no budget, only each
// function's own bounds). print, println, printf and slice replace the
// template builtins of the same name.
func Map(m *Meter) map[string]any {
	return map[string]any{
		// Dates
		"ago":            ago,
		"date":           m.date,
		"dateInZone":     m.dateInZone,
		"dateModify":     dateModify,
		"duration":       duration,
		"durationRound":  durationRound,
		"htmlDate":       m.htmlDate,
		"htmlDateInZone": m.htmlDateInZone,
		"mustDateModify": mustDateModify,
		"mustToDate":     mustToDate,
		"now":            time.Now,
		"toDate":         toDate,
		"unixEpoch":      unixEpoch,

		// Strings
		"trunc":      trunc,
		"trim":       strings.TrimSpace,
		"upper":      m.upper,
		"lower":      m.lower,
		"title":      m.title,
		"substr":     substr,
		"repeat":     m.repeat,
		"trimAll":    m.trimAll,
		"trimPrefix": trimPrefix,
		"trimSuffix": trimSuffix,
		"contains":   contains,
		"hasPrefix":  hasPrefix,
		"hasSuffix":  hasSuffix,
		"quote":      m.quote,
		"squote":     m.squote,
		"cat":        m.cat,
		"indent":     m.indent,
		"nindent":    m.nindent,
		"replace":    m.replace,
		"plural":     plural,
		"sha1sum":    sha1sum,
		"sha256sum":  sha256sum,
		"sha512sum":  sha512sum,
		"adler32sum": adler32sum,
		"toString":   m.strval,

		// Conversions and splitting
		"atoi":      atoi,
		"seq":       seq,
		"toDecimal": m.toDecimal,
		"split":     m.split,
		"splitList": m.splitList,
		"splitn":    m.splitn,
		"toStrings": m.toStrings,
		"until":     until,
		"untilStep": untilStep,

		// Arithmetic
		"add1":    add1,
		"add":     add,
		"sub":     sub,
		"div":     div,
		"mod":     mod,
		"mul":     mul,
		"randInt": randInt,
		"biggest": maxInt,
		"max":     maxInt,
		"min":     minInt,
		"maxf":    maxFloat,
		"minf":    minFloat,
		"ceil":    ceil,
		"floor":   floor,
		"round":   round,

		// String lists
		"join":      m.join,
		"sortAlpha": m.sortAlpha,

		// Defaults and JSON
		"default":          defaultValue,
		"empty":            empty,
		"coalesce":         coalesce,
		"all":              all,
		"any":              anyNonEmpty,
		"compact":          m.compact,
		"mustCompact":      m.mustCompact,
		"fromJSON":         m.fromJSON,
		"toJSON":           m.toJSON,
		"toPrettyJSON":     m.toPrettyJSON,
		"toRawJSON":        m.toRawJSON,
		"mustFromJSON":     m.mustFromJSON,
		"mustToJSON":       m.mustToJSON,
		"mustToPrettyJSON": m.mustToPrettyJSON,
		"mustToRawJSON":    m.mustToRawJSON,
		"ternary":          ternary,

		// Reflection
		"typeOf":     typeOf,
		"typeIs":     typeIs,
		"typeIsLike": typeIsLike,
		"kindOf":     kindOf,
		"kindIs":     kindIs,
		"deepEqual":  m.deepEqual,

		// Paths: Clean (and Dir, which cleans) make a new text as long as
		// the path.
		"base":    path.Base,
		"dir":     m.sized(path.Dir),
		"clean":   m.sized(path.Clean),
		"ext":     path.Ext,
		"isAbs":   path.IsAbs,
		"osBase":  filepath.Base,
		"osClean": m.sized(filepath.Clean),
		"osDir":   m.sized(filepath.Dir),
		"osExt":   filepath.Ext,
		"osIsAbs": filepath.IsAbs,

		// Encodings
		"b64enc": m.b64enc,
		"b64dec": m.b64dec,
		"b32enc": m.b32enc,
		"b32dec": m.b32dec,

		// Dicts
		"tuple":  list,
		"list":   list,
		"dict":   m.dict,
		"get":    get,
		"set":    set,
		"unset":  unset,
		"hasKey": hasKey,
		"pluck":  pluck,
		"keys":   m.keys,
		"pick":   pick,
		"omit":   m.omit,
		"values": m.values,

		// Lists
		"append":      m.push,
		"push":        m.push,
		"mustAppend":  m.mustPush,
		"mustPush":    m.mustPush,
		"prepend":     m.prepend,
		"mustPrepend": m.mustPrepend,
		"first":       first,
		"mustFirst":   mustFirst,
		"rest":        m.rest,
		"mustRest":    m.mustRest,
		"last":        last,
		"mustLast":    mustLast,
		"initial":     m.initial,
		"mustInitial": m.mustInitial,
		"reverse":     m.reverse,
		"mustReverse": m.mustReverse,
		"uniq":        m.uniq,
		"mustUniq":    m.mustUniq,
		"without":     m.without,
		"mustWithout": m.mustWithout,
		"has":         m.has,
		"mustHas":     m.mustHas,
		"slice":       slice,
		"mustSlice":   mustSlice,
		"concat":      m.concat,
		"dig":         dig,
		"chunk":       m.chunk,
		"mustChunk":   m.mustChunk,

		// Flow control
		"fail": fail,

		// Regular expressions
		"regexMatch":                 m.regexMatch,
		"mustRegexMatch":             m.mustRegexMatch,
		"regexFindAll":               m.regexFindAll,
		"mustRegexFindAll":           m.mustRegexFindAll,
		"regexFind":                  m.regexFind,
		"mustRegexFind":              m.mustRegexFind,
		"regexReplaceAll":            m.regexReplaceAll,
		"mustRegexReplaceAll":        m.mustRegexReplaceAll,
		"regexReplaceAllLiteral":     m.regexReplaceAllLiteral,
		"mustRegexReplaceAllLiteral": m.mustRegexReplaceAllLiteral,
		"regexSplit":                 m.regexSplit,
		"mustRegexSplit":             m.mustRegexSplit,
		"regexQuoteMeta":             m.regexQuoteMeta,

		// URLs
		"urlParse": m.urlParse,
		"urlJoin":  m.urlJoin,

		// Guarded replacements for the print builtins
		"print":   m.guardedPrint,
		"println": m.guardedPrintln,
		"printf":  m.guardedPrintf,
	}
}

// sized is f, which makes a new text up to as long as its input, counting
// that against the budget first.
func (m *Meter) sized(f func(string) string) func(string) string {
	return func(s string) string {
		m.reserve(int64(len(s)))
		return f(s)
	}
}

// fail returns msg as an error, which ends the render.
func fail(msg string) (string, error) {
	return "", errors.New(msg)
}

// checkResultLength panics if a function is about to build a string of n
// bytes, more than stringLimit.
func checkResultLength(n int) {
	if n > stringLimit {
		panic(fmt.Sprintf("result length %d exceeds limit of %d", n, stringLimit))
	}
}

// stringLengthError reports a string of n bytes that fn would build past
// stringLimit. A result no longer than its input (in) is allowed, so that
// shrinking an already long string still works.
func stringLengthError(fn string, n, in int) error {
	if n > stringLimit && n > in {
		return fmt.Errorf("%s result length %d exceeds limit of %d", fn, n, stringLimit)
	}
	return nil
}
