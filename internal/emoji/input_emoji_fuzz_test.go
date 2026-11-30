// SPDX-License-Identifier: AGPL-3.0-only

//go:build fuzz

package emoji

// SEC1 input fuzz target (docs/specs/SEC1.md, "Input handling"): the
// publisher's tags (X-Tags, split on commas as internal/api parseTags
// does) turned into emoji. Only a tag that is exactly a short code may
// become an emoji, and the title is never changed but for the prefix.
//
//	go test -tags fuzz -run '^$' -fuzz '^FuzzEmojiTags$' -fuzztime 5m -parallel 2 ./internal/emoji/

import (
	"strings"
	"testing"
)

func FuzzEmojiTags(f *testing.F) {
	for _, s := range []string{"warning", "warning,skull", "Warning", " warning", ":warning:", "+1,-1,100", "south_africa",
		"rotating_light,,tada", "\x00", "warning​", "ｗａｒｎｉｎｇ"} {
		f.Add(s, "Disk full")
	}
	f.Fuzz(func(t *testing.T, tagList, title string) {
		var tags []string
		for _, tag := range strings.Split(tagList, ",") {
			if tag = strings.TrimSpace(tag); tag != "" {
				tags = append(tags, tag)
			}
		}
		want := ""
		for _, tag := range Tags(tags) {
			e, ok := codes[tag.Tag]
			if !ok || e != tag.Char {
				t.Fatalf("tag %q became %q", tag.Tag, tag.Char)
			}
			want += tag.Char + " "
		}
		if got := Prefix(tags, title); got != want+title {
			t.Fatalf("Prefix(%q, %q) = %q", tags, title, got)
		}
	})
}
