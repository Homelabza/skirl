// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func noIDs(as []action) []action {
	for i := range as {
		as[i].ID = ""
	}
	return as
}

// The header examples from docs.ntfy.sh/publish/#action-buttons, with the
// results ntfy v2.38.2 returned for them.
func TestParseActionsDocExamples(t *testing.T) {
	tests := []struct {
		in   string
		want []action
	}{
		{"view, Open portal, https://home.nest.com/, clear=true",
			[]action{{Action: "view", Label: "Open portal", URL: "https://home.nest.com/", Clear: true}}},
		{`view, Open portal, https://home.nest.com/, clear=true; http, Turn down, https://api.nest.com/, body='{"temperature": 65}'`,
			[]action{
				{Action: "view", Label: "Open portal", URL: "https://home.nest.com/", Clear: true},
				{Action: "http", Label: "Turn down", URL: "https://api.nest.com/", Body: `{"temperature": 65}`},
			}},
		{"action=http, label=Close, url=https://x.lan/, method=PUT, headers.Authorization=Bearer abc, headers.X-A=b, body=hi",
			[]action{{Action: "http", Label: "Close", URL: "https://x.lan/", Method: "PUT",
				Headers: map[string]string{"Authorization": "Bearer abc", "X-A": "b"}, Body: "hi"}}},
		{`http, Close door, https://api.mygarage.lan/, method=PUT, headers.Authorization=Bearer zAzsx1sk.., body={"action": "close"}`,
			[]action{{Action: "http", Label: "Close door", URL: "https://api.mygarage.lan/", Method: "PUT",
				Headers: map[string]string{"Authorization": "Bearer zAzsx1sk.."}, Body: `{"action": "close"}`}}},
		{"broadcast, Take picture, extras.cmd=pic, extras.camera=front, intent=com.x.Y",
			[]action{{Action: "broadcast", Label: "Take picture", Intent: "com.x.Y",
				Extras: map[string]string{"cmd": "pic", "camera": "front"}}}},
		{"copy, Copy code, 123456",
			[]action{{Action: "copy", Label: "Copy code", Value: "123456"}}},
		{`view, "A, b; c", 'https://x.com/?a=1,2'`,
			[]action{{Action: "view", Label: "A, b; c", URL: "https://x.com/?a=1,2"}}},
		{"view, Search, https://x.com/?q=a=b",
			[]action{{Action: "view", Label: "Search", URL: "https://x.com/?q=a=b"}}},
		{"view, a, https://a, clear=yes", []action{{Action: "view", Label: "a", URL: "https://a", Clear: true}}},
		{`[{"action":"view","label":"Open","url":"https://x.com"}]`,
			[]action{{Action: "view", Label: "Open", URL: "https://x.com"}}},
		{"", nil},
	}
	for _, tt := range tests {
		got, err := parseActions(tt.in)
		if err != nil {
			t.Errorf("%s: %v", tt.in, err)
			continue
		}
		for _, a := range got {
			if len(a.ID) != actionIDLen {
				t.Errorf("%s: action id %q", tt.in, a.ID)
			}
		}
		if !reflect.DeepEqual(noIDs(got), tt.want) {
			t.Errorf("%s:\n got  %+v\n want %+v", tt.in, got, tt.want)
		}
	}
}

func TestParseActionsErrors(t *testing.T) {
	tests := map[string]string{
		"view, a, https://a; view, b, https://b; view, c, https://c; view, d, https://d": "only 3 actions allowed",
		"launch, a, https://a":            "term 'https://a' unknown",
		"VIEW, a, https://a":              "term 'https://a' unknown",
		"launch, a":                       "action 'launch' unknown",
		"view":                            "parameter 'label' is required",
		"view, Label":                     "parameter 'url' is required for action 'view'",
		"http, Label":                     "parameter 'url' is required for action 'http'",
		"copy, Label":                     "parameter 'value' is required for action 'copy'",
		"view, a, https://a, foo=bar":     "key 'foo' unknown",
		"view, a, https://a, clear=maybe": "parameter 'clear'",
		`[{"action":`:                     "JSON error: unexpected end of JSON input",
		`[{"action":"view","label":"x"}]`: "parameter 'url' is required",
	}
	for in, want := range tests {
		_, err := parseActions(in)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to contain %q", in, err, want)
			continue
		}
		if !strings.HasPrefix(err.Error(), "invalid request: actions invalid; ") {
			t.Errorf("%s: %q lacks ntfy's prefix", in, err)
		}
		if ae := (*apiError)(nil); !errors.As(err, &ae) || ae.Code != 40018 {
			t.Errorf("%s: want code 40018, got %v", in, err)
		}
	}
}

func TestActionIDsAreFresh(t *testing.T) {
	a, _ := parseActions("view, a, https://a")
	b, _ := parseActions("view, a, https://a")
	if a[0].ID == b[0].ID {
		t.Fatal("two parses produced the same action id")
	}
}
