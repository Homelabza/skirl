// SPDX-License-Identifier: AGPL-3.0-only

// Package emoji turns tags that are emoji short codes into emoji, as ntfy's
// clients do (docs/specs/M6b.md, section 6). It is decided on the server, so
// the web app and push notifications agree and the browser ships no table.
package emoji

//go:generate go run ../../scripts/genemoji -out gemoji.go

// Tag is a tag that is a short code, with its emoji.
type Tag struct {
	Tag  string `json:"tag"`
	Char string `json:"char"`
}

// Of returns the emoji of a short code. As in ntfy's clients the code must
// match exactly ("Warning" is not "warning").
func Of(tag string) (string, bool) {
	e, ok := codes[tag]
	return e, ok
}

// Tags returns the tags that are short codes, in order, with their emoji;
// an empty (not nil) list when none are.
func Tags(tags []string) []Tag {
	out := []Tag{}
	for _, t := range tags {
		if e, ok := codes[t]; ok {
			out = append(out, Tag{Tag: t, Char: e})
		}
	}
	return out
}

// Prefix puts the emoji of tags in front of s, as ntfy's clients show a
// title: "⚠️ 💀 Disk full". s is returned as it is when no tag is a code.
func Prefix(tags []string, s string) string {
	p := ""
	for _, t := range Tags(tags) {
		p += t.Char + " "
	}
	return p + s
}
