// SPDX-License-Identifier: AGPL-3.0-only

package funcs

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// title maps s to title case the way ntfy's title does (it uses
// golang.org/x/text/cases.Title(language.English), which Skirl does not
// depend on): the first cased letter of each word is mapped to title case and
// every later cased letter of the word to lower case. Unlike strings.Title, the
// rest of each word is lowered: "hELLO wORLD" is "Hello World".
//
// Words follow an approximation of Unicode's word boundaries (UAX #29), the
// same one x/text uses:
//   - letters, digits, combining marks, format characters and connector
//     punctuation such as "_" continue a word, so "1st" is "1St" and "a_b" is
//     "A_b";
//   - a "mid" character (an apostrophe, ".", ":", "·" and a few more) continues
//     a word, so "don't" is "Don't" and "a.b" is "A.b", but two in a row end
//     it: "a..b" is "A..B";
//   - anything else ends a word: spaces, "-", ",", "/", symbols, ideographs,
//     kana and invalid UTF-8.
//
// Mappings are Unicode's full ones: "ß" at the start of a word is "Ss" and "ﬁ"
// is "Fi"; "İ" inside a word is "i̇"; a Greek capital sigma inside a word is
// "ς" at its end and "σ" elsewhere.
//
// A character's title case can be three times as long (U+0390 is three
// characters in title case), and the deadline is checked as it goes.
func title(s string) string { return (*Meter)(nil).title(s) }

func (m *Meter) title(s string) string {
	m.reserve(3 * int64(len(s)))
	var b strings.Builder
	b.Grow(len(s))
	inWord := false  // a cased letter of the current word has been written
	prevMid := false // the previous rune was a mid character
	for i, n := 0, 0; i < len(s); n++ {
		if n&1023 == 0 {
			m.check()
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 { // invalid UTF-8: copied, and ends the word
			b.WriteByte(s[i])
			i++
			inWord, prevMid = false, false
			continue
		}
		mid := isMidRune(r)
		if prevMid && mid {
			inWord = false
		}
		prevMid = mid
		i += size
		switch {
		case !isCased(r):
			b.WriteRune(r)
			if !mid && !continuesWord(r) {
				inWord = false
			}
		case !inWord:
			b.WriteString(titleRune(r))
			inWord = true
		case r == 'Σ':
			i = lowerSigma(&b, s, i, &inWord)
			prevMid = false
		case r == 'İ':
			b.WriteString("i\u0307") // i and a combining dot above
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// lowerSigma writes the lower case of a capital sigma inside a word that ends
// at s[i:]: final "ς" unless a cased letter follows after at most 30 case
// ignorable characters, which it copies. It returns the index of the next rune
// to map.
func lowerSigma(b *strings.Builder, s string, i int, inWord *bool) int {
	end, sigma := i, "ς"
	for n := 0; n <= 30 && end < len(s); n++ {
		r, size := utf8.DecodeRuneInString(s[end:])
		if r == utf8.RuneError && size == 1 || !isCaseIgnorable(r) {
			if isCased(r) {
				sigma = "σ"
			}
			break
		}
		end += size
	}
	b.WriteString(sigma)
	prevMid := false
	for _, r := range s[i:end] {
		mid := isMidRune(r)
		if prevMid && mid || !mid && !isCased(r) && !continuesWord(r) {
			*inWord = false
		}
		prevMid = mid
		b.WriteRune(r)
	}
	return end
}

// isCased reports whether r has Unicode's Cased property.
func isCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.In(r, unicode.Other_Lowercase, unicode.Other_Uppercase)
}

// isCaseIgnorable reports whether r has Unicode's Case_Ignorable property.
func isCaseIgnorable(r rune) bool {
	return isMidRune(r) || unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

// isMidRune reports whether r has the Word_Break property MidLetter, MidNumLet
// or Single_Quote: it may join two parts of one word.
func isMidRune(r rune) bool {
	switch r {
	case '\'', '.', ':', '·', 0x0387, 0x055F, 0x05F4, 0x2018, 0x2019, 0x2024, 0x2027,
		0xFE13, 0xFE52, 0xFE55, 0xFF07, 0xFF0E, 0xFF1A:
		return true
	}
	return false
}

// continuesWord reports whether an uncased r that is not a mid character
// belongs to a word (Word_Break ALetter, Hebrew_Letter, Numeric, Extend,
// ExtendNumLet, Format or ZWJ) rather than ending it.
func continuesWord(r rune) bool {
	switch {
	case r == 0x200B: // zero width space
		return false
	case r == 0x202F || r >= 0x1F3FB && r <= 0x1F3FF: // narrow no-break space; emoji modifiers
		return true
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Cf):
		return true
	case unicode.IsLetter(r) || unicode.Is(unicode.Nl, r):
		return !unicode.In(r, noWordLetters...) && !inRanges(r, kanaMarks)
	}
	return inRanges(r, wordSymbols)
}

// noWordLetters are letters that do not continue a word: ideographs, kana,
// and the scripts written without spaces between words.
var noWordLetters = []*unicode.RangeTable{
	unicode.Ideographic, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao,
	unicode.Myanmar, unicode.Khmer, unicode.Tai_Le, unicode.New_Tai_Lue,
	unicode.Tai_Tham, unicode.Tai_Viet, unicode.Ahom,
}

// kanaMarks are the kana repeat and length marks outside the Katakana
// script, as pairs of first and last rune.
var kanaMarks = []rune{0x3031, 0x3035, 0x30FC, 0x30FC, 0xFF70, 0xFF70}

// wordSymbols are the symbols and punctuation that Unicode counts as letters
// or digits for word breaking, as pairs of first and last rune.
var wordSymbols = []rune{
	0x00B8, 0x00B8, 0x02C2, 0x02C5, 0x02D2, 0x02D7, 0x02DE, 0x02DF, 0x02E5, 0x02EB,
	0x02ED, 0x02ED, 0x02EF, 0x02FF, 0x055A, 0x055C, 0x055E, 0x055E, 0x058A, 0x058A,
	0x05F3, 0x05F3, 0x066B, 0x066B, 0x19DA, 0x19DA, 0xA708, 0xA716, 0xA720, 0xA721,
	0xA789, 0xA78A, 0xAB5B, 0xAB5B,
}

func inRanges(r rune, pairs []rune) bool {
	for i := 0; i+1 < len(pairs); i += 2 {
		if r >= pairs[i] && r <= pairs[i+1] {
			return true
		}
	}
	return false
}

// titleRune returns the title case of r, with Unicode's full mappings where a
// letter's title case is more than one rune.
func titleRune(r rune) string {
	if m, ok := fullTitle[r]; ok {
		return m
	}
	return string(unicode.ToTitle(r))
}

// fullTitle holds the title cases longer than one rune (Unicode
// SpecialCasing.txt, unconditional mappings).
var fullTitle = map[rune]string{
	0x00DF: "Ss", 0x0149: "ʼN", 0x01F0: "J̌",
	0x0390: "Ϊ́", 0x03B0: "Ϋ́", 0x0587: "Եւ",
	0x1E96: "H̱", 0x1E97: "T̈", 0x1E98: "W̊", 0x1E99: "Y̊", 0x1E9A: "Aʾ",
	0x1F50: "Υ̓", 0x1F52: "Υ̓̀", 0x1F54: "Υ̓́",
	0x1F56: "Υ̓͂",
	0x1FB2: "Ὰͅ", 0x1FB4: "Άͅ", 0x1FB6: "Α͂", 0x1FB7: "ᾼ͂",
	0x1FC2: "Ὴͅ", 0x1FC4: "Ήͅ", 0x1FC6: "Η͂", 0x1FC7: "ῌ͂",
	0x1FD2: "Ϊ̀", 0x1FD3: "Ϊ́", 0x1FD6: "Ι͂",
	0x1FD7: "Ϊ͂",
	0x1FE2: "Ϋ̀", 0x1FE3: "Ϋ́", 0x1FE4: "Ρ̓",
	0x1FE6: "Υ͂", 0x1FE7: "Ϋ͂",
	0x1FF2: "Ὼͅ", 0x1FF4: "Ώͅ", 0x1FF6: "Ω͂", 0x1FF7: "ῼ͂",
	0xFB00: "Ff", 0xFB01: "Fi", 0xFB02: "Fl", 0xFB03: "Ffi", 0xFB04: "Ffl", 0xFB05: "St", 0xFB06: "St",
	0xFB13: "Մն", 0xFB14: "Մե", 0xFB15: "Մի", 0xFB16: "Վն",
	0xFB17: "Մխ",
}
