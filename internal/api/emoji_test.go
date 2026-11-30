// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// The native JSON names the tags that are emoji short codes; tags stays
// complete, and ntfy's routes are as ntfy sends them.
func TestEmojiInTheNativeJSON(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	m := hs.publish("emo", "x", map[string]string{"Tags": "warning,backup,skull,Warning"})
	if _, ok := m["emoji"]; ok {
		t.Fatalf("ntfy's answer gained emoji: %v", m)
	}
	if !reflect.DeepEqual(m["tags"], []any{"warning", "backup", "skull", "Warning"}) {
		t.Fatalf("tags %v", m["tags"])
	}
	page := decode(t, hs.api(http.MethodGet, "/api/v1/messages?topic=emo", "", admin).Body.Bytes())["messages"].([]any)
	got := page[0].(map[string]any)
	want := []any{map[string]any{"tag": "warning", "char": "⚠️"}, map[string]any{"tag": "skull", "char": "💀"}}
	if !reflect.DeepEqual(got["emoji"], want) || len(got["tags"].([]any)) != 4 {
		t.Fatalf("native %v %v", got["emoji"], got["tags"])
	}
	// None: an empty list, not null.
	hs.publish("emo", "plain", nil)
	if b := hs.api(http.MethodGet, "/api/v1/messages?topic=emo&limit=1", "", admin).Body.String(); !strings.Contains(b, `"emoji":[]`) {
		t.Fatalf("%s", b)
	}
	if b := hs.do(http.MethodGet, "/emo/json?poll=1", "", nil).Body.String(); strings.Contains(b, `"emoji"`) {
		t.Fatalf("poll %s", b)
	}
}
