// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// Groups in the app's API (RC7, DESIGN section 4): one row per group, a
// search and the group's own page show every message, counts take a
// group once, and opening it marks it all read.

type groupedPage struct {
	Messages []struct {
		ID      string `json:"id"`
		Message string `json:"message"`
		Seq     int64  `json:"seq"`
		Read    bool   `json:"read"`
		Group   *struct {
			Seq   int64 `json:"seq"`
			Count int   `json:"count"`
			First int64 `json:"first"`
			Last  int64 `json:"last"`
		} `json:"group"`
	} `json:"messages"`
	Next string `json:"next"`
}

func (hs *harness) groupedList(sess map[string]string, path string) groupedPage {
	hs.t.Helper()
	rec := hs.api(http.MethodGet, path, "", sess)
	if rec.Code != 200 {
		hs.t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
	}
	var p groupedPage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		hs.t.Fatal(err)
	}
	return p
}

// all follows a list's next cursor to its end.
func (hs *harness) all(sess map[string]string, path string) groupedPage {
	hs.t.Helper()
	var out groupedPage
	next := ""
	for {
		p := hs.groupedList(sess, path+"&before="+next)
		out.Messages = append(out.Messages, p.Messages...)
		if p.Next == "" {
			return out
		}
		next = p.Next
	}
}

// wazuh publishes 375 repeats (one title, 375 files) and returns their ids,
// oldest first.
func (hs *harness) wazuh(topic string) []string {
	hs.t.Helper()
	ids := make([]string, 375)
	for i := range ids {
		ids[i] = hs.alert(topic, fmt.Sprintf("File /etc/f%d modified", i), nil)
	}
	return ids
}

func unread(t *testing.T, hs *harness, sess map[string]string, topic string) float64 {
	t.Helper()
	n, _ := hs.topicJSON(sess, topic)["unread"].(float64)
	return n
}

// 375 repeats: one row with count 375 and the newest text; every one
// found by search, opened and deleted on its own; unread counts the group
// once; opening it marks all read (TestAGroupOnTheStream: what the
// stream says).
func TestRepeatsInTheApp(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	hs.publish("alerts", "nas01 disk full", nil)
	if rec := hs.api(http.MethodPut, "/api/v1/topics/alerts/subscription", "", admin); rec.Code != 200 {
		t.Fatalf("subscribe: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api(http.MethodPost, "/api/v1/messages/read-all", `{"topic":"alerts","through":1000000}`, admin); rec.Code != 204 {
		t.Fatalf("read all: %d", rec.Code)
	}
	ids := hs.wazuh("alerts")

	rows := hs.groupedList(admin, "/api/v1/messages?topic=alerts")
	if len(rows.Messages) != 2 {
		t.Fatalf("%d rows, want the group and the disk", len(rows.Messages))
	}
	row := rows.Messages[0]
	if row.ID != ids[374] || row.Message != "File /etc/f374 modified" || row.Group == nil || row.Group.Count != 375 || row.Read {
		t.Fatalf("the group's row: %+v %+v", row, row.Group)
	}
	group := row.Group.Seq
	if inbox := hs.groupedList(admin, "/api/v1/messages"); len(inbox.Messages) != 2 || inbox.Messages[0].Group.Count != 375 {
		t.Fatalf("inbox: %+v", inbox)
	}
	if n := unread(t, hs, admin, "alerts"); n != 1 {
		t.Fatalf("unread %v, want 1: the group counts once", n)
	}

	found := hs.all(admin, "/api/v1/messages?limit=100&q=modified")
	if len(found.Messages) != 375 {
		t.Fatalf("search found %d of 375", len(found.Messages))
	}
	inGroup := hs.all(admin, "/api/v1/messages/"+ids[100]+"/group?limit=100")
	if len(inGroup.Messages) != 375 || inGroup.Messages[0].ID != ids[374] || inGroup.Messages[374].ID != ids[0] {
		t.Fatalf("the group's page: %d", len(inGroup.Messages))
	}
	for i, id := range ids {
		rec := hs.api(http.MethodGet, "/api/v1/messages/"+id, "", admin)
		m := decode(t, rec.Body.Bytes())
		g, _ := m["group"].(map[string]any)
		if rec.Code != 200 || m["message"] != fmt.Sprintf("File /etc/f%d modified", i) || g == nil || g["seq"] != float64(group) {
			t.Fatalf("%s: %d %v", id, rec.Code, m)
		}
	}

	// Opening the group marks every message of it read.
	if rec := hs.api(http.MethodPost, "/api/v1/messages/"+ids[3]+"/group/read", "", admin); rec.Code != 204 {
		t.Fatalf("group read: %d %s", rec.Code, rec.Body)
	}
	for _, m := range hs.all(admin, "/api/v1/messages/"+ids[3]+"/group?limit=100").Messages {
		if !m.Read {
			t.Fatalf("%s still unread", m.ID)
		}
	}
	if n := unread(t, hs, admin, "alerts"); n != 0 {
		t.Fatalf("unread %v after opening the group", n)
	}
	if rec := hs.api(http.MethodPost, "/api/v1/messages/"+ids[3]+"/group/unread", "", admin); rec.Code != 204 {
		t.Fatalf("group unread: %d", rec.Code)
	}
	if n := unread(t, hs, admin, "alerts"); n != 1 {
		t.Fatalf("unread %v after marking the group unread", n)
	}

	// Each can be deleted on its own; the row then counts 374.
	if rec := hs.api(http.MethodDelete, "/api/v1/messages/"+ids[200], "", admin); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if row := hs.groupedList(admin, "/api/v1/messages?topic=alerts").Messages[0]; row.Group.Count != 374 || row.ID != ids[374] {
		t.Fatalf("after one went: %+v", row.Group)
	}
	// A message in no group is a group's page of itself.
	disk := rows.Messages[1].ID
	if p := hs.groupedList(admin, "/api/v1/messages/"+disk+"/group"); len(p.Messages) != 1 || p.Messages[0].ID != disk {
		t.Fatalf("a message alone: %+v", p)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/messages/"+disk+"/group?limit=101", "", admin), 400, 40099)
}

// A member who may not read the topic gets the same 403 from the group's
// routes as from the message's; two people's read state stays their own.
func TestAGroupIsReadByThoseWhoMayReadItsTopic(t *testing.T) {
	hs := newHarness(t)
	ctx := context.Background()
	ann, _ := hs.member("ann", auth.NewUser{})
	hs.member("eve", auth.NewUser{})
	annS, eveS, admin := hs.session("ann"), hs.session("eve"), hs.adminSession()
	hs.publish("alerts", "made", nil)
	alerts := mustTopic(t, hs, "alerts")
	if err := hs.store.SetGrant(ctx, alerts.ID, ann.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	if rec := hs.api(http.MethodPut, "/api/v1/topics/alerts/subscription", "", admin); rec.Code != 200 {
		t.Fatalf("subscribe: %d", rec.Code)
	}
	a := hs.alert("alerts", "File /etc/a", nil)
	hs.alert("alerts", "File /etc/b", nil)
	for _, path := range []string{"", "/group"} {
		assertError(t, hs.api(http.MethodGet, "/api/v1/messages/"+a+path, "", eveS), 403, 40301)
		assertError(t, hs.api(http.MethodGet, "/api/v1/messages/nosuchmessag"+path, "", eveS), 403, 40301)
	}
	for _, path := range []string{"/read", "/group/read", "/group/unread"} {
		assertError(t, hs.api(http.MethodPost, "/api/v1/messages/"+a+path, "", eveS), 403, 40301)
	}
	before := unread(t, hs, admin, "alerts") // "made" (their own first message) and the group
	if rec := hs.api(http.MethodPost, "/api/v1/messages/"+a+"/group/read", "", annS); rec.Code != 204 {
		t.Fatalf("ann: %d %s", rec.Code, rec.Body)
	}
	if n := unread(t, hs, annS, "alerts"); n != 0 {
		t.Fatalf("ann's unread %v", n)
	}
	if n := unread(t, hs, admin, "alerts"); n != before || n != 2 {
		t.Fatalf("the admin's unread %v, was %v: ann's reading changed it", n, before)
	}
}

// The stream's message events carry each repeat's group as it is then;
// marking the group read or unread is one read event naming it.
func TestAGroupOnTheStream(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	srv := hs.serve()
	hs.publish("alerts", "made", nil)
	ev := hs.openEvents(srv, admin)
	ev.expect(eventHello, "")
	var ids []string
	for i := range 5 {
		ids = append(ids, hs.alert("alerts", fmt.Sprintf("File /etc/f%d modified", i), nil))
		r := ev.next()
		m := decode(t, []byte(r.data))
		g, _ := m["group"].(map[string]any)
		if r.event != eventMessage || m["id"] != ids[i] || g == nil || g["count"] != float64(i+1) {
			t.Fatalf("event %d: %s %s", i, r.event, r.data)
		}
	}
	group := hs.groupOf(ids[0])
	if rec := hs.api(http.MethodPost, "/api/v1/messages/"+ids[2]+"/group/read", "", admin); rec.Code != 204 {
		t.Fatalf("group read: %d %s", rec.Code, rec.Body)
	}
	ev.expect(eventRead, `{"read":true,"group":`+strconv.FormatInt(group, 10)+`}`)
	if rec := hs.api(http.MethodPost, "/api/v1/messages/"+ids[2]+"/group/unread", "", admin); rec.Code != 204 {
		t.Fatalf("group unread: %d", rec.Code)
	}
	ev.expect(eventRead, `{"read":false,"group":`+strconv.FormatInt(group, 10)+`}`)
}
