// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// actionsOf publishes with an X-Actions header and returns the actions with
// their generated ids removed (after checking them).
func actionsOf(t *testing.T, header string) []any {
	t.Helper()
	m := publish(t, topic(t), "x", map[string]string{"Actions": header})
	as, _ := m["actions"].([]any)
	for _, a := range as {
		am := a.(map[string]any)
		if id, _ := am["id"].(string); len(id) != 10 {
			t.Errorf("action id %q", id)
		}
		delete(am, "id")
	}
	return as
}

type obj = map[string]any

// docs.ntfy.sh/publish/#action-buttons
func TestActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		header string
		want   []any
	}{
		{"view, Open portal, https://home.nest.com/, clear=true",
			[]any{obj{"action": "view", "label": "Open portal", "url": "https://home.nest.com/", "clear": true}}},
		{`view, Open portal, https://home.nest.com/, clear=true; http, Turn down, https://api.nest.com/, body='{"temperature": 65}'`,
			[]any{
				obj{"action": "view", "label": "Open portal", "url": "https://home.nest.com/", "clear": true},
				obj{"action": "http", "label": "Turn down", "url": "https://api.nest.com/", "clear": false, "body": `{"temperature": 65}`},
			}},
		{"action=http, label=Close, url=https://x.lan/, method=PUT, headers.Authorization=Bearer abc, headers.X-A=b, body=hi",
			[]any{obj{"action": "http", "label": "Close", "url": "https://x.lan/", "clear": false, "method": "PUT",
				"headers": obj{"Authorization": "Bearer abc", "X-A": "b"}, "body": "hi"}}},
		{"broadcast, Take picture, extras.cmd=pic, extras.camera=front, intent=com.x.Y",
			[]any{obj{"action": "broadcast", "label": "Take picture", "clear": false, "intent": "com.x.Y",
				"extras": obj{"cmd": "pic", "camera": "front"}}}},
		{"copy, Copy code, 123456",
			[]any{obj{"action": "copy", "label": "Copy code", "clear": false, "value": "123456"}}},
		{`view, "A, b; c", 'https://x.com/?a=1,2'`,
			[]any{obj{"action": "view", "label": "A, b; c", "url": "https://x.com/?a=1,2", "clear": false}}},
		{"view, a, https://a, clear=yes",
			[]any{obj{"action": "view", "label": "a", "url": "https://a", "clear": true}}},
		{`[{"action":"view","label":"Open","url":"https://x.com"}]`,
			[]any{obj{"action": "view", "label": "Open", "url": "https://x.com", "clear": false}}},
	}
	for _, c := range cases {
		if got := actionsOf(t, c.header); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got  %v\n want %v", c.header, got, c.want)
		}
	}
}

func TestActionErrors(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for header, detail := range map[string]string{
		"view, a, https://a; view, b, https://b; view, c, https://c; view, d, https://d": "only 3 actions allowed",
		"launch, a, https://a":        "term 'https://a' unknown",
		"view":                        "parameter 'label' is required",
		"view, Label":                 "parameter 'url' is required for action 'view'",
		"copy, Label":                 "parameter 'value' is required for action 'copy'",
		"view, a, https://a, foo=bar": "key 'foo' unknown",
		`[{"action":`:                 "JSON error",
	} {
		r := do(t, http.MethodPost, "/"+tp, "x", map[string]string{"Actions": header})
		wantError(t, r, 400, 40018)
		if msg, _ := r.json(t)["error"].(string); !strings.HasPrefix(msg, "invalid request: actions invalid; ") || !strings.Contains(msg, detail) {
			t.Errorf("%s: error %q, want it to mention %q", header, msg, detail)
		}
	}
}

// docs.ntfy.sh/publish/#publish-as-json
func TestJSONPublish(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	r := do(t, http.MethodPost, "/", `{"topic":"`+tp+`","message":"json msg","title":"jt","tags":["a","b"],"priority":4,
		"click":"https://c","icon":"https://i/x.png","markdown":true,
		"actions":[{"action":"view","label":"L","url":"https://u"}],"sequence_id":"js1","nope":1}`, nil)
	if r.status != 200 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	m := r.json(t)
	for k, want := range map[string]any{
		"topic": tp, "message": "json msg", "title": "jt", "priority": 4.0, "click": "https://c",
		"icon": "https://i/x.png", "content_type": "text/markdown", "sequence_id": "js1", "tags": []any{"a", "b"},
	} {
		if !reflect.DeepEqual(m[k], want) {
			t.Errorf("%s = %v, want %v", k, m[k], want)
		}
	}
	if as, _ := m["actions"].([]any); len(as) != 1 {
		t.Errorf("actions %v", m["actions"])
	}

	if m := do(t, http.MethodPut, "/", `{"topic":"`+tp+`","message":"put json"}`, nil).json(t); m["message"] != "put json" {
		t.Errorf("PUT: %v", m)
	}
	if m := do(t, http.MethodPost, "/", `{"topic":"`+tp+`"}`, nil).json(t); m["message"] != "triggered" {
		t.Errorf("no message: %v", m)
	}
	// JSON fields win over headers; headers fill in what the JSON leaves out.
	if m := do(t, http.MethodPost, "/", `{"topic":"`+tp+`","title":"json"}`, map[string]string{"Title": "hdr"}).json(t); m["title"] != "json" {
		t.Errorf("JSON should win: %v", m)
	}
	if m := do(t, http.MethodPost, "/", `{"topic":"`+tp+`"}`, map[string]string{"Title": "hdr"}).json(t); m["title"] != "hdr" {
		t.Errorf("header should fill in: %v", m)
	}
}

func TestJSONPublishErrors(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for body, code := range map[string]int{
		`{"message":"x"}`:               40009,
		`{"topic":"a.b","message":"x"}`: 40009,
		`{"topic":`:                     40024,
		`hello`:                         40024,
		`{"topic":"` + tp + `","priority":"high"}`: 40024,
		`{"topic":"` + tp + `","priority":9}`:      40007,
	} {
		wantError(t, do(t, http.MethodPost, "/", body, nil), 400, code)
	}
}
