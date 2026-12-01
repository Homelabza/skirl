// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
	"github.com/homelabza/skirl/internal/tmpl"
	"github.com/homelabza/skirl/internal/tmpl/funcs"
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
//
// "At once" is counted in renders, not timed. The other publish is sent
// once the flood's publishes hold all four slots and 4*MaxRenders more of
// them wait for one (and more than 2*MaxRenders must still wait when it
// asks). It gets the next slot to come free, so at most 2*MaxRenders of the
// flood's renders begin after it asked and before its own: those given a
// slot before it asked and still reading their 128 KB body (MaxRenders at
// most), and any given one after it while it reads its own small body.
// With the slots first come, first served, every publish waiting before it
// would begin first. Under the race detector, on
// two cores, the whole publish takes up to 1.3 s, nearly all of it waiting
// for a store connection before it asks for a slot (behind the flood's own
// token and topic lookups); a limit on that tested the machine, not the
// slots.
func TestSEC1_TMPL1_OneSenderStarvesTemplatePublishes(t *testing.T) {
	// Each render's place in the order renders began (a part's function map
	// is made as the part starts, with the publish's meter), and which
	// render is the other publish's (it prints the title it was sent).
	var mu sync.Mutex
	began := map[*funcs.Meter]int{}
	var other *funcs.Meter
	fs := tmpl.Funcs{
		Map: func(m *funcs.Meter) map[string]any {
			mu.Lock()
			if _, ok := began[m]; !ok {
				began[m] = len(began) + 1
			}
			mu.Unlock()
			return funcs.Map(m)
		},
		Printable: func(m *funcs.Meter, v ...any) error {
			if len(v) == 1 && v[0] == "Disk full" {
				mu.Lock()
				other = m
				mu.Unlock()
			}
			return funcs.Printable(m, v...)
		},
	}
	begun := func() int { mu.Lock(); defer mu.Unlock(); return len(began) }
	hs := newHarness(t, func(c *harnessConfig) { c.Templates = tmpl.New(fs) })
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
	pprof.Do(context.Background(), pprof.Labels("publish", "flood"), func(context.Context) {
		for i := range flood {
			wg.Go(func() {
				start := time.Now()
				codes[i] = hs.do(http.MethodPost, "/hooks", body, h).Code
				took[i] = time.Since(start)
			})
		}
	})
	defer wg.Wait()
	// The flood holds the slots, and queues.
	for deadline := time.Now().Add(time.Minute); floodWaiting(t) < 4*tmpl.MaxRenders; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the flood never queued %d publishes for a render slot", 4*tmpl.MaxRenders)
		}
	}
	// The other publish's body, read to its end: the publish asks for a slot
	// next (applyTemplate reads the whole body, then Begin waits for one).
	// None of the flood's renders may have begun yet (asked 0): the four
	// given a slot can still be reading their bodies.
	var asked, queued int
	readToEnd := false
	req := httptest.NewRequest(http.MethodPost, "/ops", &atEnd{r: strings.NewReader(`{"title":"Disk full","message":"db1 is at 99%"}`), at: func() {
		readToEnd = true
		queued = floodWaiting(t)
		asked = begun()
	}})
	req.Header.Set("X-Template", "generic")
	hs.authorize(req, nil)
	rec := httptest.NewRecorder()
	start := time.Now()
	hs.srv.ServeHTTP(rec, req)
	waited := time.Since(start)
	wg.Wait()
	slowest := time.Duration(0)
	for _, d := range took {
		slowest = max(slowest, d)
	}
	mu.Lock()
	own, ok := began[other]
	mu.Unlock()
	t.Logf("the flood's slowest answer after %v; the other publish answered %d after %v: %s", slowest.Round(time.Millisecond), rec.Code, waited.Round(time.Millisecond), strings.TrimSpace(rec.Body.String()))
	if rec.Code != http.StatusOK {
		t.Fatalf("TMPL1 another sender's templated publish was refused while one sender's templates ran: %d %s", rec.Code, rec.Body)
	}
	if !readToEnd || !ok {
		t.Fatalf("the test did not see the other publish ask for a slot (%t) or begin its render (%t)", readToEnd, ok)
	}
	ahead := own - asked - 1
	t.Logf("it asked for a slot after %d renders had begun, with %d of the flood's publishes waiting; %d of their renders began before its own", asked, queued, ahead)
	if queued <= 2*tmpl.MaxRenders {
		t.Fatalf("only %d of the flood's publishes waited when it asked: too few to tell who goes first", queued)
	}
	if ahead > 2*tmpl.MaxRenders {
		t.Errorf("TMPL1 another sender's templated publish waited for a slot while %d of one sender's renders began", ahead)
	}
	for i, c := range codes {
		if c != http.StatusBadRequest && c != http.StatusTooManyRequests {
			t.Errorf("hostile publish %d: %d", i, c)
		}
	}
}

// atEnd is a request body that calls at once, when it is read to its end.
type atEnd struct {
	r    io.Reader
	at   func()
	done bool
}

func (a *atEnd) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if err == io.EOF && !a.done {
		a.done = true
		a.at()
	}
	return n, err
}

// floodWaiting is how many goroutines labelled publish=flood wait for a
// render slot now (tmpl's acquire), read from their stacks.
func floodWaiting(t *testing.T) int {
	t.Helper()
	var buf bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&buf, 1); err != nil {
		t.Fatal(err)
	}
	_, stacks, _ := strings.Cut(buf.String(), "\n") // after "goroutine profile: total N"
	n := 0
	for _, rec := range strings.Split(stacks, "\n\n") {
		if strings.Contains(rec, `"publish":"flood"`) && strings.Contains(rec, "tmpl.(*slots).acquire") {
			count, _, _ := strings.Cut(rec, " ")
			c, _ := strconv.Atoi(count)
			n += c
		}
	}
	return n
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
