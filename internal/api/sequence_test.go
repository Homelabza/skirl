// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

func TestSequenceOnNtfyRoutes(t *testing.T) {
	hs := newHarness(t, withKeepalive(time.Hour))
	srv := hs.serve()
	hs.publish("seq", "first", nil)
	s := hs.openStream(srv, "/seq/json")
	if s.json()["event"] != "open" {
		t.Fatal("no open")
	}
	v1 := hs.publish("seq", "v1", map[string]string{"X-Sequence-ID": "backup"})
	if v1["sequence_id"] != "backup" {
		t.Fatalf("v1 %v", v1)
	}
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		rec := hs.do(method, "/seq/backup", "update by "+method, nil)
		if m := decode(t, rec.Body.Bytes()); rec.Code != 200 || m["sequence_id"] != "backup" || m["event"] != "message" {
			t.Fatalf("%s update: %d %s", method, rec.Code, rec.Body)
		}
	}
	for _, c := range []struct{ method, path, event string }{
		{http.MethodPut, "/seq/backup/clear", "message_clear"},
		{http.MethodGet, "/seq/backup/read", "message_clear"},
		{http.MethodGet, "/seq/never-used/clear", "message_clear"},
		{http.MethodDelete, "/seq/backup", "message_delete"},
		{http.MethodGet, "/seq/other/delete", "message_delete"},
	} {
		rec := hs.do(c.method, c.path, "", nil)
		m := decode(t, rec.Body.Bytes())
		if rec.Code != 200 || m["event"] != c.event || m["message"] != nil || len(m["id"].(string)) != 12 || m["id"] == m["sequence_id"] {
			t.Fatalf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	// The stream saw every one: three messages, then the five events.
	var events []string
	for range 8 {
		m := s.json()
		events = append(events, m["event"].(string))
	}
	if strings.Join(events, ",") != "message,message,message,message_clear,message_clear,message_clear,message_delete,message_delete" {
		t.Fatalf("stream %v", events)
	}
	// A poll: the deleted messages are gone (Skirl removes them), the events stay.
	poll := hs.do(http.MethodGet, "/seq/json?poll=1", "", nil).Body.String()
	if strings.Contains(poll, `"v1"`) || strings.Contains(poll, "update by") || strings.Count(poll, "message_delete") != 2 || !strings.Contains(poll, `"first"`) {
		t.Fatalf("poll %s", poll)
	}
	// ntfy's answers for paths that are no route.
	assertError(t, hs.do(http.MethodDelete, "/seq/bad%20id", "", nil), 404, 40401)
	assertError(t, hs.do(http.MethodPost, "/seq/backup/clear", "", nil), 404, 40401)
}

func TestSequenceInTheInbox(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	hs.publish("seq", "other", nil)
	hs.publish("seq", "v1", map[string]string{"SID": "disk"})
	hs.publish("seq", "v2", map[string]string{"SID": "disk"})
	last := hs.do(http.MethodPost, "/seq/disk", "v3", nil)
	id := decode(t, last.Body.Bytes())["id"].(string)
	page := decode(t, hs.api(http.MethodGet, "/api/v1/messages?topic=seq", "", admin).Body.Bytes())["messages"].([]any)
	if len(page) != 2 {
		t.Fatalf("one row per sequence: %v", page)
	}
	newest := page[0].(map[string]any)
	if newest["id"] != id || newest["message"] != "v3" || newest["updates"] != float64(2) || newest["sequence_id"] != "disk" || newest["read"] != false {
		t.Fatalf("newest %v", newest)
	}
	if other := page[1].(map[string]any); other["sequence_id"] != other["id"] || other["updates"] != float64(0) {
		t.Fatalf("a message without a sequence %v", other)
	}
	// Unread follows the newest: two rows unread, not four.
	if topic := decode(t, hs.api(http.MethodGet, "/api/v1/topics/seq", "", admin).Body.Bytes()); topic["unread"] != float64(2) {
		t.Fatalf("unread %v", topic["unread"])
	}
	versions := decode(t, hs.api(http.MethodGet, "/api/v1/messages/"+id+"/versions", "", admin).Body.Bytes())["messages"].([]any)
	if len(versions) != 3 || versions[2].(map[string]any)["message"] != "v1" {
		t.Fatalf("versions %v", versions)
	}
	// A message updated by its own id (no sequence id given before).
	plain := hs.publish("seq", "plain", nil)
	hs.do(http.MethodPost, "/seq/"+plain["id"].(string), "plain, edited", nil)
	page = decode(t, hs.api(http.MethodGet, "/api/v1/messages?topic=seq", "", admin).Body.Bytes())["messages"].([]any)
	if len(page) != 3 || page[0].(map[string]any)["message"] != "plain, edited" || page[0].(map[string]any)["updates"] != float64(1) {
		t.Fatalf("by its id: %v", page)
	}
}

func TestSequenceClearMarksEveryCopyRead(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	ann, _ := hs.member("ann", auth.NewUser{})
	hs.publish("seq", "x", nil)
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "seq").ID, ann.ID, store.Grant{CanRead: true})
	hs.publish("seq", "v1", map[string]string{"SID": "job"})
	hs.publish("seq", "v2", map[string]string{"SID": "job"})
	if r := hs.do(http.MethodPut, "/seq/job/clear", "", nil); r.Code != 200 {
		t.Fatalf("clear: %d", r.Code)
	}
	for who, h := range map[string]map[string]string{"admin": admin, "ann": hs.session("ann")} {
		page := decode(t, hs.api(http.MethodGet, "/api/v1/messages?topic=seq", "", h).Body.Bytes())["messages"].([]any)
		if page[0].(map[string]any)["message"] != "v2" || page[0].(map[string]any)["read"] != true {
			t.Fatalf("%s: %v", who, page[0])
		}
	}
}

func TestSequenceDeleteTakesFilesAndScheduledOnes(t *testing.T) {
	clk := &clock{t: testNow}
	hs := newHarness(t, withNow(clk.now))
	_, path := hs.upload("seq", pngHead, map[string]string{"Filename": "a.png", "SID": "cam"})
	hs.publish("seq", "later", map[string]string{"SID": "cam", "In": "1h"})
	if r := hs.do(http.MethodGet, path, "", nil); r.Code != 200 {
		t.Fatalf("before: %d", r.Code)
	}
	if r := hs.do(http.MethodDelete, "/seq/cam", "", nil); r.Code != 200 {
		t.Fatalf("delete: %d", r.Code)
	}
	assertError(t, hs.do(http.MethodGet, path, "", nil), 404, 40401)
	clk.add(2 * time.Hour)
	if n := hs.h.DeliverDue(t.Context()); n != 0 {
		t.Fatalf("a deleted sequence's scheduled message went out: %d", n)
	}
	// An update replaces a version still waiting, as in ntfy.
	hs.publish("seq", "plan A", map[string]string{"SID": "plan", "In": "1h"})
	hs.do(http.MethodPost, "/seq/plan", "plan B, now", nil)
	scheduled := hs.do(http.MethodGet, "/seq/json?poll=1&scheduled=1", "", nil).Body.String()
	if strings.Contains(scheduled, "plan A") || !strings.Contains(scheduled, "plan B") {
		t.Fatalf("replaced: %s", scheduled)
	}
}

func TestSequenceNeedsPublishRights(t *testing.T) {
	hs := newHarness(t)
	u, tok := hs.member("reader", auth.NewUser{NoTopicCreation: true})
	hs.publish("seq", "x", map[string]string{"SID": "s"})
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "seq").ID, u.ID, store.Grant{CanRead: true})
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/seq/s"}, {http.MethodPut, "/seq/s/clear"}, {http.MethodDelete, "/seq/s"}, {http.MethodGet, "/seq/s/delete"},
	} {
		assertError(t, hs.do(c.method, c.path, "x", bearer(tok)), 403, 40301)
		assertError(t, hs.do(c.method, c.path, "x", map[string]string{"Authorization": ""}), 403, 40301)
	}
}

func TestSequenceOnTheEventStream(t *testing.T) {
	hs := newHarness(t, withKeepalive(time.Hour))
	srv := hs.serve()
	_, tok := hs.member("ann", auth.NewUser{})
	hs.publish("mine", "first", bearer(tok))
	s := hs.openEvents(srv, hs.session("ann"))
	s.expect("hello", "{}")
	hs.publish("mine", "v1", map[string]string{"X-Sequence-ID": "job", "Authorization": "Bearer " + tok})
	s.expect("message", `"sequence_id":"job"`)
	hs.do(http.MethodPost, "/mine/job", "v2", bearer(tok))
	s.expect("message", `"sequence_id":"job"`)
	// A delete reaches the tab as its own event; a clear as read events.
	hs.do(http.MethodPut, "/mine/job/clear", "", bearer(tok))
	// (Two channels: the read events and the clear come in either order.)
	got := map[string]int{}
	for range 3 {
		r := s.next()
		if r.event == "read" && !strings.Contains(r.data, `"read":true`) ||
			r.event == "message_clear" && r.data != `{"topic":"mine","sequence_id":"job"}` {
			t.Fatalf("%v", r)
		}
		got[r.event]++
	}
	if got["read"] != 2 || got["message_clear"] != 1 {
		t.Fatalf("events %v", got)
	}
	hs.do(http.MethodDelete, "/mine/job", "", bearer(tok))
	s.expect("message_delete", `{"topic":"mine","sequence_id":"job"}`)
}

// docs/specs/T3.md, item 6: the app's Delete is ntfy's delete by sequence,
// for whoever may publish to the topic and act on the sequence (its
// sender, the topic's managers, admins: SEC2), and reaches ntfy's streams
// too.
func TestDeleteMessageFromTheApp(t *testing.T) {
	hs := newHarness(t, withKeepalive(time.Hour))
	srv := hs.serve()
	admin := hs.adminSession()
	reader, _ := hs.member("reader", auth.NewUser{NoTopicCreation: true})
	sender, _ := hs.member("sender", auth.NewUser{NoTopicCreation: true})
	hs.publish("seq", "keep", nil)
	hs.publish("seq", "v1", map[string]string{"SID": "job"})
	v2 := hs.publish("seq", "v2", map[string]string{"SID": "job"})
	id := v2["id"].(string)
	topic := mustTopic(t, hs, "seq").ID
	_ = hs.store.SetGrant(t.Context(), topic, reader.ID, store.Grant{CanRead: true})
	_ = hs.store.SetGrant(t.Context(), topic, sender.ID, store.Grant{CanRead: true, CanPublish: true})
	ntfy := hs.openStream(srv, "/seq/json")
	if ntfy.json()["event"] != "open" {
		t.Fatal("no open")
	}

	// Reading is not enough; a message that does not exist is not found.
	assertError(t, hs.api(http.MethodDelete, "/api/v1/messages/"+id, "", hs.session("reader")), 403, 40301)
	assertError(t, hs.api(http.MethodDelete, "/api/v1/messages/AAAAAAAAAAAA", "", admin), 404, 40490)
	// A token is not a session: the app's routes take the cookie.
	_, tok := hs.member("bot", auth.NewUser{})
	assertError(t, hs.api(http.MethodDelete, "/api/v1/messages/"+id, "", bearer(tok)), 403, 40301)

	// Sending is not enough either: the sequence is the admin's token's,
	// and belongs to its sender (SEC2, AUTHZ2).
	assertError(t, hs.api(http.MethodDelete, "/api/v1/messages/"+id, "", hs.session("sender")), 403, 40371)
	if r := hs.api(http.MethodGet, "/api/v1/messages/"+id, "", hs.session("sender")); !strings.Contains(r.Body.String(), `"can_delete":false`) {
		t.Fatalf("the message says the sender may delete it: %d %s", r.Code, r.Body)
	}
	if r := hs.api(http.MethodDelete, "/api/v1/messages/"+id, "", admin); r.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", r.Code, r.Body)
	}
	// Every version went, for everyone; the other message stayed.
	page := hs.api(http.MethodGet, "/api/v1/messages?topic=seq", "", admin).Body.String()
	if strings.Contains(page, `"v1"`) || strings.Contains(page, `"v2"`) || !strings.Contains(page, `"keep"`) {
		t.Fatalf("after delete: %s", page)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages/"+id, "", admin), 404, 40490)
	// ntfy's clients hear it as from DELETE /seq/job.
	if ev := ntfy.json(); ev["event"] != "message_delete" || ev["sequence_id"] != "job" {
		t.Fatalf("stream %v", ev)
	}
	// What the sender sent, the sender may delete.
	own := hs.publish("seq", "mine", basicAuth("sender", "sender-password"))["id"].(string)
	if r := hs.api(http.MethodGet, "/api/v1/messages/"+own, "", hs.session("sender")); !strings.Contains(r.Body.String(), `"can_delete":true`) {
		t.Fatalf("the sender's own message: %d %s", r.Code, r.Body)
	}
	if r := hs.api(http.MethodDelete, "/api/v1/messages/"+own, "", hs.session("sender")); r.Code != http.StatusNoContent {
		t.Fatalf("delete own: %d %s", r.Code, r.Body)
	}
}
