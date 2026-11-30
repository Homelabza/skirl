// SPDX-License-Identifier: AGPL-3.0-only

package shorten

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRunes(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"hello", 5, "hello"},
		{"hello world", 7, "hello…"},
		{"aéééé", 3, "aé…"},
		{"🙂🙂🙂", 2, "🙂…"},
		{"abc", 1, "…"},
		{"abc", 0, ""},
		{"abc", -1, ""},
		{"", 3, ""},
	} {
		if got := Runes(c.in, c.n); got != c.want {
			t.Errorf("Runes(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestBytes(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"hello", 5, "hello"},
		{"hello world", 8, "hello…"},
		{"a€€", 4, "a…"},
		{"a€€", 5, "a…"}, // 2 bytes and … would split the first €
		{"a€€", 6, "a…"},
		{"a€€", 7, "a€€"},
		{"a€€€", 7, "a€…"},
		{"abc", 2, ""},
		{"", 3, ""},
	} {
		if got := Bytes(c.in, c.n); got != c.want {
			t.Errorf("Bytes(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
	long := "a" + strings.Repeat("é", 3000)
	for n := 3; n < 50; n++ {
		if got := Bytes(long, n); len(got) > n || !utf8.ValidString(got) || !strings.HasSuffix(got, Ellipsis) {
			t.Fatalf("Bytes(long, %d) = %q", n, got)
		}
	}
}
