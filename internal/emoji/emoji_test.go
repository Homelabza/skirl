// SPDX-License-Identifier: AGPL-3.0-only

package emoji

import (
	"reflect"
	"testing"
)

// ntfy's documented examples (docs.ntfy.sh/publish/#tags-emojis), and more
// from its emoji table.
func TestShortCodes(t *testing.T) {
	for code, want := range map[string]string{
		"warning": "⚠️", "rotating_light": "🚨", "skull": "💀", "+1": "👍", "tada": "🎉",
		"partying_face": "🥳", "heavy_check_mark": "✔️", "loudspeaker": "📢", "no_entry": "⛔", "facepalm": "🤦",
		"triangular_flag_on_post": "🚩", "100": "💯", "-1": "👎", "south_africa": "🇿🇦",
	} {
		if got, ok := Of(code); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", code, got, ok, want)
		}
	}
	for _, not := range []string{"Warning", "WARNING", "backup", "", " warning", ":warning:"} {
		if e, ok := Of(not); ok {
			t.Errorf("%q is %q", not, e)
		}
	}
	if len(codes) != 1913 {
		t.Errorf("%d codes", len(codes))
	}
}

func TestTagsAndPrefix(t *testing.T) {
	tags := []string{"backup", "warning", "host-7", "skull"}
	if got := Tags(tags); !reflect.DeepEqual(got, []Tag{{"warning", "⚠️"}, {"skull", "💀"}}) {
		t.Fatalf("%v", got)
	}
	if got := Tags([]string{"backup"}); got == nil || len(got) != 0 {
		t.Fatalf("none: %#v", got)
	}
	if got := Prefix(tags, "Disk full"); got != "⚠️ 💀 Disk full" {
		t.Fatalf("%q", got)
	}
	if got := Prefix([]string{"backup"}, "Disk full"); got != "Disk full" {
		t.Fatalf("%q", got)
	}
}
