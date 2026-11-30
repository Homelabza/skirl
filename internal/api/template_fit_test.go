// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

// docs/specs/T3.md, D12: a long Slack- or Discord-style post arrives
// shortened, every cut at a character boundary and marked with "…",
// instead of being refused with 40041. A saved template of one's own is
// still refused, as in ntfy.
func TestSlackAndDiscordShortenLongPosts(t *testing.T) {
	hs := newHarness(t)
	// "a" first, so a cut by bytes would split an "é".
	long := "a" + strings.Repeat("é", 1600)
	fields := make([]map[string]any, 10)
	blocks := make([]map[string]any, 10)
	for i := range fields {
		fields[i] = map[string]any{"title": "Field", "value": long}
		blocks[i] = map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": long}}
	}
	slack, _ := json.Marshal(map[string]any{"text": long, "attachments": []any{map[string]any{"title": long, "text": long, "fields": fields}}, "blocks": blocks})
	embeds := []any{map[string]any{"title": long, "description": long, "fields": fields, "footer": map[string]any{"text": long}}}
	for i := range fields {
		fields[i] = map[string]any{"name": "Field", "value": long}
	}
	discord, _ := json.Marshal(map[string]any{"content": long, "embeds": embeds})

	if r := wrap(hs.do(http.MethodPost, "/slk?template=slack", string(slack), nil)); r.code != 200 || r.body != "ok" {
		t.Fatalf("slack: %d %s", r.code, r.body)
	}
	if r := wrap(hs.do(http.MethodPost, "/dsc?template=discord", string(discord), nil)); r.code != 204 {
		t.Fatalf("discord: %d %s", r.code, r.body)
	}
	for _, topic := range []string{"slk", "dsc"} {
		m := decode(t, hs.do(http.MethodGet, "/"+topic+"/json?poll=1", "", nil).Body.Bytes())
		for _, part := range []string{"title", "message"} {
			s, _ := m[part].(string)
			if !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) || len(s) > 4096 || !strings.Contains(s, "…") {
				t.Errorf("%s %s: %d bytes, ends %q", topic, part, len(s), s[max(0, len(s)-20):])
			}
		}
		if s := m["message"].(string); !strings.HasSuffix(s, "…") {
			t.Errorf("%s: the message is not shortened to fit: ends %q", topic, s[max(0, len(s)-20):])
		}
	}

	// A saved template of one's own that makes too much is refused, as in ntfy.
	admin := hs.adminSession()
	if r := wrap(hs.api(http.MethodPut, "/api/v1/admin/templates/mine", `{"message": "{{ .text }}{{ .text }}"}`, admin)); r.code != 201 {
		t.Fatalf("put %d %s", r.code, r.body)
	}
	assertError(t, hs.do(http.MethodPost, "/slk?template=mine", string(slack), nil), 400, 40041)
}
