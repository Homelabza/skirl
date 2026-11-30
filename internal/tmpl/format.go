// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/textsafe"
)

// FormatFile writes f as a template file that ParseFile reads back the
// same: multi-line parts as | blocks, one-line parts single-quoted, and a
// part with a character a terminal would act on double-quoted with Go's
// escapes, so skirl template show prints none of them (SEC1 XSS5).
func FormatFile(f *File) string {
	var b strings.Builder
	if len(f.Events) > 0 {
		b.WriteString("events:\n")
		for _, e := range f.Events {
			fmt.Fprintf(&b, "  - {id: %s, label: %s, default: %t}\n", e.ID, strconv.Quote(e.Label), e.Default)
		}
	}
	part := func(key string, v *string) {
		if v == nil {
			return
		}
		b.WriteString(scalar(key, *v, ""))
	}
	part("event", f.Event)
	part("title", f.Title)
	part("message", f.Message)
	part("priority", f.Priority)
	part("tags", f.Tags)
	part("click", f.Click)
	part("sequence_id", f.SequenceID)
	if len(f.Actions) > 0 {
		b.WriteString("actions:\n")
		// One line each: the fields render to one line anyway.
		flat := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
		for _, a := range f.Actions {
			fmt.Fprintf(&b, "  - label: %s\n    url: %s\n", oneLineValue(flat.Replace(a.Label)), oneLineValue(flat.Replace(a.URL)))
		}
	}
	if f.Reply != "" {
		fmt.Fprintf(&b, "reply: %s\n", f.Reply)
	}
	return b.String()
}

// scalar writes key: value; a value with a newline, or with leading or
// trailing spaces, as a literal block indented two past ind. A value a
// block cannot carry, one with a carriage return (which reads as a line's
// end) or one of newlines only (a block of empty lines reads as nothing),
// is double-quoted with Go's escapes instead, which inlineScalar reads.
func scalar(key, v, ind string) string {
	if strings.Contains(v, "\r") || (v != "" && strings.Trim(v, "\n") == "") || acts(v) {
		return key + ": " + strconv.Quote(v) + "\n"
	}
	if !strings.Contains(v, "\n") {
		return key + ": " + quote(v) + "\n"
	}
	chomp := "|-"
	body := v
	switch {
	case strings.HasSuffix(v, "\n") && !strings.HasSuffix(v, "\n\n"):
		chomp, body = "|", strings.TrimSuffix(v, "\n")
	case strings.HasSuffix(v, "\n"):
		chomp = "|+"
		body = strings.TrimRight(v, "\n")
	}
	// A first line that starts with a space needs the indentation said.
	if first := strings.TrimLeft(body, "\n"); strings.HasPrefix(first, " ") {
		chomp = "|2" + chomp[1:]
	}
	var b strings.Builder
	b.WriteString(key + ": " + chomp + "\n")
	for _, l := range strings.Split(body, "\n") {
		if l == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(ind + "  " + l + "\n")
	}
	if strings.HasSuffix(chomp, "+") {
		b.WriteString(strings.Repeat("\n", len(v)-len(strings.TrimRight(v, "\n"))-1))
	}
	return b.String()
}

// acts reports a value with a character a terminal would act on, other than
// the newline and the tab a block holds, or with bytes that are not UTF-8.
func acts(v string) bool {
	return !utf8.ValidString(v) || strings.IndexFunc(v, func(r rune) bool { return r != '\n' && r != '\t' && textsafe.Control(r) }) >= 0
}

// oneLineValue is quote, or Go's double quotes for a value that acts.
func oneLineValue(v string) string {
	if acts(v) {
		return strconv.Quote(v)
	}
	return quote(v)
}

// quote is a one-line value in single quotes.
func quote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}
