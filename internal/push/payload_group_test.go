// SPDX-License-Identifier: AGPL-3.0-only

package push

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// A repeat's push (DESIGN 5, "Update payload" and "Title"). Fails on
// 1.0.0-rc.6, which had no data.skirl.group, no counter and no quiet push.

// groupFit is the push of m as a repeat would send it, fitted.
func groupFit(t *testing.T, title, body string, tags []string, g *groupPush) (Payload, []byte) {
	t.Helper()
	m := msg(title, body, "")
	m.Tags = tags
	p := MessagePayload(m, "https://notify.example.com", strings.Repeat("r", 22), 3)
	withGroup(&p, g)
	b, err := Fit(&p)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > MaxPlaintext {
		t.Fatalf("%d bytes", len(b))
	}
	return p, b
}

// The counter goes first, before a tag's emoji and before a topic's name
// standing in for a missing title; from 2 on.
func TestGroupTitleCarriesTheCounterFirst(t *testing.T) {
	for _, c := range []struct {
		title string
		tags  []string
		count int
		want  string
	}{
		{"Integrity checksum changed.", nil, 1, "Integrity checksum changed."},
		{"Integrity checksum changed.", nil, 2, "×2 Integrity checksum changed."},
		{"Integrity checksum changed.", nil, 375, "×375 Integrity checksum changed."},
		{"Disk full", []string{"warning", "skull"}, 12, "×12 ⚠️ 💀 Disk full"},
		{"", nil, 12, "×12 alerts-uptime"},
		{"", []string{"rotating_light"}, 1200, "×1200 🚨 alerts-uptime"},
	} {
		p, _ := groupFit(t, c.title, "x", c.tags, &groupPush{seq: 7, count: c.count})
		if p.Notification.Title != c.want {
			t.Errorf("%q ×%d: title %q, want %q", c.title, c.count, p.Notification.Title, c.want)
		}
	}
}

// An alert of a group carries the group and alerts as any push; an
// update replaces the device's alert (its tag) without a sound, with the
// newest message's text and link.
func TestGroupPayload(t *testing.T) {
	alert, b := groupFit(t, "Backup failed", "nas1", nil, &groupPush{seq: 41, count: 1})
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	data := doc["notification"].(map[string]any)["data"].(map[string]any)["skirl"].(map[string]any)
	if g, ok := data["group"].(map[string]any); !ok || g["seq"] != float64(41) || g["count"] != float64(1) || g["update"] != false {
		t.Fatalf("data.skirl.group %v", data["group"])
	}
	if alert.Notification.Silent || alert.Notification.Tag != Tag(0, "abcdefghijkl") {
		t.Fatalf("the alert: %+v", alert.Notification)
	}
	up, _ := groupFit(t, "Backup failed", "nas1 again", nil, &groupPush{seq: 41, count: 9, update: true, tag: "t5:first00001"})
	n := up.Notification
	if !n.Silent || n.Tag != "t5:first00001" || n.Body != "nas1 again" || n.Navigate != "https://notify.example.com/m/abcdefghijkl" ||
		n.Data.Skirl.ID != "abcdefghijkl" || n.Data.Skirl.Unread != 3 || *n.Data.Skirl.Group != (GroupData{Seq: 41, Count: 9, Update: true}) {
		t.Fatalf("the update: %+v", n)
	}
	// A message in no group says nothing of one.
	p := MessagePayload(msg("t", "b", ""), "https://notify.example.com", "r", 0)
	if b, _ := Fit(&p); strings.Contains(string(b), `"group"`) {
		t.Fatalf("a message in no group: %s", b)
	}
}

// Fit cuts a title from its end and never into the counter: the counter
// survives shortening, whatever the title is made of.
func TestFitKeepsTheCounter(t *testing.T) {
	for name, title := range map[string]string{
		"ascii":       strings.Repeat("t", 4000),
		"escaped":     strings.Repeat("\x01", 1500),
		"multi-byte":  strings.Repeat("日本語🚀", 900),
		"emoji title": strings.Repeat("🚀\x02", 600),
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := groupFit(t, title, strings.Repeat("b", 3000), []string{"warning"}, &groupPush{seq: 3, count: 375, update: true, tag: "t1:x"})
			got := p.Notification.Title
			if !strings.HasPrefix(got, "×375 ⚠️ ") || !strings.HasSuffix(got, "…") || !utf8.ValidString(got) {
				t.Fatalf("title %q…", got[:min(len(got), 40)])
			}
		})
	}
	// Even where the rest leaves room for little more than the counter, it
	// is kept whole: the tightest payload that fits at all.
	for n := 700; n > 0; n-- {
		p := Payload{Notification: Notification{Title: Counter(375) + strings.Repeat("\x01", 2000), Body: "b"}, keep: utf8.RuneCountInString(Counter(375))}
		p.Notification.Data.Skirl.Receipt = strings.Repeat("\x01", n) // six bytes each, escaped
		b, err := Fit(&p)
		if err != nil {
			continue
		}
		if !strings.HasPrefix(p.Notification.Title, "×375 ") || len(b) > MaxPlaintext {
			t.Fatalf("%d bytes, title %q", len(b), p.Notification.Title)
		}
		if n > 640 {
			t.Fatalf("fits with %d: the loop starts too low", n)
		}
		return
	}
	t.Fatal("never fits")
}
