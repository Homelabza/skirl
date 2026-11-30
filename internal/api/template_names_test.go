// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// docs/specs/T3.md, D8: what a sender states outright (title, message,
// priority, tags, link, sequence id, as headers or address parameters by
// ntfy's names) wins over what generic works out. A named template's own
// parts still win over the sender's, as in ntfy (server/server_template.go,
// renderTemplateFromFile).
func TestGenericStatedWins(t *testing.T) {
	hs := newHarness(t)
	body := `{"title":"Guessed","message":"From the body","severity":"critical","status":"firing","id":"a1","url":"https://guessed.example.com/x"}`
	want := func(name string, m map[string]any) {
		t.Helper()
		tags, _ := m["tags"].([]any)
		if m["title"] != "Stated" || m["priority"] != float64(2) || len(tags) != 1 || tags[0] != "rotating_light" || m["click"] != "https://stated.example.com/y" {
			t.Errorf("%s: %v", name, m)
		}
	}
	want("X- headers", hs.publish("st1", body, map[string]string{"Template": "generic",
		"X-Title": "Stated", "X-Priority": "2", "X-Tags": "rotating_light", "X-Click": "https://stated.example.com/y"}))
	want("short headers", hs.publish("st2", body, map[string]string{"Template": "generic",
		"Title": "Stated", "Priority": "low", "Tags": "rotating_light", "Click": "https://stated.example.com/y"}))
	for _, q := range []string{
		"?template=generic&title=Stated&priority=2&tags=rotating_light&click=https://stated.example.com/y",
		"?template=generic&t=Stated&p=2&ta=rotating_light&click=https://stated.example.com/y",
		"?tpl=auto&t=Stated&prio=low&tag=rotating_light&click=https://stated.example.com/y",
	} {
		rec := hs.do(http.MethodPost, "/st3"+q, body, nil)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", q, rec.Code, rec.Body)
		}
		want(q, decode(t, rec.Body.Bytes()))
	}
	// The text and the sequence id too.
	m := hs.publish("st4", body, map[string]string{"Template": "generic", "X-Message": "Stated text", "X-Sequence-ID": "mine-1"})
	if m["message"] != "Stated text" || m["sequence_id"] != "mine-1" || m["title"] != "Guessed" {
		t.Errorf("message and sequence id: %v", m)
	}
	// Nothing stated: what generic works out.
	m = hs.publish("st5", body, map[string]string{"Template": "generic"})
	if tags, _ := m["tags"].([]any); m["title"] != "Guessed" || m["message"] != "From the body" || m["priority"] != float64(5) ||
		len(tags) != 1 || tags[0] != "warning" || m["click"] != "https://guessed.example.com/x" || m["sequence_id"] == "mine-1" {
		t.Errorf("guessed: %v", m)
	}
	// A saved template's own title and priority win, as in ntfy; the
	// sender's tags and link stay, its title fills a part the template
	// does not set.
	admin := hs.adminSession()
	if r := wrap(hs.api(http.MethodPut, "/api/v1/admin/templates/own", `{"title": "From the template", "message": "{{ .message }}", "priority": "4"}`, admin)); r.code != 201 {
		t.Fatalf("put %d %s", r.code, r.body)
	}
	m = hs.publish("st6", body, map[string]string{"Template": "own", "Title": "Stated", "Priority": "1", "Tags": "rotating_light", "Click": "https://stated.example.com/y"})
	if tags, _ := m["tags"].([]any); m["title"] != "From the template" || m["priority"] != float64(4) || len(tags) != 1 || m["click"] != "https://stated.example.com/y" {
		t.Errorf("named: %v", m)
	}
	if r := wrap(hs.api(http.MethodPut, "/api/v1/admin/templates/notitle", `{"message": "{{ .message }}"}`, admin)); r.code != 201 {
		t.Fatalf("put %d %s", r.code, r.body)
	}
	if m = hs.publish("st7", body, map[string]string{"Template": "notitle", "Title": "Stated", "Priority": "1"}); m["title"] != "Stated" || m["priority"] != float64(1) {
		t.Errorf("named, no title: %v", m)
	}
	// The preview reads the sample's headers as a publish would.
	rec := hs.api(http.MethodPost, "/api/v1/admin/templates/preview", `{"title": "{{ auto \"title\" }}", "message": "{{ auto \"message\" }}", "tags": "{{ auto \"tags\" }}",
		"body": `+body+`, "headers": {"X-Title": "Stated", "Tags": "rotating_light"}}`, admin)
	if p := decode(t, rec.Body.Bytes()); rec.Code != 200 || p["title"] != "Stated" || p["message"] != "From the body" || len(p["tags"].([]any)) != 1 {
		t.Errorf("preview: %d %s", rec.Code, rec.Body)
	}
}

// docs/specs/T3.md, D9: a customised generic takes a body that is not
// JSON, as the built-in does.
func TestCustomisedGenericTakesText(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	if r := wrap(hs.api(http.MethodPut, "/api/v1/admin/templates/generic", `{"title": "{{ auto \"title\" }}", "message": "Ours: {{ auto \"message\" }}"}`, admin)); r.code != 201 {
		t.Fatalf("put %d %s", r.code, r.body)
	}
	for _, name := range []string{"generic", "auto"} {
		rec := hs.do(http.MethodPost, "/gen?template="+name, "Nightly backup finished: 14 VMs", map[string]string{"Content-Type": "text/plain"})
		if m := decode(t, rec.Body.Bytes()); rec.Code != 200 || m["message"] != "Ours: Nightly backup finished: 14 VMs" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Any other saved template still wants JSON.
	if r := wrap(hs.api(http.MethodPut, "/api/v1/admin/templates/other", `{"message": "{{ auto \"message\" }}"}`, admin)); r.code != 201 {
		t.Fatalf("put %d %s", r.code, r.body)
	}
	assertError(t, hs.do(http.MethodPost, "/gen?template=other", "plain text", nil), 400, 40042)
}

// docs/specs/T3.md, D10: another name for a template always means that
// template, customised or not, so it cannot be a saved template's name.
func TestAliasesMeanTheirTemplate(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	for _, p := range [][2]string{{"generic", `{"message": "our generic"}`}, {"gitea", `{"message": "our gitea"}`}} {
		if r := wrap(hs.api(http.MethodPut, "/api/v1/admin/templates/"+p[0], p[1], admin)); r.code != 201 {
			t.Fatalf("put %s: %d %s", p[0], r.code, r.body)
		}
	}
	for name, want := range map[string]string{"auto": "our generic", "generic": "our generic", "forgejo": "our gitea", "gitea": "our gitea"} {
		if m := hs.publish("al", `{"title": "x"}`, map[string]string{"Template": name}); m["message"] != want {
			t.Errorf("%s: %v", name, m)
		}
	}
	// The names "Send to this topic" picks from say so too.
	names := decode(t, hs.api(http.MethodGet, "/api/v1/templates", "", admin).Body.Bytes())["templates"].([]any)
	for _, x := range names {
		if e := x.(map[string]any); e["name"] == "gitea" && (e["builtin"] != false || fmt.Sprint(e["aliases"]) != "[forgejo]") {
			t.Errorf("names: %v", e)
		}
	}
	for _, name := range []string{"auto", "forgejo"} {
		rec := hs.api(http.MethodPut, "/api/v1/admin/templates/"+name, `{"message": "x"}`, admin)
		assertError(t, rec, 400, 40084)
		if !strings.Contains(rec.Body.String(), "another name for") {
			t.Errorf("%s: %s", name, rec.Body)
		}
	}
	// Deleting the copy: the other name reaches the built-in again.
	if r := wrap(hs.api(http.MethodDelete, "/api/v1/admin/templates/gitea", "", admin)); r.code != 204 {
		t.Fatalf("delete %d", r.code)
	}
	if m := hs.publish("al", `{"ref": "refs/heads/main", "commits": [{"id": "abcdef12345", "message": "x"}], "pusher": {"login": "ann"}, "repository": {"full_name": "o/r", "name": "r"}}`,
		map[string]string{"Template": "forgejo", "X-Forgejo-Event": "push"}); m["title"] != "ann pushed 1 commit to main · o/r" {
		t.Errorf("forgejo, built-in back: %v", m)
	}
}
