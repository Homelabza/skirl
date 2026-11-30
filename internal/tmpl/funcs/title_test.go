// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/tz"
)

// TestTitle pins title to the answers of ntfy v2.38.2, whose title is
// golang.org/x/text/cases.Title(language.English). A sweep of every code point
// (as "a" r "a", r "a", "a" r r "a", "A" r and after a capital sigma) against
// ntfy found no difference.
func TestTitle(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"hello world", "Hello World"},
		{"hELLO wORLD", "Hello World"},
		{"HELLO", "Hello"},
		{"a", "A"},
		{"", ""},
		{" leading", " Leading"},
		{"trailing ", "Trailing "},
		{"multiple   spaces", "Multiple   Spaces"},
		{"don't stop", "Don't Stop"},
		{"o'neil", "O'neil"},
		{"rock-n-roll", "Rock-N-Roll"},
		{"snake_case_word", "Snake_case_word"},
		{"1st 2nd 3rd", "1St 2Nd 3Rd"},
		{"abc1def", "Abc1def"},
		{"a.b.c", "A.b.c"},
		{"a..b", "A..B"},
		{"e.g. i.e.", "E.g. I.e."},
		{"x:y", "X:y"},
		{"x::y", "X::Y"},
		{"it’s", "It’s"},
		{"a''b", "A''B"},
		{"ŉ", "ʼN"},
		{"ß straße", "Ss Straße"},
		{"ﬁsh ﬂ", "Fish Fl"},
		{"ǆemal ǅ Ǆ", "ǅemal ǅ ǅ"},
		{"İstanbul aİb", "İstanbul Ai\u0307b"},
		{"ΣΑΣ ΟΔΟΣ", "Σας Οδος"},
		{"σς ΑΣ", "Σς Ας"},
		{"ὐ ᾳ ᾀ ᾈ", "Υ\u0313 ᾼ ᾈ ᾈ"},
		{"ǰ ẖ", "J\u030c H\u0331"},
		{"über élan", "Über Élan"},
		{"日本abc", "日本Abc"},
		{"カタabc", "カタAbc"},
		{"ไทยabc", "ไทยAbc"},
		{"русский ЯЗЫК", "Русский Язык"},
		{"ελληνικά", "Ελληνικά"},
		{"ह\u093fन\u094dद\u0940 abc", "ह\u093fन\u094dद\u0940 Abc"},
		{"עברית abc", "עברית Abc"},
		{"a\u0301b", "A\u0301b"},
		{"e\u0301\u0301x", "E\u0301\u0301x"},
		{"a/b c\\d", "A/B C\\D"},
		{"\"quoted\" words", "\"Quoted\" Words"},
		{"(paren) [brack] {brace}", "(Paren) [Brack] {Brace}"},
		{"tab\there", "Tab\tHere"},
		{"new\nline", "New\nLine"},
		{"emoji😀ok", "Emoji😀Ok"},
		{"a,b;c", "A,B;C"},
		{"a+b=c", "A+B=C"},
		{"a@b#c$d", "A@B#C$D"},
		{"50%off", "50%Off"},
		{"#hashtag", "#Hashtag"},
		{"@mention", "@Mention"},
		{"v1.2.3", "V1.2.3"},
		{"x86_64", "X86_64"},
		{"u.s.a.", "U.s.a."},
		{"aΣ" + strings.Repeat("\u0301", 30) + "a", "Aσ" + strings.Repeat("\u0301", 30) + "a"},
		{"aΣ" + strings.Repeat("\u0301", 31) + "a", "Aς" + strings.Repeat("\u0301", 31) + "a"},
		{"ΑΣ'Α", "Ασ'α"},
		{"ΑΣ.", "Ας."},
		{"aΣ\u0301", "Aς\u0301"},
		{"aΣ^b", "Aσ^B"},
		{"aΣ\u00adb", "Aσ\u00adb"},
		{"aΣ'.b", "Aσ'.B"},
		{"aΣ''b", "Aσ''B"},
		{"ΣΣΣ", "Σσς"},
		{"aΣΣa", "Aσσa"},
		{"Σ", "Σ"},
		{"aΣ 1", "Aς 1"},
		{"Ὀδυσσεύς ΟΔΥΣΣΕΥΣ", "Ὀδυσσεύς Οδυσσευς"},
		{"ﬃ ﬀ ﬅ", "Ffi Ff St"},
		{"ⅰⅱ ⅲ", "Ⅰⅱ Ⅲ"},
		{"ⓐⓑ", "Ⓐⓑ"},
		{"ªb ºc", "ªb ºc"},
		{"ǈa", "ǈa"},
		{"ʰa", "ʰa"},
		{"ⅷx", "Ⅷx"},
		{"a\u200bb", "A\u200bB"},
		{"a\u200db", "A\u200db"},
		{"a\u00adb", "A\u00adb"},
		{"a\u2060b", "A\u2060b"},
		{"a·b", "A·b"},
		{"a‧b", "A‧b"},
		{"a·b", "A·b"},
		{"a\xffb \xffc", "A\xffB \xffC"},
	} {
		if got := title(tt.in); got != tt.want {
			t.Errorf("title(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestLoadLocation(t *testing.T) {
	ny, err := tz.Load("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if got := time.Unix(0, 0).In(ny).Format("2006-01-02 15:04 MST"); got != "1969-12-31 19:00 EST" {
		t.Errorf("New York: %s", got)
	}
	if again, _ := tz.Load("America/New_York"); again != ny {
		t.Error("location not cached")
	}
	for _, name := range []string{"", "UTC"} {
		if loc, err := tz.Load(name); err != nil || loc != time.UTC {
			t.Errorf("%q: %v, %v", name, loc, err)
		}
	}
	if loc, err := tz.Load("Local"); err != nil || loc != time.Local {
		t.Errorf("Local: %v, %v", loc, err)
	}
	for _, name := range []string{"Mars/Olympus", "america/new_york", "../../etc/passwd", "/etc/localtime", "America"} {
		if _, err := tz.Load(name); err == nil {
			t.Errorf("%q: no error", name)
		}
	}
	if got := (*Meter)(nil).dateInZone("15:04 MST", 0, "Nowhere/Special"); got != "00:00 UTC" {
		t.Errorf("unknown zone: %s", got)
	}
}
