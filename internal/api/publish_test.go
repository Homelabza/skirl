// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/hub"
	"github.com/homelabza/skirl/internal/store"
)

// mockStore records what the publish path asks of the store.
type mockStore struct {
	store.Store // unused methods panic
	mu          sync.Mutex
	inserted    []*store.Message
	insertErr   error
	onInsert    func(*store.Message)
	pingErr     error
}

// No topic listens for a real message here (capture.go).
func (m *mockStore) CapturesOn(context.Context, int64) (map[int64]int64, error) {
	return map[int64]int64{}, nil
}

// TopicForUser serves every topic as public, so the mock harness's
// anonymous requests may use it.
func (m *mockStore) TopicForUser(_ context.Context, ws int64, name string, _ int64) (store.Topic, store.Grant, error) {
	return store.Topic{ID: 7, WorkspaceID: ws, Name: strings.ToLower(name), Visibility: store.VisibilityPublic,
		RetentionDays: 30, CreatedAt: 1}, store.Grant{}, nil
}

// Every sequence is the sender's own here (sequence_owner.go).
func (m *mockStore) ClaimSequence(_ context.Context, _ int64, _ string, o store.SequenceOwner, _, _ int64) (store.SequenceOwner, error) {
	return o, nil
}

func (m *mockStore) InsertMessage(_ context.Context, msg *store.Message) error {
	if m.onInsert != nil {
		m.onInsert(msg)
	}
	if m.insertErr != nil {
		return m.insertErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	msg.Seq = int64(len(m.inserted) + 1)
	m.inserted = append(m.inserted, msg)
	return nil
}

func (m *mockStore) Ping(context.Context) error { return m.pingErr }

func topicKey(ws int64) hub.Key { return hub.KeyFor(ws, "alerts") }

func TestPublishStoresBeforeDelivering(t *testing.T) {
	ms := &mockStore{}
	hs := newHarness(t, withStore(ms))
	sub := hs.hub.Subscribe(topicKey(hs.ws))
	defer sub.Close()
	var deliveredEarly bool
	ms.onInsert = func(*store.Message) {
		select {
		case <-sub.C():
			deliveredEarly = true
		default:
		}
	}

	hs.publish("alerts", "Disk full", nil)
	if deliveredEarly {
		t.Fatal("subscriber received the message before it was stored")
	}
	select {
	case m := <-sub.C():
		if m.Body != "Disk full" || len(ms.inserted) != 1 || ms.inserted[0] != m {
			t.Fatalf("delivered %+v, stored %v", m, ms.inserted)
		}
	case <-time.After(time.Second):
		t.Fatal("not delivered after storing")
	}
}

func TestPublishNotDeliveredWhenStoreFails(t *testing.T) {
	ms := &mockStore{insertErr: errors.New("disk full")}
	hs := newHarness(t, withStore(ms))
	sub := hs.hub.Subscribe(topicKey(hs.ws))
	defer sub.Close()

	rec := hs.do(http.MethodPost, "/alerts", "x", nil)
	assertError(t, rec, http.StatusInternalServerError, 50001)
	if strings.Contains(rec.Body.String(), "disk full") {
		t.Error("internal error detail leaked to the client")
	}
	select {
	case m := <-sub.C():
		t.Fatalf("delivered %v although storing failed", m)
	default:
	}
}

func TestPublishCacheNoSkipsTheStore(t *testing.T) {
	ms := &mockStore{}
	hs := newHarness(t, withStore(ms))
	sub := hs.hub.Subscribe(topicKey(hs.ws))
	defer sub.Close()

	resp := hs.publish("alerts", "live only", map[string]string{"Cache": "no"})
	if _, ok := resp["expires"]; ok {
		t.Error("expires present for Cache: no")
	}
	if len(ms.inserted) != 0 {
		t.Fatal("Cache: no message was stored")
	}
	if m := <-sub.C(); m.Body != "live only" {
		t.Fatalf("live subscriber got %q", m.Body)
	}
}

func TestPublishResponse(t *testing.T) {
	hs := newHarness(t)
	rec := hs.do(http.MethodPost, "/mytopic", "body", map[string]string{
		"Title": "Hi", "p": "high", "ta": "warning,skull", "Click": "https://example.com",
		"Icon": "https://example.com/i.png", "Markdown": "yes", "X-Sequence-ID": "seq-1",
	})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	m := decode(t, rec.Body.Bytes())
	id, _ := m["id"].(string)
	if len(id) != messageIDLen {
		t.Errorf("id %q", id)
	}
	// Field order and content as ntfy sends them.
	want := `{"id":"` + id + `","sequence_id":"seq-1","time":1795000000,"expires":1797592000,"event":"message",` +
		`"topic":"mytopic","title":"Hi","message":"body","priority":4,"tags":["warning","skull"],` +
		`"click":"https://example.com","icon":"https://example.com/i.png","content_type":"text/markdown"}` + "\n"
	if rec.Body.String() != want {
		t.Fatalf("response\n got  %s want %s", rec.Body, want)
	}
}

func TestPublishMessageSources(t *testing.T) {
	hs := newHarness(t)
	tests := []struct {
		name   string
		method string
		target string
		body   string
		header map[string]string
		want   string
	}{
		{"body", http.MethodPost, "/t", "Disk full", nil, "Disk full"},
		{"PUT body", http.MethodPut, "/t", "put", nil, "put"},
		{"empty body", http.MethodPut, "/t", "", nil, "triggered"},
		{"body is trimmed", http.MethodPost, "/t", "  hello\n", nil, "hello"},
		{"body beats header", http.MethodPost, "/t", "from-body", map[string]string{"Message": "from-header"}, "from-body"},
		{"header when body empty", http.MethodPut, "/t", "", map[string]string{"X-Message": "from-header"}, "from-header"},
		{"query when body empty", http.MethodPut, "/t?m=from-query", "", nil, "from-query"},
		{"GET publish, no params", http.MethodGet, "/t/publish", "", nil, "triggered"},
		{"GET send", http.MethodGet, "/t/send?message=hi+there", "", nil, "hi there"},
		{"GET trigger", http.MethodGet, "/t/trigger?m=x", "", nil, "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := hs.do(tt.method, tt.target, tt.body, tt.header)
			if rec.Code != http.StatusOK {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if got := decode(t, rec.Body.Bytes())["message"]; got != tt.want {
				t.Fatalf("message %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPublishPriorityAndSequenceIDRendering(t *testing.T) {
	hs := newHarness(t)
	// Shown whenever the publisher set one, an explicit 3 included (as in ntfy).
	for in, want := range map[string]any{"": nil, "3": float64(3), "default": float64(3), "5": float64(5), "min": float64(1)} {
		m := hs.publish("t", "x", map[string]string{"Priority": in})
		if m["priority"] != want {
			t.Errorf("Priority %q: rendered %v, want %v", in, m["priority"], want)
		}
	}
	if _, ok := hs.publish("t", "x", nil)["sequence_id"]; ok {
		t.Error("sequence_id rendered although unset")
	}
}

func TestJSONPublish(t *testing.T) {
	hs := newHarness(t)
	rec := hs.do(http.MethodPost, "/", `{"topic":"mytopic","message":"json msg","title":"jt","tags":["a"," b ",""],
		"priority":4,"click":"https://c","icon":"https://i/x.png","markdown":true,
		"actions":[{"action":"view","label":"L","url":"https://u"}],"sequence_id":"js1","timezone":"Asia/Tokyo","nope":1}`,
		map[string]string{"Title": "header loses", "X-Click": "https://header-click"})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	m := decode(t, rec.Body.Bytes())
	if m["topic"] != "mytopic" || m["message"] != "json msg" || m["title"] != "jt" || m["priority"] != float64(4) ||
		m["click"] != "https://c" || m["content_type"] != "text/markdown" || m["sequence_id"] != "js1" {
		t.Fatalf("got %v", m)
	}
	if tags := m["tags"].([]any); len(tags) != 2 || tags[1] != "b" {
		t.Errorf("tags %v", tags)
	}
	if acts := m["actions"].([]any); len(acts) != 1 || acts[0].(map[string]any)["clear"] != false {
		t.Errorf("actions %v", acts)
	}

	// Headers fill what the JSON leaves out; PUT works too; no message → triggered.
	rec = hs.do(http.MethodPut, "/", `{"topic":"mytopic"}`, map[string]string{"Title": "from header"})
	if m := decode(t, rec.Body.Bytes()); m["title"] != "from header" || m["message"] != "triggered" {
		t.Fatalf("got %v", m)
	}
}

func TestPublishErrors(t *testing.T) {
	hs := newHarness(t)
	big := strings.Repeat("a", 4097)
	tests := []struct {
		name   string
		method string
		target string
		body   string
		header map[string]string
		status int
		code   int
	}{
		{"topic has a dot", http.MethodPut, "/a.b", "x", nil, 400, 40009},
		{"topic too long", http.MethodPut, "/" + strings.Repeat("t", 65), "x", nil, 400, 40009},
		{"reserved topic", http.MethodPost, "/api", "x", nil, 400, 40010},
		{"reserved, any case", http.MethodPost, "/Setup", "x", nil, 400, 40010},
		{"reserved like ntfy", http.MethodPost, "/docs", "x", nil, 400, 40010},
		{"reserved for the web app", http.MethodPost, "/inbox", "x", nil, 400, 40010},
		{"reserved for Help", http.MethodPost, "/help", "x", nil, 400, 40010},
		{"reserved for Connect a system", http.MethodPut, "/Connect", "x", nil, 400, 40010},
		{"e-mail", http.MethodPost, "/t", "x", map[string]string{"X-Email": "a@b.c"}, 400, 40001},
		{"e-mail as query", http.MethodPost, "/t?email=a@b.c", "x", nil, 400, 40001},
		{"call", http.MethodPost, "/t", "x", map[string]string{"Call": "yes"}, 400, 40032},
		{"JSON e-mail", http.MethodPost, "/", `{"topic":"t","email":"a@b.c"}`, nil, 400, 40001},
		{"JSON call", http.MethodPost, "/", `{"topic":"t","call":"yes"}`, nil, 400, 40032},
		{"title not UTF-8", http.MethodPost, "/t", "x", map[string]string{"Title": "bad\xff\xfetitle"}, 400, 40090},
		{"bad priority", http.MethodPost, "/t", "x", map[string]string{"Priority": "7"}, 400, 40007},
		{"title too large", http.MethodPost, "/t", "x", map[string]string{"Title": strings.Repeat("a", 1025)}, 400, 40057},
		{"tags too large", http.MethodPost, "/t", "x", map[string]string{"Tags": strings.Repeat("a", 513)}, 400, 40058},
		{"icon not a URL", http.MethodPost, "/t", "x", map[string]string{"Icon": "notaurl"}, 400, 40021},
		{"bad sequence id", http.MethodPost, "/t", "x", map[string]string{"SID": "has space"}, 400, 40049},
		{"bad actions", http.MethodPost, "/t", "x", map[string]string{"Actions": "view"}, 400, 40018},
		{"message header over 4096 bytes", http.MethodPut, "/t", "", map[string]string{"Message": big}, 413, 41390},
		{"attach not http", http.MethodPost, "/t", "x", map[string]string{"Attach": "ftp://x/f.jpg"}, 400, 40013},
		{"attach not a URL", http.MethodPost, "/t", "x", map[string]string{"Attach": "notaurl"}, 400, 40013},
		{"delay too small", http.MethodPost, "/t", "x", map[string]string{"In": "5s"}, 400, 40005},
		{"GET publish delay unreadable", http.MethodGet, "/t/publish?delay=whenever", "", nil, 400, 40004},
		{"JSON invalid", http.MethodPost, "/", `{"topic":`, nil, 400, 40024},
		{"JSON not JSON", http.MethodPost, "/", "hello", nil, 400, 40024},
		{"JSON priority as string", http.MethodPost, "/", `{"topic":"t","priority":"high"}`, nil, 400, 40024},
		{"JSON priority 9", http.MethodPost, "/", `{"topic":"t","priority":9}`, nil, 400, 40007},
		{"JSON missing topic", http.MethodPost, "/", `{"message":"x"}`, nil, 400, 40009},
		{"JSON bad topic", http.MethodPost, "/", `{"topic":"a.b"}`, nil, 400, 40009},
		{"JSON delay too large", http.MethodPost, "/", `{"topic":"t","delay":"9 days"}`, nil, 400, 40006},
		{"JSON attach not http", http.MethodPost, "/", `{"topic":"t","attach":"file:///etc/passwd"}`, nil, 400, 40013},
		{"JSON too large", http.MethodPost, "/", `{"topic":"t","message":"` + strings.Repeat("a", 40000) + `"}`, nil, 413, 41303},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertError(t, hs.do(tt.method, tt.target, tt.body, tt.header), tt.status, tt.code)
		})
	}
}

// As in ntfy, 4095 bytes are a message and 4096 a file.
func TestPublishBodyLimitMakesAFile(t *testing.T) {
	hs := newHarness(t)
	if m := hs.publish("t", strings.Repeat("a", 4095), nil); len(m["message"].(string)) != 4095 || m["attachment"] != nil {
		t.Fatal("4095-byte body not stored whole as text")
	}
	m := hs.publish("t", strings.Repeat("a", 4096), nil)
	a, _ := m["attachment"].(map[string]any)
	if m["message"] != "You received a file: attachment.txt" || a["name"] != "attachment.txt" || a["size"] != float64(4096) || a["type"] != "text/plain; charset=utf-8" {
		t.Fatalf("4096 bytes: %v", m)
	}
}

func TestGetTopicRouting(t *testing.T) {
	hs := newHarness(t)
	for _, c := range []struct {
		target, accept string
		web            bool
	}{
		{"/mytopic", "text/html,application/xhtml+xml", true},
		{"/mytopic", "", false},
		{"/mytopic", "application/json", false},
		{"/favicon.svg", "", true},
		{"/setup", "", true},
		{"/", "", true},
		{"/assets/index-abc.js", "", true},
		{"/inbox", "", true},
		{"/help", "", true},
		{"/help/topics", "", true},
		{"/connect", "", true},
		{"/topics/backups", "", true},
		{"/m/wze9zgqK41Ab", "", true},
	} {
		rec := hs.do(http.MethodGet, c.target, "", map[string]string{"Accept": c.accept})
		gotWeb := rec.Body.String() == "web app"
		if gotWeb != c.web {
			t.Errorf("GET %s (Accept %q): web=%v, status %d %s", c.target, c.accept, gotWeb, rec.Code, rec.Body)
		}
		if !c.web {
			assertError(t, rec, 404, 40401)
		}
	}
	// The web app's /topics/{name} for topics named like an ntfy route:
	// page loads reach the web app, API clients still get ntfy's answer
	// ("topics" is a reserved name).
	for _, name := range []string{"json", "sse", "raw", "ws", "publish", "send", "trigger"} {
		rec := hs.do(http.MethodGet, "/topics/"+name, "", map[string]string{"Accept": "text/html"})
		if rec.Body.String() != "web app" {
			t.Errorf("page load of /topics/%s: %d %s", name, rec.Code, rec.Body)
		}
		assertError(t, hs.do(http.MethodGet, "/topics/"+name, "", nil), 400, 40010)
	}
}

func TestHealth(t *testing.T) {
	ms := &mockStore{}
	hs := newHarness(t, withStore(ms))
	rec := hs.do(http.MethodGet, "/v1/health", "", nil)
	if rec.Code != 200 || rec.Body.String() != `{"healthy":true}`+"\n" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	ms.pingErr = errors.New("unreadable")
	rec = hs.do(http.MethodGet, "/v1/health", "", nil)
	if rec.Code != 503 || rec.Body.String() != `{"healthy":false}`+"\n" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestPublishEchoesTheRequestedSpelling(t *testing.T) {
	hs := newHarness(t)
	hs.publish("Alerts", "first", nil)
	if m := hs.publish("ALERTS", "second", nil); m["topic"] != "ALERTS" {
		t.Fatalf("topic %v, want the spelling used in the request", m["topic"])
	}
}
