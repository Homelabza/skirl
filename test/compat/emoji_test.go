// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// docs.ntfy.sh/publish/#tags-emojis: tags that are emoji short codes are
// turned into emoji by the clients. ntfy's routes send the tags as given,
// with no emoji member (docs/specs/M6b.md, section 6); Skirl's own JSON
// adds one.
func TestTagsEmojiAsSent(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	want := []any{"warning", "rotating_light", "skull", "+1", "tada", "backup", "Warning"}
	for _, m := range []map[string]any{
		publish(t, tp, "x", map[string]string{"Tags": "warning,rotating_light,skull,+1,tada,backup,Warning"}),
		do(t, http.MethodPost, "/", `{"topic":"`+tp+`","message":"j","tags":["warning","rotating_light","skull","+1","tada","backup","Warning"]}`, nil).json(t),
	} {
		if !reflect.DeepEqual(m["tags"], want) {
			t.Errorf("tags %v", m["tags"])
		}
		if _, ok := m["emoji"]; ok {
			t.Errorf("emoji member: %v", m)
		}
	}
	if b := do(t, http.MethodGet, "/"+tp+"/json?poll=1", "", nil).body; strings.Contains(b, "emoji") || strings.Count(b, `"rotating_light"`) != 2 {
		t.Errorf("poll %s", b)
	}
}
