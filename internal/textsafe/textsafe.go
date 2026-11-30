// SPDX-License-Identifier: AGPL-3.0-only

// Package textsafe keeps text that came from people (names, labels,
// messages, what a database or a backup holds) from acting on a terminal or
// reordering what is around it (SEC1 XSS5): which characters do that,
// names that hold none, a value shown with them escaped, and a writer that
// escapes them in everything it passes on.
//
// The characters are those a terminal acts on rather than shows, and those
// that change how the text around them is laid out:
//   - the C0 controls U+0000 to U+001F (ESC starts every escape sequence:
//     the cursor, colours, the window title, OSC 52's clipboard writes; CR
//     and BS write over what was shown), DEL, and the C1 controls U+0080 to
//     U+009F (CSI U+009B and OSC U+009D are escape sequences in one
//     character): Unicode's category Cc, ECMA-48 sections 5.2 and 5.3;
//   - the bidirectional formatting characters of UAX #9 (ALM, LRM, RLM, the
//     embeddings and overrides U+202A to U+202E, the isolates U+2066 to
//     U+2069), which make a terminal or a page show text in another order
//     than it is (CVE-2021-42574; Unicode Technical Standard #55);
//   - the line and paragraph separators U+2028 and U+2029, which some
//     terminals and pages break a line at.
//
// Every other character, printable Unicode with emoji, joiners and marks, is
// shown as it is.
package textsafe

import (
	"io"
	"strings"
	"sync"
	"unicode/utf8"
)

// Control reports whether r is one of the characters above.
func Control(r rune) bool {
	switch {
	case r < 0x20, r >= 0x7f && r <= 0x9f:
		return true
	case r == 0x061c, r == 0x200e, r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	case r == 0x2028, r == 0x2029:
		return true
	}
	return false
}

// Clean reports whether s is valid UTF-8 without a Control character: what a
// name or a label may hold.
func Clean(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	return strings.IndexFunc(s, Control) < 0
}

// Quote is s as it is when Clean, and otherwise s between double quotes with
// every Control character, invalid byte, backslash and double quote escaped
// as Go writes them (\n, \t, \x1b, \u202e, \xff, \\, \"), so a value shown in
// a table or a sentence stays on its line, in its place and in its order.
func Quote(s string) string {
	if Clean(s) {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			escapeByte(&b, s[i])
		case r == '\\', r == '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case Control(r):
			escapeRune(&b, r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	b.WriteByte('"')
	return b.String()
}

const hex = "0123456789abcdef"

func escapeByte(b *strings.Builder, c byte) {
	b.WriteString(`\x`)
	b.WriteByte(hex[c>>4])
	b.WriteByte(hex[c&0xf])
}

// escapeRune writes a Control character: the named escapes, \xNN for the
// other C0 controls, and \uNNNN from DEL up, which is also a valid escape in
// a JSON string (a JSON log line stays JSON through a Writer).
func escapeRune(b *strings.Builder, r rune) {
	switch r {
	case '\a':
		b.WriteString(`\a`)
	case '\b':
		b.WriteString(`\b`)
	case '\f':
		b.WriteString(`\f`)
	case '\n':
		b.WriteString(`\n`)
	case '\r':
		b.WriteString(`\r`)
	case '\t':
		b.WriteString(`\t`)
	case '\v':
		b.WriteString(`\v`)
	default:
		if r < 0x20 {
			b.WriteString(`\x`)
			b.WriteByte(hex[r>>4])
			b.WriteByte(hex[r&0xf])
			return
		}
		b.WriteString(`\u`)
		for shift := 12; shift >= 0; shift -= 4 {
			b.WriteByte(hex[(r>>shift)&0xf])
		}
	}
}

// Writer passes on what is written to it with every Control character but
// the newline and the tab, and every byte that is not UTF-8, escaped as
// Quote escapes them; the rest is unchanged. A character split across two
// writes is put back together. It is safe for concurrent use; Flush writes a
// character left unfinished.
type Writer struct {
	mu      sync.Mutex
	w       io.Writer
	pending []byte // the start of a character the next write may finish
}

// NewWriter is a Writer to w.
func NewWriter(w io.Writer) *Writer { return &Writer{w: w} }

// Write escapes p and writes it. It reports len(p) when all of it was
// passed on.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	data := p
	if len(w.pending) > 0 {
		data = append(w.pending, p...)
		w.pending = nil
	}
	var b strings.Builder
	start := 0 // of the run of plain bytes not yet copied
	for i := 0; i < len(data); {
		c := data[i]
		if c >= 0x20 && c < 0x7f || c == '\n' || c == '\t' {
			i++
			continue
		}
		if c >= utf8.RuneSelf && !utf8.FullRune(data[i:]) && len(data)-i < utf8.UTFMax {
			w.pending = append([]byte(nil), data[i:]...) // finished by the next write, or by Flush
			data = data[:i]
			break
		}
		r, size := utf8.DecodeRune(data[i:])
		if r != utf8.RuneError || size > 1 {
			if !Control(r) {
				i += size
				continue
			}
		}
		b.Write(data[start:i])
		if r == utf8.RuneError && size == 1 {
			escapeByte(&b, c)
		} else {
			escapeRune(&b, r)
		}
		i += size
		start = i
	}
	b.Write(data[start:])
	if b.Len() > 0 {
		if _, err := io.WriteString(w.w, b.String()); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// Flush writes what an unfinished character left, escaped as bytes that are
// not UTF-8.
func (w *Writer) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.pending) == 0 {
		return nil
	}
	var b strings.Builder
	for _, c := range w.pending {
		escapeByte(&b, c)
	}
	w.pending = nil
	_, err := io.WriteString(w.w, b.String())
	return err
}
