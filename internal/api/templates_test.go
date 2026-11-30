// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// The SEC1 templates review (TMPL1, TMPL3), the API side, fixed in SEC2,
// and TMPL4 (low), fixed in SEC3: these were proving tests behind the sec1
// build tag and run in every test run now.

// sec1SenderToken is a publish-only token for one topic (attacker 2).
func sec1SenderToken(t *testing.T, hs *harness, topic string) map[string]string {
	t.Helper()
	hs.publish(topic, "created", nil) // the admin creates the topic
	tok, _, err := hs.h.auth.CreateToken(context.Background(), auth.NewToken{UserID: hs.admin.ID, Name: "webhook", Topic: topic, Publish: true})
	if err != nil {
		t.Fatal(err)
	}
	return bearer(tok)
}

// TMPL1. Attacker 2: a sender with a publish-only token for one topic writes
// an inline template (X-Template: yes, X-Message) whose one call — has, which
// compares the 128 KB body with DeepEqual 2048 times — ran for seconds past
// the 100 ms deadline, and four of them held all four render slots
// (tmpl.MaxRenders), so anyone else's templated publish waited 2 s and was
// refused 429 42972 for as long as they ran. Now every render ends at its
// deadline, and a slot that comes free goes to the sender holding the
// fewest: here the one sender floods with 120 such publishes at once (in
// turn they would keep a newcomer waiting some 3 s), and another sender's
// webhook (the admin posting to another topic with the built-in generic
// template) is still accepted at once.
func TestSEC1_TMPL1_OneSenderStarvesTemplatePublishes(t *testing.T) {
	hs := newHarness(t)
	sender := sec1SenderToken(t, hs, "hooks")
	body := `{"items": [` + strings.TrimSuffix(strings.Repeat(`{"name": "item", "value": 12345, "tags": ["a", "b"]},`, 2400), ",") + `]}`
	hostile := `{{ $a := fromJSON (toJSON $) }}{{ $_ := set (last $a.items) "name" "other" }}` +
		`{{ $l := list $ }}{{ range 11 }}{{ $l = concat $l $l }}{{ end }}{{ has $a $l }}`
	h := map[string]string{"X-Template": "yes", "X-Message": hostile}
	for k, v := range sender {
		h[k] = v
	}
	const flood = 120
	var wg sync.WaitGroup
	took := make([]time.Duration, flood)
	codes := make([]int, flood)
	for i := range flood {
		wg.Go(func() {
			start := time.Now()
			codes[i] = hs.do(http.MethodPost, "/hooks", body, h).Code
			took[i] = time.Since(start)
		})
	}
	time.Sleep(300 * time.Millisecond) // the flood holds the slots, and queues, by now
	start := time.Now()
	rec := hs.do(http.MethodPost, "/ops", `{"title":"Disk full","message":"db1 is at 99%"}`, map[string]string{"X-Template": "generic"})
	waited := time.Since(start)
	wg.Wait()
	slowest := time.Duration(0)
	for _, d := range took {
		slowest = max(slowest, d)
	}
	t.Logf("the flood's slowest answer after %v; the other publish answered %d after %v: %s", slowest.Round(time.Millisecond), rec.Code, waited.Round(time.Millisecond), strings.TrimSpace(rec.Body.String()))
	if rec.Code != http.StatusOK {
		t.Errorf("TMPL1 another sender's templated publish was refused while one sender's templates ran: %d %s", rec.Code, rec.Body)
	}
	if waited > time.Second {
		t.Errorf("TMPL1 another sender's templated publish waited %v behind one sender's", waited.Round(time.Millisecond))
	}
	for i, c := range codes {
		if c != http.StatusBadRequest && c != http.StatusTooManyRequests {
			t.Errorf("hostile publish %d: %d", i, c)
		}
	}
}

// TMPL3. Attacker 2: a sender posts, with no template at all, a body of
// nested one-item lists to a topic whose manager is listening ("Listen for a
// real message"). GET /api/v1/topics/{name}/capture ran GuessBody on every
// kept body with no render slot and no deadline, and GuessBody was 2^depth
// in the nesting: 64 levels (129 bytes) never finished, and each load of the
// view spun one more goroutine. Now the view answers at once, and its
// guesses run under a render slot and its deadline.
func TestSEC1_TMPL3_CaptureViewHangsOnNestedBody(t *testing.T) {
	hs := newHarness(t)
	sender := sec1SenderToken(t, hs, "hooks")
	admin := hs.adminSession() // the admin manages every topic
	if rec := hs.api(http.MethodPost, "/api/v1/topics/hooks/capture", "", admin); rec.Code != http.StatusOK {
		t.Fatalf("start capture: %d %s", rec.Code, rec.Body)
	}
	body := strings.Repeat("[", 64) + "1" + strings.Repeat("]", 64)
	if rec := hs.do(http.MethodPost, "/hooks", body, sender); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if n := hs.rows("captured_bodies"); n != 1 {
		t.Fatalf("%d captured bodies, want 1", n)
	}
	start := time.Now()
	rec := hs.api(http.MethodGet, "/api/v1/topics/hooks/capture", "", admin)
	took := time.Since(start)
	t.Logf("GET capture: %d after %v", rec.Code, took.Round(time.Millisecond))
	if took > 250*time.Millisecond {
		t.Errorf("TMPL3 the capture view took %v for one %d-byte body", took.Round(time.Millisecond), len(body))
	}
	var out captureJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Bodies) != 1 || !out.Bodies[0].Guessed || out.Bodies[0].Guess.Message != "1" {
		t.Errorf("TMPL3 the view's guess: %v %s", err, rec.Body)
	}
	// The same body through the generic template answers within the
	// deadline too.
	h := map[string]string{"X-Template": "generic"}
	for k, v := range sender {
		h[k] = v
	}
	start = time.Now()
	if rec := hs.do(http.MethodPost, "/hooks", body, h); rec.Code != http.StatusOK || time.Since(start) > 250*time.Millisecond {
		t.Errorf("TMPL3 ?template=generic with the nested body: %d after %v", rec.Code, time.Since(start))
	}
}

// TMPL4. Attacker 2: a sender with a publish-only token. A saved template's
// text is for admins only (GET /api/v1/admin/templates is sessionAdmin;
// GET /api/v1/templates gives names and events, "no text"), but a render
// error was answered with Go's message, which quotes the node it stopped at:
// a body the sender chooses ({"id": [1]} for a printf) made the server
// answer with that part of the template, a key written into it included.
// Passing means the sender's answer does not contain the template's text.
//
// SEC3 added the review's gate example, the other ways Go's message quotes
// a template (a function's own error with an argument written in the
// template, a missing field's name, a stored template that does not parse),
// the other routes a named template is used on, and what must stay: the
// part and where, the engine's own limit, the sender's own inline
// template's message (as ntfy answers it), and the admin preview's detail.
func TestSEC1_TMPL4_ErrorEchoesTemplateSource(t *testing.T) {
	hs := newHarness(t)
	sender := sec1SenderToken(t, hs, "hooks")
	admin := hs.adminSession()
	save := func(name string, parts map[string]string) {
		t.Helper()
		raw, _ := json.Marshal(parts)
		if rec := hs.api(http.MethodPut, "/api/v1/admin/templates/"+name, string(raw), admin); rec.Code != http.StatusCreated {
			t.Fatalf("save %s: %d %s", name, rec.Code, rec.Body)
		}
	}
	send := func(target, body string, extra map[string]string) *httptest.ResponseRecorder {
		h := map[string]string{}
		for k, v := range sender {
			h[k] = v
		}
		for k, v := range extra {
			h[k] = v
		}
		return hs.do(http.MethodPost, target, body, h)
	}
	save("leaky", map[string]string{"title": "{{ .title }}",
		"message": `{{ .title }} — {{ printf "ack: https://hooks.example.com/ack?key=S3CRET-KEY-123&id=%v" .id }}`})
	save("gate", map[string]string{"message": `{{ if ne .token "GATE-S3CRET-987" }}{{ skip }}{{ end }}ok`})
	save("pattern", map[string]string{"message": `{{ regexFind "PATTERN-S3CRET(" .x }}`})
	save("field", map[string]string{"message": `{{ .FIELD_S3CRET.inner }}`})
	// A stored template that does not parse: saving checks it, so only a
	// restored or older database has one.
	broken := "{{ .x }} BROKEN-S3CRET {{ .a "
	if _, err := hs.store.PutTemplate(context.Background(), hs.ws, store.Template{Name: "broken", Message: &broken, Actions: "[]", Events: "[]"}, 0, testNow.Unix()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, target, body string
		h                  map[string]string
		secret             string
		code               int
		want               string
	}{
		{"printf", "/hooks", `{"title":"x","id":[1]}`, map[string]string{"X-Template": "leaky"}, "S3CRET-KEY-123", 40045,
			"template leaky (message), line 1, column 20: printf does not accept lists or dicts as arguments"},
		{"query parameter", "/hooks?template=leaky", `{"title":"x","id":[1]}`, nil, "S3CRET-KEY-123", 40045, "template leaky (message), line 1"},
		{"sequence update", "/hooks/seq1", `{"title":"x","id":[1]}`, map[string]string{"Tpl": "leaky"}, "S3CRET-KEY-123", 40045, "template leaky (message)"},
		{"gate", "/hooks", `{"token":[1]}`, map[string]string{"X-Template": "gate"}, "GATE-S3CRET-987", 40045, "template gate (message), line 1, column 6"},
		{"function's own error", "/hooks", `{"x":"a"}`, map[string]string{"X-Template": "pattern"}, "PATTERN-S3CRET", 40045, "template pattern (message), line 1"},
		{"missing field", "/hooks", `{}`, map[string]string{"X-Template": "field"}, "FIELD_S3CRET", 40045, "template field (message), line 1"},
		{"does not parse", "/hooks", `{}`, map[string]string{"X-Template": "broken"}, "BROKEN-S3CRET", 40043, "template broken (message), line 1"},
	} {
		rec := send(c.target, c.body, c.h)
		t.Logf("%s: %d %s", c.name, rec.Code, strings.TrimSpace(rec.Body.String()))
		if strings.Contains(rec.Body.String(), c.secret) || strings.Contains(rec.Body.String(), "{{") {
			t.Errorf("TMPL4 %s: the sender's error answer quotes the saved template's text: %s", c.name, rec.Body)
		}
		var got apiError
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 400 || got.Code != c.code || !strings.Contains(got.Message, c.want) {
			t.Errorf("%s: %d %s, want %d naming %q", c.name, rec.Code, rec.Body, c.code, c.want)
		}
	}
	// The sender's own inline template: Go's message, as ntfy answers it.
	rec := send("/hooks", `{"id":[1]}`, map[string]string{"X-Template": "yes", "X-Message": `{{ printf "MINE-%v" .id }}`})
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), `printf \"MINE-%v\" .id`) {
		t.Errorf("an inline template's error: %d %s, want Go's message", rec.Code, rec.Body)
	}
	// The admin's preview of the same template and body shows why. (The
	// preview's allowance is per user id, and every harness's admin is the
	// same id: other tests in this package may have used it up.)
	previewLimits.Delete(hs.admin.ID)
	raw, _ := json.Marshal(map[string]any{"message": `{{ printf "ack: key=S3CRET-KEY-123&id=%v" .id }}`, "body": map[string]any{"id": []int{1}}})
	if rec := hs.api(http.MethodPost, "/api/v1/admin/templates/preview", string(raw), admin); !strings.Contains(rec.Body.String(), "S3CRET-KEY-123") {
		t.Errorf("the admin preview lost Go's message: %s", rec.Body)
	}
}
