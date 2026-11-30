// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// rows counts a table's rows in the harness's database, read directly.
func (hs *harness) rows(table string) int {
	hs.t.Helper()
	db, err := sql.Open("sqlite", "file:"+hs.dbPath+"?mode=ro")
	if err != nil {
		hs.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		hs.t.Fatal(err)
	}
	return n
}

// docs/specs/T1b.md, section 2: capture keeps nothing while it is off;
// once a topic's manager turns it on, the bodies it receives (the five most
// recent, each at most 64 KB) are kept for them alone, and saving a template
// from them forgets them.
func TestCapture(t *testing.T) {
	hs, cara, dan, caraTok := consoleHarness(t)
	admin := hs.adminSession()
	tok := bearer(caraTok)
	send := func(body string) {
		t.Helper()
		if rec := hs.do(http.MethodPost, "/caras?template=generic", body, tok); rec.Code != 200 {
			t.Fatalf("publish: %d %s", rec.Code, rec.Body)
		}
	}

	// Off: nothing is written anywhere.
	send(`{"title":"Before","message":"not listening"}`)
	if n, m := hs.rows("captured_bodies"), hs.rows("topic_captures"); n != 0 || m != 0 {
		t.Fatalf("with capture off: %d bodies, %d captures", n, m)
	}

	// Only the topic's managers may listen, or read what it caught.
	assertError(t, hs.api(http.MethodPost, "/api/v1/topics/caras/capture", "", dan), 403, 40301)
	assertError(t, hs.api(http.MethodPost, "/api/v1/topics/caras/capture", "", tok), 403, 40301) // a token is not a session
	rec := hs.api(http.MethodPost, "/api/v1/topics/caras/capture", "", cara)
	m := decode(t, rec.Body.Bytes())
	if rec.Code != 200 || m["listening_until"] != float64(testNow.Unix()+15*60) || len(m["bodies"].([]any)) != 0 {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}

	// Seven bodies: the five most recent are kept (docs/specs/T3.md, D11);
	// one over 64 KB never is.
	big := fmt.Sprintf(`{"title":"Big","message":%q}`, strings.Repeat("x", 70*1024))
	send(big)
	for i := 1; i <= 7; i++ {
		send(fmt.Sprintf(`{"monitor":{"name":"Mail %d"},"heartbeat":{"status":0,"msg":"down"},"msg":"Mail is down"}`, i))
	}
	if n := hs.rows("captured_bodies"); n != 5 {
		t.Fatalf("%d bodies kept, want 5", n)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/topics/caras/capture", "", dan), 403, 40301)
	m = decode(t, hs.api(http.MethodGet, "/api/v1/topics/caras/capture", "", cara).Body.Bytes())
	bodies := m["bodies"].([]any)
	kept := []string{}
	for _, b := range bodies {
		kept = append(kept, b.(map[string]any)["generic"].(map[string]any)["title"].(string))
	}
	if strings.Join(kept, ",") != "Mail 3,Mail 4,Mail 5,Mail 6,Mail 7" {
		t.Fatalf("kept %v, want the five most recent, oldest first", kept)
	}
	first := bodies[0].(map[string]any)
	g := first["generic"].(map[string]any)
	if len(bodies) != 5 || !strings.Contains(first["body"].(string), "Mail 3") || first["text"] != true || g["title"] != "Mail 3" || g["message"] != "Mail is down" {
		t.Fatalf("what was caught: %v", m)
	}
	if from := g["from"].(map[string]any); from["title"] != "monitor.name" || from["message"] != "msg" {
		t.Fatalf("where generic found it: %v", from)
	}

	// The manager previews a template against a body, without being an admin.
	preview := `{"title":"{{ .monitor.name }}","message":"{{ .msg }}","body":` + first["body"].(string) + `}`
	p := decode(t, hs.api(http.MethodPost, "/api/v1/topics/caras/capture/preview", preview, cara).Body.Bytes())
	if p["title"] != "Mail 3" || p["message"] != "Mail is down" {
		t.Fatalf("preview: %v", p)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/topics/caras/capture/preview", preview, dan), 403, 40301)
	// Saving is still the admins': with from_capture, what was caught goes.
	assertError(t, hs.api(http.MethodPut, "/api/v1/admin/templates/kuma-mail", `{"title":"{{ .monitor.name }}","from_capture":"caras"}`, cara), 403, 40301)
	if rec := hs.api(http.MethodPut, "/api/v1/admin/templates/kuma-mail", `{"title":"{{ .monitor.name }}","message":"{{ .msg }}","from_capture":"caras"}`, admin); rec.Code != 201 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if n, c := hs.rows("captured_bodies"), hs.rows("topic_captures"); n != 0 || c != 0 {
		t.Fatalf("after saving: %d bodies, %d captures", n, c)
	}
	send(`{"title":"After","message":"not listening any more"}`)
	if n := hs.rows("captured_bodies"); n != 0 {
		t.Fatalf("after saving, a body was kept")
	}

	// Forget: the bodies go and listening stops.
	_ = hs.api(http.MethodPost, "/api/v1/topics/caras/capture", "", cara)
	send(`{"title":"Again"}`)
	if rec := hs.api(http.MethodDelete, "/api/v1/topics/caras/capture", "", cara); rec.Code != 204 {
		t.Fatalf("forget: %d", rec.Code)
	}
	send(`{"title":"Once more"}`)
	if n, c := hs.rows("captured_bodies"), hs.rows("topic_captures"); n != 0 || c != 0 {
		t.Fatalf("after forgetting: %d bodies, %d captures", n, c)
	}
}

// generic, and its alias auto: any JSON a readable message, and a body
// that is not JSON its own text; without a template nothing changes.
func TestGenericTemplate(t *testing.T) {
	hs := newHarness(t)
	m := hs.publish("gen", `{"monitor":{"name":"Mail"},"heartbeat":{"status":0},"msg":"SMTP port 25 not responding","severity":"critical","url":"https://status.example.com/m/1"}`, map[string]string{"Template": "generic"})
	if m["title"] != "Mail" || m["message"] != "SMTP port 25 not responding" || m["priority"] != float64(5) || m["click"] != "https://status.example.com/m/1" {
		t.Fatalf("generic: %v", m)
	}
	m = hs.publish("gen", "Nightly backup finished: 14 VMs", map[string]string{"Template": "auto"})
	if m["message"] != "Nightly backup finished: 14 VMs" || m["title"] != nil {
		t.Fatalf("auto, text: %v", m)
	}
	// Without ?template= a JSON body is the message, as in ntfy.
	m = hs.publish("gen", `{"title":"x"}`, nil)
	if m["message"] != `{"title":"x"}` || m["title"] != nil {
		t.Fatalf("no template: %v", m)
	}
	// Another named template still refuses a body that is not JSON.
	rec := hs.do(http.MethodPost, "/gen?template=grafana", "not json", nil)
	assertError(t, rec, 400, 40042)
}
