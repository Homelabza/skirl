// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

type page struct {
	Messages []struct {
		ID       string   `json:"id"`
		Topic    string   `json:"topic"`
		Title    string   `json:"title"`
		Message  string   `json:"message"`
		Priority int      `json:"priority"`
		Tags     []string `json:"tags"`
		Event    string   `json:"event"`
		Seq      int64    `json:"seq"`
		Read     bool     `json:"read"`
	} `json:"messages"`
	Next string `json:"next"`
}

// list GETs /api/v1/messages with the session and returns "id*" (unread)
// or "id" per message, plus the next cursor.
func (hs *harness) list(sess map[string]string, query string) (string, page) {
	hs.t.Helper()
	rec := hs.api(http.MethodGet, "/api/v1/messages?"+query, "", sess)
	if rec.Code != 200 {
		hs.t.Fatalf("GET /messages?%s: %d %s", query, rec.Code, rec.Body)
	}
	var p page
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		hs.t.Fatal(err)
	}
	out := make([]string, len(p.Messages))
	for i, m := range p.Messages {
		out[i] = m.Message
		if !m.Read {
			out[i] += "*"
		}
	}
	return strings.Join(out, ","), p
}

func (hs *harness) topicJSON(sess map[string]string, name string) map[string]any {
	hs.t.Helper()
	rec := hs.api(http.MethodGet, "/api/v1/topics/"+name, "", sess)
	if rec.Code != 200 {
		hs.t.Fatalf("GET topic %s: %d %s", name, rec.Code, rec.Body)
	}
	return decode(hs.t, rec.Body.Bytes())
}

func (hs *harness) idOf(sess map[string]string, text string) (string, int64) {
	hs.t.Helper()
	_, p := hs.list(sess, "limit=100&q="+url.QueryEscape(text))
	for _, m := range p.Messages {
		if m.Message == text {
			return m.ID, m.Seq
		}
	}
	hs.t.Fatalf("no message %q", text)
	return "", 0
}

func TestInboxFollowsGrantsAndCreation(t *testing.T) {
	hs := newHarness(t)
	ctx := context.Background()
	ann, annTok := hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")

	// Publishing creates the topic and subscribes the creator, with the
	// first message unread.
	hs.publish("mine", "first", bearer(annTok))
	if got, _ := hs.list(annS, ""); got != "first*" {
		t.Fatalf("creator's inbox: %s", got)
	}
	tj := hs.topicJSON(annS, "mine")
	if tj["subscribed"] != true || tj["unread"] != float64(1) || tj["last_message_time"] != float64(testNow.Unix()) {
		t.Fatalf("topic %v", tj)
	}

	// A topic made by the admin: not in ann's inbox until she gets read.
	hs.publish("ops", "before the grant", nil)
	if got, _ := hs.list(annS, ""); got != "first*" {
		t.Fatalf("ops leaked into the inbox: %s", got)
	}
	admin := hs.adminSession()
	if rec := hs.api(http.MethodPut, "/api/v1/topics/ops/access/ann", `{"can_read":true}`, admin); rec.Code != 200 {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}
	// Stored before the grant: read. Later: unread.
	hs.publish("ops", "after the grant", nil)
	if got, _ := hs.list(annS, ""); got != "after the grant*,before the grant,first*" {
		t.Fatalf("after the grant: %s", got)
	}
	// Tokens may read the topic list; counts describe the owner.
	rec := hs.api(http.MethodGet, "/api/v1/topics", "", bearer(annTok))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"name":"ops"`) ||
		!strings.Contains(rec.Body.String(), `"subscribed":true,"unread":1,"unread_urgent":0`) {
		t.Fatalf("topics with a token: %d %s", rec.Code, rec.Body)
	}

	// Made private behind the user's back (as the CLI would): the
	// subscription stays, but nothing of the topic is shown.
	if err := hs.store.SetGrant(ctx, mustTopic(t, hs, "ops").ID, ann.ID, store.Grant{CanPublish: true}); err != nil {
		t.Fatal(err)
	}
	// Re-add the subscription by hand, as a stale row would look.
	if _, err := hs.store.Subscribe(ctx, ann.ID, mustTopic(t, hs, "ops").ID, true, 1); err != nil {
		t.Fatal(err)
	}
	if got, _ := hs.list(annS, ""); got != "first*" {
		t.Fatalf("unreadable topic listed: %s", got)
	}
	if got, _ := hs.list(annS, "q=grant"); got != "" {
		t.Fatalf("unreadable topic searched: %s", got)
	}
	tj = hs.topicJSON(annS, "ops")
	if tj["can_read"] != false || tj["unread"] != float64(0) || tj["subscribed"] != false {
		t.Fatalf("publish-only topic shows inbox state: %v", tj)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages?topic=ops", "", annS), 403, 40301)

	// Removing the grant through the API takes the topic out.
	_ = hs.store.SetGrant(ctx, mustTopic(t, hs, "ops").ID, ann.ID, store.Grant{CanRead: true})
	if rec := hs.api(http.MethodDelete, "/api/v1/topics/ops/access/ann", "", admin); rec.Code != 204 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	subs, _ := hs.store.Subscriptions(ctx, hs.ws, ann.ID)
	if len(subs) != 1 || subs[0].Name != "mine" {
		t.Fatalf("subscriptions after revoke: %+v", subs)
	}
}

func TestSubscribeYourself(t *testing.T) {
	hs := newHarness(t)
	_, annTok := hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	hs.publish("open", "old news", nil)
	hs.setVisibility("open", store.VisibilityPublicRead)
	hs.publish("closed", "secret", nil)

	// A public topic can be read without subscribing...
	if got, _ := hs.list(annS, "topic=open"); got != "old news" {
		t.Fatalf("unsubscribed public topic: %s", got)
	}
	// ...and added to the inbox; what is stored counts as read.
	rec := hs.api(http.MethodPut, "/api/v1/topics/open/subscription", "", annS)
	if rec.Code != 200 || decode(t, rec.Body.Bytes())["subscribed"] != true {
		t.Fatalf("subscribe: %d %s", rec.Code, rec.Body)
	}
	hs.publish("open", "fresh", nil)
	if got, _ := hs.list(annS, ""); got != "fresh*,old news" {
		t.Fatalf("after subscribing: %s", got)
	}
	// Twice is fine.
	if rec := hs.api(http.MethodPut, "/api/v1/topics/open/subscription", "", annS); rec.Code != 200 {
		t.Fatalf("subscribe again: %d", rec.Code)
	}
	// No read access, or no such topic: the same 403. Admins get 404.
	assertError(t, hs.api(http.MethodPut, "/api/v1/topics/closed/subscription", "", annS), 403, 40301)
	assertError(t, hs.api(http.MethodPut, "/api/v1/topics/nothing/subscription", "", annS), 403, 40301)
	assertError(t, hs.api(http.MethodPut, "/api/v1/topics/nothing/subscription", "", hs.adminSession()), 404, 40490)
	// Session only.
	assertError(t, hs.api(http.MethodPut, "/api/v1/topics/open/subscription", "", bearer(annTok)), 403, 40301)
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages", "", bearer(annTok)), 403, 40301)

	rec = hs.api(http.MethodDelete, "/api/v1/topics/open/subscription", "", annS)
	if rec.Code != 200 || decode(t, rec.Body.Bytes())["subscribed"] != false {
		t.Fatalf("unsubscribe: %d %s", rec.Code, rec.Body)
	}
	if got, _ := hs.list(annS, ""); got != "" {
		t.Fatalf("after unsubscribing: %s", got)
	}
}

func TestMessagesListAndReadState(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	for i := 1; i <= 7; i++ {
		hdr := map[string]string{}
		if i%3 == 0 {
			hdr["Priority"] = "5"
		}
		hs.publish("alerts", "a"+strconv.Itoa(i), hdr)
	}
	hs.publish("backups", "b1", map[string]string{"Tags": "nas,weekly", "Title": "Weekly"})

	got, p := hs.list(admin, "limit=3")
	if got != "b1*,a7*,a6*" || p.Next == "" {
		t.Fatalf("first page %s next %q", got, p.Next)
	}
	if m := p.Messages[0]; m.Topic != "backups" || m.Title != "Weekly" || len(m.Tags) != 2 || m.Event != "message" || m.Seq == 0 {
		t.Fatalf("message shape %+v", m)
	}
	got, p = hs.list(admin, "limit=3&before="+p.Next)
	if got != "a5*,a4*,a3*" {
		t.Fatalf("second page %s", got)
	}
	got, p = hs.list(admin, "limit=3&before="+p.Next)
	if got != "a2*,a1*" || p.Next != "" {
		t.Fatalf("last page %s next %q", got, p.Next)
	}
	if got, _ := hs.list(admin, "min_priority=4"); got != "a6*,a3*" {
		t.Fatalf("urgent %s", got)
	}
	if got, _ := hs.list(admin, "topic=backups"); got != "b1*" {
		t.Fatalf("one topic %s", got)
	}
	if got, _ := hs.list(admin, "q=nas"); got != "b1*" {
		t.Fatalf("search by tag %s", got)
	}

	// One message read, then unread again.
	id, seq := hs.idOf(admin, "a6")
	if rec := hs.api(http.MethodPost, "/api/v1/messages/"+id+"/read", "", admin); rec.Code != 204 {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api(http.MethodGet, "/api/v1/messages/"+id, "", admin); !strings.Contains(rec.Body.String(), `"read":true`) {
		t.Fatalf("GET message: %s", rec.Body)
	}
	if got, _ := hs.list(admin, "unread=1&min_priority=4"); got != "a3*" {
		t.Fatalf("unread urgent %s", got)
	}
	_ = hs.api(http.MethodPost, "/api/v1/messages/"+id+"/unread", "", admin)
	if got, _ := hs.list(admin, "unread=1&min_priority=4"); got != "a6*,a3*" {
		t.Fatalf("after unread %s", got)
	}

	// Mark all read through a6 in alerts: a7 and backups stay unread.
	if rec := hs.api(http.MethodPost, "/api/v1/messages/read-all", `{"topic":"alerts","through":`+strconv.FormatInt(seq, 10)+`}`, admin); rec.Code != 204 {
		t.Fatalf("read-all: %d %s", rec.Code, rec.Body)
	}
	if got, _ := hs.list(admin, "unread=1"); got != "b1*,a7*" {
		t.Fatalf("after read-all in alerts %s", got)
	}
	tj := hs.topicJSON(admin, "alerts")
	if tj["unread"] != float64(1) || tj["unread_urgent"] != float64(0) {
		t.Fatalf("alerts counts %v", tj)
	}
	_, bSeq := hs.idOf(admin, "b1")
	if rec := hs.api(http.MethodPost, "/api/v1/messages/read-all", `{"through":`+strconv.FormatInt(bSeq, 10)+`}`, admin); rec.Code != 204 {
		t.Fatalf("read-all everywhere: %d", rec.Code)
	}
	if got, _ := hs.list(admin, "unread=1"); got != "" {
		t.Fatalf("after read-all %s", got)
	}

	// Bad parameters.
	for _, q := range []string{"limit=0", "limit=101", "limit=x", "min_priority=6", "min_priority=0", "before=-1", "before=abc"} {
		assertError(t, hs.api(http.MethodGet, "/api/v1/messages?"+q, "", admin), 400, 40099)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages?q="+url.QueryEscape("a b c d e f g h i"), "", admin), 400, 40098)
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages?q="+strings.Repeat("x", 201), "", admin), 400, 40098)
	if got, _ := hs.list(admin, "q="+url.QueryEscape(`"* OR NOT ("`)); got != "" {
		t.Fatalf("operators matched %s", got)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages/read-all", `{"through":0}`, admin), 400, 40099)
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages/read-all", `{"through":1,"topic":"nothing"}`, admin), 404, 40490)
}

func TestMessageAccess(t *testing.T) {
	hs := newHarness(t)
	_, annTok := hs.member("ann", auth.NewUser{})
	annS := hs.session("ann")
	hs.publish("closed", "secret", nil)
	admin := hs.adminSession()
	id, _ := hs.idOf(admin, "secret")
	for _, p := range []string{"/api/v1/messages/" + id, "/api/v1/messages/AAAAAAAAAAAA", "/api/v1/messages/short"} {
		assertError(t, hs.api(http.MethodGet, p, "", annS), 403, 40301)
		assertError(t, hs.api(http.MethodPost, p+"/read", "", annS), 403, 40301)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages/AAAAAAAAAAAA", "", admin), 404, 40490)
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages/"+id, "", bearer(annTok)), 403, 40301)
	if rec := hs.api(http.MethodGet, "/api/v1/messages/"+id, "", admin); rec.Code != 200 {
		t.Fatalf("admin: %d", rec.Code)
	}
}

func TestComposeUsesThePublishPath(t *testing.T) {
	hs := newHarness(t)
	_, _ = hs.member("ann", auth.NewUser{})
	hs.member("viewer", auth.NewUser{NoTopicCreation: true})
	annS, viewerS := hs.session("ann"), hs.session("viewer")
	srv := hs.serve()
	hs.publish("watched", "existing", nil)
	live := hs.openStream(srv, "/watched/json")
	live.json() // open

	body := `{"topic":"composed","title":"From the web","message":"  hello  ","priority":4,"tags":["a"," b ",""],"markdown":true}`
	rec := hs.api(http.MethodPost, "/api/v1/messages", body, annS)
	if rec.Code != 200 {
		t.Fatalf("compose: %d %s", rec.Code, rec.Body)
	}
	m := decode(t, rec.Body.Bytes())
	if m["topic"] != "composed" || m["message"] != "hello" || m["priority"] != float64(4) || m["content_type"] != "text/markdown" ||
		m["read"] != false || m["seq"] == nil || len(m["tags"].([]any)) != 2 {
		t.Fatalf("composed message %v", m)
	}
	// The creator's inbox has it, unread.
	if got, _ := hs.list(annS, ""); got != "hello*" {
		t.Fatalf("inbox %s", got)
	}
	// Fan-out reaches ntfy subscribers, as for any publish.
	rec = hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"watched","message":"to the ntfy stream"}`, hs.adminSession())
	if rec.Code != 200 {
		t.Fatalf("compose to watched: %d %s", rec.Code, rec.Body)
	}
	if got := live.json(); got["message"] != "to the ntfy stream" {
		t.Fatalf("ntfy stream got %v", got)
	}

	// The same rules as publishing.
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"new-one","message":"x"}`, viewerS), 403, 40301)
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"watched","message":"x"}`, viewerS), 403, 40301)
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"inbox","message":"x"}`, annS), 400, 40010)
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"","message":"x"}`, annS), 400, 40009)
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"composed","priority":9}`, annS), 400, 40007)
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"composed","title":"`+strings.Repeat("t", 1025)+`"}`, annS), 400, 40057)
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"composed","message":"`+strings.Repeat("m", 4097)+`"}`, annS), 413, 41390)
	assertError(t, hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"composed","click":"x"}`, annS), 400, 40024)
}
