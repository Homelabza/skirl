// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"encoding/base64"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/tmpl"
)

func TestTemplateInline(t *testing.T) {
	hs := newHarness(t)
	h := map[string]string{"Template": "yes", "Message": `{{ .alert.name | upper }} at {{ .alert.value }}\n{{ .missing }}`, "Title": "{{ .alert.host }}", "Priority": "{{ .alert.prio }}"}
	m := hs.publish("tpl", `{"alert": {"name": "disk", "value": 93.5, "host": "nas01", "prio": "high"}}`, h)
	if m["message"] != "DISK at 93.5\n<no value>" || m["title"] != "nas01" || m["priority"] != float64(4) {
		t.Fatalf("%v", m)
	}
	// Every form: header, query, the short names; and 1, true, and even no.
	for _, c := range []struct {
		path   string
		header map[string]string
	}{
		{"/tpl?template=yes&message=%7B%7B.a%7D%7D", nil},
		{"/tpl?tpl=1&m=%7B%7B.a%7D%7D", nil},
		{"/tpl?m=%7B%7B.a%7D%7D", map[string]string{"X-Template": "true"}},
		{"/tpl?m=%7B%7B.a%7D%7D", map[string]string{"Tpl": "no"}},
	} {
		rec := hs.do(http.MethodPost, c.path, `{"a": "x"}`, c.header)
		if m := decode(t, rec.Body.Bytes()); rec.Code != 200 || m["message"] != "x" {
			t.Errorf("%s %v: %d %s", c.path, c.header, rec.Code, rec.Body)
		}
	}
	// An empty rendered message is "triggered", as ntfy stores it.
	if m := hs.publish("tpl", `{}`, map[string]string{"Template": "yes"}); m["message"] != "triggered" {
		t.Fatalf("empty: %v", m)
	}
	// Without a template a "\n" in X-Message is a newline too (as ntfy).
	if m := hs.publish("tpl", "", map[string]string{"Message": `one\ntwo`}); m["message"] != "one\ntwo" {
		t.Fatalf("newline: %v", m)
	}
}

func TestTemplateErrors(t *testing.T) {
	hs := newHarness(t)
	for _, c := range []struct {
		name, body string
		header     map[string]string
		status     int
		code       int
	}{
		{"not JSON", "hello", map[string]string{"Template": "yes", "Message": "{{ . }}"}, 400, 40042},
		{"parse", "{}", map[string]string{"Template": "yes", "Message": "{{ .a "}, 400, 40043},
		{"disallowed", "{}", map[string]string{"Template": "yes", "Message": "{{ call .a }}"}, 400, 40044},
		{"execute", "{}", map[string]string{"Template": "yes", "Message": `{{ fail "no" }}`}, 400, 40045},
		{"timeout", "{}", map[string]string{"Template": "yes", "Message": "{{ range 1000000000 }}{{ end }}"}, 400, 40055},
		{"too large after", "{}", map[string]string{"Template": "yes", "Message": `{{ repeat 5000 "x" }}`}, 400, 40041},
		{"priority", "{}", map[string]string{"Template": "yes", "Priority": "{{ 9 }}"}, 400, 40007},
		{"not found", "{}", map[string]string{"Template": "nosuch"}, 400, 40047},
		{"bad name", "{}", map[string]string{"Template": "../etc"}, 400, 40047},
		{"events", "{}", map[string]string{"Template": "github", "Events": "push,bogus"}, 400, 40083},
	} {
		start := time.Now()
		rec := hs.do(http.MethodPost, "/tpl", c.body, c.header)
		assertError(t, rec, c.status, c.code)
		if took := time.Since(start); took > 150*time.Millisecond {
			t.Errorf("%s took %v", c.name, took)
		}
	}
	// A 10 MB body: refused at once, never read whole.
	start := time.Now()
	assertError(t, hs.do(http.MethodPost, "/tpl", `{"a":"`+strings.Repeat("x", 10<<20)+`"}`, map[string]string{"Template": "yes"}), 413, 41303)
	if took := time.Since(start); took > time.Second {
		t.Errorf("10 MB took %v", took)
	}
	// Nothing was stored by any of them.
	if b := hs.do(http.MethodGet, "/tpl/json?poll=1", "", nil).Body.String(); b != "" {
		t.Fatalf("stored: %s", b)
	}
	// A file name or a link to a file wins over a template, as in ntfy.
	if m := hs.publish("tpl", "not json", map[string]string{"Template": "yes", "Attach": "https://x.example/f.pdf"}); m["message"] != "not json" {
		t.Fatalf("attach: %v", m)
	}
}

func TestTemplateBuiltins(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	gh := func(event, body, query string) *testResponse {
		return wrap(hs.do(http.MethodPost, "/gh?template=github"+query, body, map[string]string{"X-GitHub-Event": event}))
	}
	// ping: a message, so setting the webhook up visibly works.
	if r := gh("ping", `{"zen": "Keep it simple.", "hook_id": 1, "repository": {"full_name": "o/r", "name": "r"}}`, ""); r.code != 200 || r.json(t)["title"] != "GitHub webhook connected · o/r" {
		t.Fatalf("ping %d %s", r.code, r.body)
	}
	// An event the template does not cover: 200, nothing stored.
	r := gh("fork", `{"forkee": {}, "repository": {"name": "r"}}`, "")
	if r.code != 200 || r.json(t)["dropped"] != true {
		t.Fatalf("fork %d %s", r.code, r.body)
	}
	// CI failed, then passed on the same branch: one row, saying passed.
	run := func(conclusion string, n int) string {
		return `{"action": "completed", "workflow_run": {"name": "CI", "workflow_id": 7, "head_branch": "main", "conclusion": "` + conclusion +
			`", "run_number": ` + string(rune('0'+n)) + `, "html_url": "https://github.com/o/r/actions/runs/1", "head_commit": {"message": "fix"}, "actor": {"login": "ann"}}, "repository": {"full_name": "o/r", "name": "r"}}`
	}
	failed := gh("workflow_run", run("failure", 1), "").json(t)
	passed := gh("workflow_run", run("success", 2), "").json(t)
	if failed["priority"] != float64(4) || passed["priority"] != float64(2) || failed["sequence_id"] != passed["sequence_id"] || failed["sequence_id"] == nil {
		t.Fatalf("%v\n%v", failed, passed)
	}
	page := decode(t, hs.api(http.MethodGet, "/api/v1/messages?topic=gh", "", admin).Body.Bytes())["messages"].([]any)
	ci := 0
	for _, m := range page {
		if strings.Contains(m.(map[string]any)["title"].(string), "CI") {
			ci++
			if !strings.Contains(m.(map[string]any)["title"].(string), "passed") {
				t.Fatalf("row %v", m)
			}
		}
	}
	if ci != 1 {
		t.Fatalf("%d CI rows", ci)
	}
	// With events=ci_failed the pass is dropped and the failure stays.
	gh("workflow_run", run("failure", 3), "&events=ci_failed")
	if r := gh("workflow_run", run("success", 4), "&events=ci_failed"); r.json(t)["dropped"] != true || r.json(t)["event"] != "ci_passed" {
		t.Fatalf("dropped %s", r.body)
	}
	// Slack-style answers ok, Discord-style 204.
	if r := wrap(hs.do(http.MethodPost, "/hooks?template=slack", `{"text": "hello"}`, nil)); r.code != 200 || r.body != "ok" {
		t.Fatalf("slack %d %q", r.code, r.body)
	}
	if r := wrap(hs.do(http.MethodPost, "/hooks?template=discord", `{"content": "hello"}`, nil)); r.code != 204 || r.body != "" {
		t.Fatalf("discord %d %q", r.code, r.body)
	}
	// Forgejo is Gitea.
	if r := wrap(hs.do(http.MethodPost, "/hooks?template=forgejo", `{"ref": "refs/heads/main", "commits": [{"id": "abcdef12345", "message": "x"}], "pusher": {"login": "ann"}, "repository": {"full_name": "o/r", "name": "r"}}`,
		map[string]string{"X-Forgejo-Event": "push"})); r.code != 200 || r.json(t)["title"] != "ann pushed 1 commit to main · o/r" {
		t.Fatalf("forgejo %d %s", r.code, r.body)
	}
}

// A resolved alert updates the message it fired with: one inbox row.
func TestTemplateResolvedReplacesFiring(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	body := func(status string) string {
		return `{"status": "` + status + `", "groupKey": "{}:{alertname=\"Disk\"}", "commonLabels": {"alertname": "Disk", "severity": "critical"}, "externalURL": "https://am.example",
			"alerts": [{"status": "` + status + `", "labels": {"alertname": "Disk", "instance": "nas01"}, "annotations": {"summary": "91%"}, "generatorURL": "https://prom.example/g"}]}`
	}
	fired := hs.publish("am", body("firing"), map[string]string{"Template": "alertmanager"})
	resolved := hs.publish("am", body("resolved"), map[string]string{"Template": "alertmanager"})
	if fired["sequence_id"] == nil || fired["sequence_id"] != resolved["sequence_id"] || resolved["title"] != "Resolved: Disk · nas01" || resolved["priority"] != float64(2) {
		t.Fatalf("%v\n%v", fired, resolved)
	}
	if acts := fired["actions"].([]any); len(acts) != 1 || acts[0].(map[string]any)["url"] != "https://am.example" || acts[0].(map[string]any)["action"] != "view" {
		t.Fatalf("actions %v", fired["actions"])
	}
	page := decode(t, hs.api(http.MethodGet, "/api/v1/messages?topic=am", "", admin).Body.Bytes())["messages"].([]any)
	if len(page) != 1 || page[0].(map[string]any)["title"] != "Resolved: Disk · nas01" || page[0].(map[string]any)["updates"] != float64(1) {
		t.Fatalf("inbox %v", page)
	}
}

func TestTemplateCustom(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	put := func(name, body string) *testResponse {
		return wrap(hs.api(http.MethodPut, "/api/v1/admin/templates/"+name, body, admin))
	}
	// A three-part template written for ntfy works unchanged.
	if r := put("grafana", `{"title": "{{ .title }}", "message": "{{ .message | trunc 20 }}", "priority": "{{ if eq .status \"firing\" }}5{{ else }}1{{ end }}"}`); r.code != 201 {
		t.Fatalf("put %d %s", r.code, r.body)
	}
	m := hs.publish("gf", `{"status": "firing", "title": "CPU", "message": "load is high, very high indeed"}`, map[string]string{"Template": "grafana"})
	if m["title"] != "CPU" || m["message"] != "load is high, very h" || m["priority"] != float64(5) {
		t.Fatalf("custom %v", m)
	}
	list := decode(t, hs.api(http.MethodGet, "/api/v1/admin/templates", "", admin).Body.Bytes())["templates"].([]any)
	found := map[string]map[string]any{}
	for _, x := range list {
		e := x.(map[string]any)
		key := e["name"].(string)
		if e["custom"] == true {
			key += "+custom"
		}
		found[key] = e
	}
	if found["grafana"]["replaced"] != true || found["grafana+custom"]["replaces"] != true || found["gitea"]["aliases"].([]any)[0] != "forgejo" || len(found) != len(tmpl.BuiltinNames())+1 {
		t.Fatalf("list %v", found)
	}
	// Deleting it brings the built-in back.
	if r := wrap(hs.api(http.MethodDelete, "/api/v1/admin/templates/grafana", "", admin)); r.code != 204 {
		t.Fatalf("delete %d", r.code)
	}
	m = hs.publish("gf", `{"status": "firing", "title": "CPU", "groupKey": "g", "alerts": [{"labels": {"alertname": "CPU"}, "annotations": {}}]}`, map[string]string{"Template": "grafana"})
	if m["title"] != "CPU" || m["priority"] != float64(4) || m["sequence_id"] == nil {
		t.Fatalf("built-in back %v", m)
	}
	// Bad names and bad templates are refused, saying where.
	for _, name := range []string{"yes", "1", "false", "Upper", "-x", strings.Repeat("a", 65)} {
		assertError(t, hs.api(http.MethodPut, "/api/v1/admin/templates/"+name, `{"message": "x"}`, admin), 400, 40084)
	}
	r := put("bad", `{"message": "ok", "title": "{{ .a "}`)
	if r.code != 400 || !strings.Contains(r.body, "title: invalid request: could not parse template") {
		t.Fatalf("bad %d %s", r.code, r.body)
	}
	assertError(t, hs.api(http.MethodPut, "/api/v1/admin/templates/bad", `{"message": "{{ html . }}"}`, admin), 400, 40084)
	// Not for members.
	hs.member("ann", auth.NewUser{})
	if rec := hs.api(http.MethodGet, "/api/v1/admin/templates", "", hs.session("ann")); rec.Code != 403 {
		t.Fatalf("member %d", rec.Code)
	}
}

func TestTemplatePreview(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	pv := func(body string) map[string]any {
		rec := hs.api(http.MethodPost, "/api/v1/admin/templates/preview", body, admin)
		if rec.Code != 200 {
			t.Fatalf("preview %d %s", rec.Code, rec.Body)
		}
		return decode(t, rec.Body.Bytes())
	}
	got := pv(`{"title": "{{ .t }}", "message": "{{ header \"X-Kind\" }}: {{ .m }}", "tags": "warning,{{ .host }}", "priority": "4",
		"actions": [{"label": "Open", "url": "{{ .u }}"}, {"label": "Bad", "url": "javascript:alert(1)"}],
		"body": {"t": "Disk", "m": "full", "host": "nas01", "u": "https://x.example"}, "headers": {"X-Kind": "alert"}}`)
	if got["title"] != "Disk" || got["message"] != "alert: full" || got["priority"] != float64(4) || len(got["actions"].([]any)) != 1 ||
		got["emoji"].([]any)[0].(map[string]any)["char"] != "⚠️" || got["dropped"] != false {
		t.Fatalf("%v", got)
	}
	if got := pv(`{"message": "{{ skip }}", "body": {}}`); got["dropped"] != true {
		t.Fatalf("skip %v", got)
	}
	got = pv(`{"message": "line one\n{{ .a.b.c }}", "body": {}}`)
	if e := got["error"].(map[string]any); e["code"] != float64(40045) || e["line"] != float64(2) || !strings.Contains(e["message"].(string), "use dig") {
		t.Fatalf("error %v", got)
	}
	got = pv(`{"message": "{{ if }}", "body": {}}`)
	if e := got["error"].(map[string]any); e["code"] != float64(40043) || e["line"] != float64(1) || !strings.HasPrefix(e["message"].(string), "message: ") {
		t.Fatalf("parse %v", got)
	}
	// 30 a minute.
	limited := false
	for range 40 {
		if rec := hs.api(http.MethodPost, "/api/v1/admin/templates/preview", `{"message": "x"}`, admin); rec.Code == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("no limit")
	}
}

// header hides credentials and what proxies add; a token in ?auth= is not
// in the log.
func TestTemplateHeaderAndAuthInURL(t *testing.T) {
	var logs bytes.Buffer
	hs := newHarness(t, withLog(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))
	admin := hs.adminSession()
	if r := wrap(hs.api(http.MethodPut, "/api/v1/admin/templates/hdr", `{"message": "[{{ header \"Authorization\" }}][{{ header \"cookie\" }}][{{ header \"X-Forwarded-For\" }}][{{ header \"X-Test\" }}]"}`, admin)); r.code != 201 {
		t.Fatalf("put %d %s", r.code, r.body)
	}
	_, tok := hs.member("bot", auth.NewUser{})
	rec := hs.do(http.MethodPost, "/hdr?template=hdr&auth="+authParam(tok), `{}`, map[string]string{"Authorization": "", "Cookie": "s=1", "X-Forwarded-For": "1.2.3.4", "X-Test": "visible"})
	if m := decode(t, rec.Body.Bytes()); rec.Code != 200 || m["message"] != "[][][][visible]" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if strings.Contains(logs.String(), tok) {
		t.Fatal("the token is in the log")
	}
}

type testResponse struct {
	code int
	body string
}

func wrap(rec interface {
	Result() *http.Response
}) *testResponse {
	r := rec.Result()
	defer r.Body.Close()
	var b bytes.Buffer
	_, _ = b.ReadFrom(r.Body)
	return &testResponse{code: r.StatusCode, body: b.String()}
}

func (r *testResponse) json(t *testing.T) map[string]any {
	t.Helper()
	return decode(t, []byte(r.body))
}

// authParam is ntfy's ?auth= form of a token.
func authParam(tok string) string {
	return base64.RawURLEncoding.EncodeToString([]byte("Bearer " + tok))
}
