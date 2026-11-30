// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	webpush "github.com/ergochat/webpush-go/v2"

	"github.com/homelabza/skirl/internal/store"
)

func encrypts(t *testing.T, plain []byte) int {
	t.Helper()
	priv, _ := ecdh.P256().GenerateKey(rand.Reader)
	keys := webpush.Keys{P256dh: priv.PublicKey()}
	body, err := webpush.EncryptNotification(plain, keys, 0)
	if err != nil {
		t.Fatalf("%d bytes do not encrypt: %v", len(plain), err)
	}
	return len(body)
}

func TestMaxPlaintextIsTheLibrarysLimit(t *testing.T) {
	priv, _ := ecdh.P256().GenerateKey(rand.Reader)
	keys := webpush.Keys{P256dh: priv.PublicKey()}
	if _, err := webpush.EncryptNotification(make([]byte, MaxPlaintext), keys, 0); err != nil {
		t.Fatalf("MaxPlaintext does not fit: %v", err)
	}
	if _, err := webpush.EncryptNotification(make([]byte, MaxPlaintext+1), keys, 0); err == nil {
		t.Fatal("MaxPlaintext+1 fits: the limit is too low")
	}
}

func msg(title, body string, actions string) *store.Message {
	m := &store.Message{ID: "abcdefghijkl", Topic: "alerts-uptime", Time: 1_795_600_000, Title: title, Body: body, Priority: 4}
	if actions != "" {
		m.Actions = json.RawMessage(actions)
	}
	return m
}

func TestPushActions(t *testing.T) {
	got := pushActions(json.RawMessage(`[
		{"id":"c1","action":"copy","label":"Copy","value":"1"},
		{"id":"b1","action":"broadcast","label":"Tell"},
		{"id":"h0","action":"http","label":"Bad","url":"ftp://x.example/"},
		{"id":"","action":"http","label":"No id","url":"https://x.example/"},
		{"id":"h1","action":"http","label":"Open door","url":"https://door.example/open","headers":{"Authorization":"Bearer secret"},"body":"x"},
		{"id":"v1","action":"view","label":"Camera","url":"https://cam.example/"},
		{"id":"v2","action":"view","label":"Third","url":"https://third.example/"}]`))
	if len(got) != 2 || got[0] != (Action{Label: "Open door", Run: "h1"}) || got[1] != (Action{Label: "Camera", URL: "https://cam.example/"}) {
		t.Fatalf("%+v", got)
	}
	// The push never carries an http action's URL, headers or body.
	b := encode(&Payload{Notification: Notification{Data: NotificationData{Skirl: Data{Actions: got}}}})
	if strings.Contains(string(b), "secret") || strings.Contains(string(b), "door.example") {
		t.Fatalf("%s", b)
	}
}

func fit(t *testing.T, m *store.Message) (Payload, []byte) {
	t.Helper()
	p := MessagePayload(m, "https://notify.example.com", strings.Repeat("r", 22), 3)
	b, err := Fit(&p)
	if err != nil {
		t.Fatalf("Fit: %v", err)
	}
	if len(b) > MaxPlaintext {
		t.Fatalf("%d bytes > %d", len(b), MaxPlaintext)
	}
	if n := encrypts(t, b); n > int(webpush.MaxRecordSize) {
		t.Fatalf("encrypted record %d bytes", n)
	}
	var back Payload
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if !utf8.ValidString(back.Notification.Title) || !utf8.ValidString(back.Notification.Body) {
		t.Fatal("cut inside a character")
	}
	return back, b
}

func TestPayloadShape(t *testing.T) {
	m := msg("Mail server down", "3 failed checks <from> 2 probes & more", `[{"action":"view","label":"Open monitor","url":"https://status.example.com/mail"},
		{"action":"http","label":"Acknowledge","url":"https://status.example.com/ack"},
		{"action":"view","label":"Bad","url":"javascript:alert(1)"},
		{"action":"view","label":"Call","url":"tel:+27215550100"},
		{"action":"view","label":"Third","url":"https://example.com/3"}]`)
	p, raw := fit(t, m)
	var generic map[string]any
	_ = json.Unmarshal(raw, &generic)
	if generic["web_push"] != float64(8030) || generic["mutable"] != true {
		t.Fatalf("web_push %v, mutable %v", generic["web_push"], generic["mutable"])
	}
	if _, ok := generic["skirl"]; ok || len(generic) != 3 {
		t.Fatalf("top level %v: skirl belongs in notification.data", generic)
	}
	n := generic["notification"].(map[string]any)
	if _, ok := n["app_badge"]; ok {
		t.Fatal("app_badge sent")
	}
	if n["silent"] != false || n["mutable"] != true || n["tag"] != "t0:"+m.ID || n["navigate"] != "https://notify.example.com/m/abcdefghijkl" ||
		n["title"] != "Mail server down" || n["body"] != m.Body {
		t.Fatalf("notification %v", n)
	}
	// What a declarative browser copies into the Notification it hands the worker.
	if d, ok := n["data"].(map[string]any); !ok || d["skirl"].(map[string]any)["receipt"] != strings.Repeat("r", 22) {
		t.Fatalf("notification.data %v", n["data"])
	}
	if !strings.Contains(string(raw), "<from> 2 probes & more") {
		t.Fatal("HTML-escaped: wastes room")
	}
	s := p.Notification.Data.Skirl
	if s.V != 1 || s.ID != m.ID || s.Topic != "alerts-uptime" || s.Priority != 4 || s.Time != m.Time || s.Unread != 3 || len(s.Receipt) != 22 {
		t.Fatalf("skirl %+v", s)
	}
	// view actions with an allowed scheme, at most two
	if len(s.Actions) != 2 || s.Actions[0].Label != "Open monitor" || s.Actions[1].URL != "tel:+27215550100" {
		t.Fatalf("actions %+v", s.Actions)
	}
	// No title: the topic name; no priority: 3.
	m2 := msg("", "body", "")
	m2.Priority = 0
	p2, _ := fit(t, m2)
	if p2.Notification.Title != "alerts-uptime" || p2.Notification.Data.Skirl.Priority != 3 || p2.Notification.Data.Skirl.Actions != nil {
		t.Fatalf("defaults %+v", p2)
	}
}

func TestPayloadTruncation(t *testing.T) {
	actions := `[{"action":"view","label":"Open","url":"https://example.com/` + strings.Repeat("a", 1500) + `"},
		{"action":"view","label":"Other","url":"https://example.com/` + strings.Repeat("b", 1500) + `"}]`
	bigActions := `[{"action":"view","label":"Open","url":"https://example.com/` + strings.Repeat("a", 2000) + `"},
		{"action":"view","label":"Other","url":"https://example.com/` + strings.Repeat("b", 2000) + `"}]`
	cases := []struct {
		name               string
		title, body, acts  string
		wantActions        int
		titleCut, bodyCut  bool
		wantBodyAtLeastLen int
	}{
		{"fits", "Title", "short", "", 0, false, false, 5},
		{"long ASCII body", strings.Repeat("t", 1024), strings.Repeat("b", 4096), "", 0, false, true, 2500},
		{"multi-byte body", "Überwachung", strings.Repeat("日本語🚀é", 600), "", 0, false, true, 500},
		{"escaped body", "x", strings.Repeat("\"\\\x01", 1400), "", 0, false, true, 100},
		{"body cut, actions kept", "t", strings.Repeat("b", 4096), actions, 2, false, true, 100},
		// Two actions that alone are too big: they go, and the body gets the room.
		{"actions dropped", "t", strings.Repeat("b", 4096), bigActions, -1, false, true, 3000},
		{"title cut", strings.Repeat("\x01", 1024), "", "", 0, true, false, 0},
		// The spec's order: the body goes first, even when the title is the problem.
		{"emoji title cut", strings.Repeat("🚀\x02", 400), "body", "", 0, true, true, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := msg(c.title, c.body, c.acts)
			p, _ := fit(t, m)
			bodyCut := p.Notification.Body != c.body
			titleCut := p.Notification.Title != c.title && c.title != ""
			if bodyCut != c.bodyCut || titleCut != c.titleCut {
				t.Fatalf("body cut %v, title cut %v", bodyCut, titleCut)
			}
			if bodyCut && p.Notification.Body != "" && !strings.HasSuffix(p.Notification.Body, "…") {
				t.Fatalf("cut body without …: %q", p.Notification.Body[len(p.Notification.Body)-10:])
			}
			if titleCut && !strings.HasSuffix(p.Notification.Title, "…") {
				t.Fatal("cut title without …")
			}
			if c.wantActions >= 0 && len(p.Notification.Data.Skirl.Actions) != c.wantActions {
				t.Fatalf("%d actions, want %d", len(p.Notification.Data.Skirl.Actions), c.wantActions)
			}
			if c.wantActions < 0 && p.Notification.Data.Skirl.Actions != nil {
				t.Fatal("actions kept")
			}
			if utf8.RuneCountInString(p.Notification.Body) < c.wantBodyAtLeastLen {
				t.Fatalf("body cut to %d characters", utf8.RuneCountInString(p.Notification.Body))
			}
			// Cut as little as possible: one more character would not fit.
			if bodyCut && p.Notification.Body != "" {
				runes := []rune(strings.TrimSuffix(p.Notification.Body, "…"))
				orig := []rune(c.body)
				longer := p
				longer.Notification.Body = string(orig[:len(runes)+1]) + "…"
				if len(encode(&longer)) <= MaxPlaintext {
					t.Fatal("body cut more than needed")
				}
			}
		})
	}
}

func TestTestPayload(t *testing.T) {
	p := TestPayload("http://localhost:8080", strings.Repeat("r", 22), 0, 1_800_000_000)
	b, err := Fit(&p)
	if err != nil || !json.Valid(b) {
		t.Fatal(err)
	}
	if p.Notification.Navigate != "http://localhost:8080/settings" || p.Notification.Data.Skirl.ID != "" || p.Notification.Data.Skirl.V != 1 || p.Notification.Tag == "" ||
		!p.Mutable || !p.Notification.Mutable || p.WebPush != 8030 {
		t.Fatalf("%+v", p)
	}
}

// Only a picture stored on this server rides in a push: a device never
// fetches from wherever a publisher pointed.
func TestMessagePayloadImage(t *testing.T) {
	base := store.Message{ID: "abcdefghijkl", Topic: "cams", Body: "x"}
	for name, c := range map[string]struct {
		a    *store.Attachment
		want string
	}{
		"stored png": {&store.Attachment{Name: "a.png", Type: "image/png", FileID: "f1", Ext: "png"}, "https://skirl.example/file/f1.png"},
		"stored pdf": {&store.Attachment{Name: "a.pdf", Type: "application/pdf", FileID: "f2", Ext: "pdf"}, ""},
		"stored svg": {&store.Attachment{Name: "a.svg", Type: "text/xml; charset=utf-8", FileID: "f3", Ext: "xml"}, ""},
		"elsewhere":  {&store.Attachment{Name: "a.png", URL: "https://evil.example/a.png"}, ""},
		"none":       {nil, ""},
	} {
		m := base
		m.Attachment = c.a
		if got := MessagePayload(&m, "https://skirl.example", "t", 0).Notification.Image; got != c.want {
			t.Errorf("%s: image %q, want %q", name, got, c.want)
		}
	}
}

func TestPushTitleCarriesEmoji(t *testing.T) {
	m := msg("Disk full", "93%", "")
	m.Tags = []string{"warning", "backup", "skull"}
	p, _ := fit(t, m)
	if p.Notification.Title != "⚠️ 💀 Disk full" {
		t.Fatalf("title %q", p.Notification.Title)
	}
	m.Title = ""
	if p, _ := fit(t, m); p.Notification.Title != "⚠️ 💀 alerts-uptime" {
		t.Fatalf("no title: %q", p.Notification.Title)
	}
}
