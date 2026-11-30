// SPDX-License-Identifier: AGPL-3.0-only

package tmpl

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/tmpl/funcs"
)

// The rules of generic.go, one case each; the corpus (corpus_test.go)
// shows them on real payloads.
func TestGuessBody(t *testing.T) {
	cases := []struct {
		name string
		body string
		want Guess
	}{
		{"names at the top level", `{"title":"Backup done","message":"14 VMs, no errors.","severity":"info","url":"https://nas.example.com/b/1"}`,
			Guess{Title: "Backup done", Message: "14 VMs, no errors.", Priority: "2", Click: "https://nas.example.com/b/1",
				From: GuessFrom{Title: "title", Message: "message", Priority: "severity", Link: "url"}}},
		{"one level down, any case", `{"Data":{"Subject":"Disk 3 failing","Details":"SMART 5 rising","Level":"critical"}}`,
			Guess{Title: "Disk 3 failing", Message: "SMART 5 rising", Priority: "5", Tags: "warning",
				From: GuessFrom{Title: "Data.Subject", Message: "Data.Details", Priority: "Data.Level"}}},
		{"no text: the plain fields, in order", `{"node":"pve-01","load":4.2,"ok":false,"nested":{"a":1},"empty":""}`,
			Guess{Message: "node: pve-01\nload: 4.2\nok: false"}},
		{"a status of 0 or 1 is not a priority", `{"name":"web","status":1,"msg":"up"}`,
			Guess{Title: "web", Message: "up", From: GuessFrom{Title: "name", Message: "msg"}}},
		{"a priority of 1 to 5 is one", `{"name":"x","priority":5,"msg":"y"}`,
			Guess{Title: "x", Message: "y", Priority: "5", From: GuessFrom{Title: "name", Message: "msg", Priority: "priority"}}},
		{"a link only when it is http(s)", `{"name":"x","url":"javascript:alert(1)","link":"ftp://a","href":"https://ok.example"}`,
			Guess{Title: "x", Message: "url: javascript:alert(1)\nlink: ftp://a", Click: "https://ok.example",
				From: GuessFrom{Title: "name", Link: "href"}}},
		{"not JSON: the text", "Nightly backup finished\nwith 0 errors", Guess{Message: "Nightly backup finished\nwith 0 errors"}},
		{"an empty object", `{}`, Guess{Message: "An empty message."}},
		{"only nested values", `{"a":{"b":{"c":1}},"d":[1,2]}`, Guess{Message: "Fields: a, d"}},
	}
	for _, c := range cases {
		if got := GuessBody(jsonBody(c.body)); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// An alert and its recovery share a sequence id only when there is one id
// and one state that fires and recovers.
func TestGuessSequence(t *testing.T) {
	down := GuessBody(jsonBody(`{"monitor_id":"m-7","status":"down","name":"Mail"}`))
	up := GuessBody(jsonBody(`{"monitor_id":"m-7","status":"up","name":"Mail"}`))
	if down.SequenceID == "" || down.SequenceID != up.SequenceID || !strings.HasPrefix(down.SequenceID, "auto-") {
		t.Errorf("down %q, up %q", down.SequenceID, up.SequenceID)
	}
	if down.Tags != "warning" || up.Tags != "white_check_mark" || down.Priority != "4" || up.Priority != "2" {
		t.Errorf("down %+v, up %+v", down, up)
	}
	for _, body := range []string{
		`{"monitor_id":"m-7","name":"Mail"}`,                           // no state
		`{"status":"down","name":"Mail"}`,                              // no id
		`{"id":"a","uuid":"b","status":"down"}`,                        // two ids
		`{"id":"a","status":"down","state":"up"}`,                      // two states
		`{"id":"a","status":"merged"}`,                                 // not a state that fires and recovers
		`{"id":"a","status":"down","data":{"id":"b","status":"down"}}`, // two ids, one level apart
	} {
		if g := GuessBody(jsonBody(body)); g.SequenceID != "" {
			t.Errorf("%s: sequence %q, want none", body, g.SequenceID)
		}
	}
}

// A list: its first five items in one message, the highest priority.
func TestGuessList(t *testing.T) {
	g := GuessBody(jsonBody(`[{"title":"a","level":"warning"},{"title":"b","level":"critical"},{"title":"c"},{"title":"d"},{"title":"e"},{"title":"f"},{"title":"g"}]`))
	want := Guess{Title: "a · 7 items", Message: "• a\n• b\n• c\n• d\n• e\n…and 2 more", Priority: "5", Tags: "warning"}
	if g != want {
		t.Errorf("got %+v\nwant %+v", g, want)
	}
	if one := GuessBody(jsonBody(`[{"title":"only","msg":"one"}]`)); one.Title != "only" || one.Message != "one" {
		t.Errorf("%+v", one)
	}
}

// Long values are cut, and nothing goes over the message limit.
func TestGuessLimits(t *testing.T) {
	long := strings.Repeat("é", 5000)
	g := GuessBody(jsonBody(`{"title":"` + long + `","message":"` + long + `"}`))
	if len(g.Message) > MaxMessageBytes || !strings.HasSuffix(g.Message, "…") || len([]rune(g.Title)) > guessTitleRunes {
		t.Errorf("title %d runes, message %d bytes", len([]rune(g.Title)), len(g.Message))
	}
	var b strings.Builder
	b.WriteString("{")
	for i := range 20 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"f` + strings.Repeat("x", i) + `":"` + strings.Repeat("v", 300) + `"`)
	}
	b.WriteString("}")
	g = GuessBody(jsonBody(b.String()))
	lines := strings.Split(g.Message, "\n")
	if len(lines) != guessLines+1 || lines[guessLines] != "…and 8 more" || len([]rune(lines[0])) > guessValueRunes+10 {
		t.Errorf("%d lines, last %q, first %d runes", len(lines), lines[len(lines)-1], len([]rune(lines[0])))
	}
	if g := GuessBody(jsonBody(strings.Repeat("[", 100) + strings.Repeat("]", 100))); g.Message == "" {
		t.Error("deep nesting: an empty message")
	}
}

// The forms the template builder writes (web/src/topic/captureTemplate.ts,
// whose tests show the same text) render, and a message missing a value,
// or holding null where an object was, still renders.
func TestBuiltTemplateForms(t *testing.T) {
	f := &File{
		Title:    ptr("{{- /* The title: monitor.name in the message. */ -}}\n{{- with .monitor }}{{ with .name }}{{ . }}{{ end }}{{ end }}"),
		Message:  ptr("{{- /* The message. */ -}}\n{{- with .heartbeat }}{{ with .msg }}Status: {{ . }}\\n{{ end }}{{ end -}}\n{{- with .monitor }}{{ with (index . \"last-check\") }}{{ . }}\\n{{ end }}{{ end -}}\n{{- with .alerts }}{{ if gt (len .) 1 }}{{ with (index . 1) }}{{ with .id }}{{ . }}\\n{{ end }}{{ end }}{{ end }}{{ end -}}"),
		Priority: ptr("{{- /* The priority. */ -}}\n{{- with .heartbeat }}{{ $v := toString .status }}{{ if eq $v \"0\" }}5{{ else if eq $v \"1\" }}2{{ end }}{{ end }}"),
		Tags:     ptr("{{- /* The tags. */ -}}\n{{- with .monitor }}{{ with .name }}{{ . }},{{ end }}{{ end -}}"),
		Click:    ptr(`{{ auto "link" }}`),
	}
	e := New(Funcs{Map: funcs.Map, Printable: funcs.Printable})
	if part, err := e.CheckFile(f); err != nil {
		t.Fatalf("%s: %v", part, err)
	}
	for _, c := range []struct{ body, title, message, priority string }{
		{`{"heartbeat":{"status":0,"msg":"timeout"},"monitor":{"name":"Mail","last-check":"12:00","url":"https://m.example.com"},"alerts":[{"id":"a"},{"id":"b"}]}`, "Mail", "Status: timeout\n12:00\nb", "5"},
		{`{"heartbeat":{"status":1},"monitor":null,"alerts":[{"id":"a"}]}`, "", "", "2"},
		{`{}`, "", "", ""},
	} {
		r, err := e.Begin(context.Background(), []byte(c.body), http.Header{})
		if err != nil {
			t.Fatal(err)
		}
		out, err := r.File("built", f, nil, "")
		r.Close()
		if err != nil {
			t.Fatalf("%s: %v", c.body, err)
		}
		if out.Title != c.title || out.Message != c.message || out.Priority != c.priority {
			t.Errorf("%s: %+v", c.body, out)
		}
	}
}

func ptr(s string) *string { return &s }

// jsonBody is a test body sent as JSON.
func jsonBody(s string) ([]byte, string) { return []byte(s), "application/json" }

// A form is its fields; a field holding JSON is that JSON.
func TestGuessForm(t *testing.T) {
	g := GuessBody([]byte("message=The+garage+door+is+open.&title=Home+Assistant"), "application/x-www-form-urlencoded")
	if g.Title != "Home Assistant" || g.Message != "The garage door is open." {
		t.Errorf("%+v", g)
	}
	g = GuessBody([]byte("payload=%7B%22Subject%22%3A%22Problem%3A+High+CPU%22%2C%22Message%22%3A%22CPU+at+97%25%22%2C%22Severity%22%3A%22High%22%7D"), "")
	if g.Title != "Problem: High CPU" || g.Message != "CPU at 97%" || g.Priority != "4" || g.From.Title != "payload.Subject" {
		t.Errorf("%+v", g)
	}
	if g := GuessBody([]byte("just some words = not a form"), "text/plain"); g.Message != "just some words = not a form" {
		t.Errorf("%+v", g)
	}
}

// The name of what happened can say it is over, whatever level it repeats.
func TestGuessRecovery(t *testing.T) {
	g := GuessBody(jsonBody(`{"eventType":"HealthRestored","level":"error","message":"Unable to reach qBittorrent"}`))
	if g.Priority != "2" || g.Tags != "white_check_mark" || g.From.Priority != "eventType" {
		t.Errorf("%+v", g)
	}
	if g := GuessBody(jsonBody(`{"type":"BackupFinished","level":"error"}`)); g.Priority != "4" {
		t.Errorf("not a recovery: %+v", g)
	}
	if got := words("ALERT_STATE_EVENT_END healthRestored x.y"); strings.Join(got, ",") != "alert,state,event,end,health,restored,x,y" {
		t.Errorf("%v", got)
	}
}

// A text wrapped whole in a code fence loses the fence; one with code inside keeps it.
func TestGuessUnfence(t *testing.T) {
	if g := GuessBody(jsonBody("{\"text\":\"``` \\nDetails\\n=======\\nok```\",\"type\":\"mrkdwn\"}")); g.Message != "Details\n=======\nok" || g.Title != "" {
		t.Errorf("%+v", g)
	}
	if g := GuessBody(jsonBody(`{"text":"Run this: ` + "```ls```" + ` then that"}`)); !strings.Contains(g.Message, "```ls```") {
		t.Errorf("%+v", g)
	}
}
