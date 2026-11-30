// SPDX-License-Identifier: AGPL-3.0-only

package textsafe

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// hostile holds one of each kind: ESC sequences (title, cursor up, erase
// line, OSC 52 clipboard write), a C1 CSI, BEL, CR, DEL, a newline, bidi
// override and isolate, a line separator and a byte that is not UTF-8.
const hostile = "ci\x1b]0;title\x07\x1b[1A\x1b[2K\x1b]52;c;ZWNobyBoaQ==\x07\u009b2J\r\x7f\nfake row\u202egnp.exe\u2066x\u2069\u2028\xff end"

// unsafeAt is the first character a terminal would act on, or -1.
func unsafeAt(s string, allowNewline bool) int {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			return i
		}
		if Control(r) && (!allowNewline || (r != '\n' && r != '\t')) {
			return i
		}
		i += size
	}
	return -1
}

func TestQuote(t *testing.T) {
	for _, s := range []string{"ci", "Ann Smith", "Zoë", "👩\u200d💻 dev", "مرحبا", "日本語", "a\\b", `say "hi"`, ""} {
		if got := Quote(s); got != s {
			t.Errorf("Quote(%q) = %q, want it unchanged", s, got)
		}
	}
	got := Quote(hostile)
	if unsafeAt(got, false) >= 0 || strings.Contains(got, "\n") {
		t.Fatalf("Quote left a control character in %q", got)
	}
	want := "\"ci\\x1b]0;title\\a\\x1b[1A\\x1b[2K\\x1b]52;c;ZWNobyBoaQ==\\a\\u009b2J\\r\\u007f\\nfake row\\u202egnp.exe\\u2066x\\u2069\\u2028\\xff end\""
	if got != want {
		t.Errorf("Quote(hostile)\n got %s\nwant %s", got, want)
	}
	// Once quoted, a backslash or a quote of the value cannot fake an escape.
	if got := Quote("a\\x1b\"\x1b"); got != `"a\\x1b\"\x1b"` {
		t.Errorf("Quote: %s", got)
	}
}

func TestClean(t *testing.T) {
	for _, s := range []string{"ci", "👩\u200d💻", "Zoë", "a b"} {
		if !Clean(s) {
			t.Errorf("Clean(%q) = false", s)
		}
	}
	for _, s := range []string{"a\nb", "a\tb", "\x1b[2K", "a\u202eb", "\u200f", "\u061c", "\u2029", "\x7f", "\u0085", "\xff"} {
		if Clean(s) {
			t.Errorf("Clean(%q) = true", s)
		}
	}
}

func TestWriterEscapesAndKeepsLines(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	text := "line one\tcol\n" + hostile + "\nlast 👩\u200d💻 Zoë\n"
	// Byte by byte: a character split across writes is put back together.
	for i := 0; i < len(text); i++ {
		if n, err := w.Write([]byte{text[i]}); n != 1 || err != nil {
			t.Fatalf("write: %d %v", n, err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if i := unsafeAt(got, true); i >= 0 {
		t.Fatalf("the writer passed on %q at %d: %q", got[i:], i, got)
	}
	if !strings.HasPrefix(got, "line one\tcol\n") || !strings.HasSuffix(got, "\nlast 👩\u200d💻 Zoë\n") || strings.Count(got, "\n") != 4 {
		t.Errorf("lines changed: %q", got)
	}
	// In one write, the same.
	var one bytes.Buffer
	_, _ = NewWriter(&one).Write([]byte(text))
	if one.String() != got {
		t.Errorf("one write %q, byte by byte %q", one.String(), got)
	}
	// An unfinished character at the end is written by Flush, escaped.
	var tail bytes.Buffer
	tw := NewWriter(&tail)
	_, _ = tw.Write([]byte("x\xe2\x80"))
	if tail.String() != "x" {
		t.Errorf("before Flush: %q", tail.String())
	}
	_ = tw.Flush()
	if tail.String() != `x\xe2\x80` {
		t.Errorf("after Flush: %q", tail.String())
	}
}

// A JSON log line stays JSON, with the same value, through a Writer: JSON
// escapes C0 controls itself, and what the writer escapes (DEL, C1, bidi,
// the separators) it writes as \uNNNN, which JSON reads back the same.
func TestWriterKeepsJSON(t *testing.T) {
	value := "ok\u007f\u0085\u009b\u202e\u2066\u2028 end"
	line, _ := json.Marshal(map[string]string{"msg": "x", "name": value})
	var out bytes.Buffer
	_, _ = NewWriter(&out).Write(append(line, '\n'))
	if unsafeAt(out.String(), true) >= 0 {
		t.Fatalf("not escaped: %q", out.String())
	}
	var back map[string]string
	if err := json.Unmarshal(out.Bytes(), &back); err != nil || back["name"] != value {
		t.Fatalf("JSON through the writer: %v %q", err, back["name"])
	}
}
