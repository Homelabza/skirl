// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Update, clear and delete by sequence id (docs.ntfy.sh/publish/#updating-deleting-notifications;
// docs/specs/M6b.md, section 3).

// wantEvent checks an answer to a clear or a delete.
func wantEvent(t *testing.T, r response, event, sid string) map[string]any {
	t.Helper()
	m := r.json(t)
	if r.status != 200 || m["event"] != event || m["sequence_id"] != sid || m["message"] != nil {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if id, _ := m["id"].(string); len(id) != 12 || id == sid {
		t.Fatalf("event id %v", m["id"])
	}
	return m
}

func TestSequenceUpdate(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	first := publish(t, tp, "v1", map[string]string{"X-Sequence-ID": "job-1"})
	if first["sequence_id"] != "job-1" {
		t.Fatalf("first %v", first)
	}
	// The aliases of the header, and the path; the path wins.
	for _, c := range []struct {
		method, path string
		header       map[string]string
	}{
		{http.MethodPost, "/" + tp, map[string]string{"Sequence-ID": "job-1"}},
		{http.MethodPost, "/" + tp, map[string]string{"SID": "job-1"}},
		{http.MethodPost, "/" + tp + "/job-1", nil},
		{http.MethodPut, "/" + tp + "/job-1", nil},
		{http.MethodPost, "/" + tp + "/job-1", map[string]string{"X-Sequence-ID": "other"}},
	} {
		r := do(t, c.method, c.path, "next", c.header)
		if m := r.json(t); r.status != 200 || m["sequence_id"] != "job-1" || m["event"] != "message" || m["id"] == "job-1" {
			t.Fatalf("%s %s %v: %d %s", c.method, c.path, c.header, r.status, r.body)
		}
	}
	// JSON publishing names it too.
	if m := do(t, http.MethodPost, "/", `{"topic":"`+tp+`","message":"j","sequence_id":"job-1"}`, nil).json(t); m["sequence_id"] != "job-1" {
		t.Fatalf("JSON %v", m)
	}
	// ntfy keeps every version: a poll has all seven.
	if got := poll(t, tp, "poll=1"); len(got) != 7 {
		t.Fatalf("poll: %s", messages(got))
	}
	// Without one there is no sequence_id member.
	if m := publish(t, tp, "plain", nil); m["sequence_id"] != nil {
		t.Fatalf("plain %v", m)
	}
}

func TestSequenceClearAndDelete(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	publish(t, tp, "v1", map[string]string{"X-Sequence-ID": "s1"})
	s := subscribe(t, "/"+tp+"/sse")
	for _, c := range []struct{ method, path, sid, event string }{
		{http.MethodPut, "/s1/clear", "s1", "message_clear"},
		{http.MethodGet, "/s1/clear", "s1", "message_clear"},
		{http.MethodPut, "/s1/read", "s1", "message_clear"},
		{http.MethodGet, "/s1/read", "s1", "message_clear"},
		{http.MethodPut, "/never-used/clear", "never-used", "message_clear"},
		{http.MethodDelete, "/s1", "s1", "message_delete"},
		{http.MethodGet, "/s1/delete", "s1", "message_delete"},
		{http.MethodDelete, "/never-used", "never-used", "message_delete"},
	} {
		wantEvent(t, do(t, c.method, "/"+tp+c.path, "", nil), c.event, c.sid)
	}
	// SSE: open is named; a clear or a delete is not, as a message is not,
	// so a browser's onmessage sees it.
	var frames []string
	for len(frames) < 9 {
		l := s.next(5 * time.Second)
		switch {
		case strings.HasPrefix(l, "event: "):
			frames = append(frames, strings.TrimSpace(l))
		case strings.HasPrefix(l, "data: ") && !strings.Contains(l, `"event":"open"`):
			var m map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(l, "data: ")), &m); err != nil {
				t.Fatal(err)
			}
			frames = append(frames, "data "+m["event"].(string))
		}
	}
	if strings.Join(frames, ",") != "event: open"+strings.Repeat(",data message_clear", 5)+strings.Repeat(",data message_delete", 3) {
		t.Fatalf("SSE frames %v", frames)
	}
	// The events are stored: a poll replays them.
	got := poll(t, tp, "poll=1")
	var events []string
	for _, m := range got {
		events = append(events, m["event"].(string))
	}
	if n := strings.Count(strings.Join(events, ","), "message_clear"); n != 5 {
		t.Fatalf("poll: %v", events)
	}
	if n := strings.Count(strings.Join(events, ","), "message_delete"); n != 3 {
		t.Fatalf("poll: %v", events)
	}
	// Filters treat an event as a message with no priority, title or tags.
	n := 0
	for _, m := range poll(t, tp, "poll=1&priority=3") {
		if m["event"] != "message" {
			n++ // (the deleted message itself: ntfy keeps it, Skirl does not)
		}
	}
	if n != 8 {
		t.Fatalf("priority=3: %d events", n)
	}
	if got := poll(t, tp, "poll=1&priority=5"); len(got) != 0 {
		t.Fatalf("priority=5: %d", len(got))
	}
	// The raw stream shows each as an empty line.
	raw := subscribe(t, "/"+tp+"/raw")
	do(t, http.MethodPut, "/"+tp+"/s1/clear", "", nil)
	if l := raw.next(5 * time.Second); l != "\n" {
		t.Fatalf("raw %q", l)
	}
}

// ntfy keeps a deleted sequence's messages and leaves it to clients to drop
// them; Skirl removes them (docs/specs/M6b.md, section 3).
func TestSequenceDeleteRemoves(t *testing.T) {
	skirlDiffers(t, "a delete removes the sequence's messages; ntfy keeps them")
	t.Parallel()
	tp := topic(t)
	publish(t, tp, "keep", nil)
	publish(t, tp, "gone", map[string]string{"SID": "d"})
	do(t, http.MethodDelete, "/"+tp+"/d", "", nil)
	if got := messages(poll(t, tp, "poll=1")); strings.Contains(got, "gone") || !strings.Contains(got, "keep") {
		t.Fatalf("poll: %s", got)
	}
}

// since=<id of a deleted message> replays what came after it, the delete
// included, and nothing before it: ntfy keeps the deleted row, Skirl keeps
// where it was (the T4 round's review; it used to replay everything). ntfy
// counts from the message's second (time >= its time), so "before" goes a
// second earlier: in the same second ntfy would send it again.
func TestSinceADeletedMessage(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	before := int64(publish(t, tp, "before", nil)["time"].(float64))
	for time.Now().Unix() <= before {
		time.Sleep(20 * time.Millisecond)
	}
	id, _ := publish(t, tp, "gone", nil)["id"].(string)
	publish(t, tp, "between", nil)
	if r := do(t, http.MethodDelete, "/"+tp+"/"+id, "", nil); r.status != http.StatusOK {
		t.Fatalf("delete: %d %s", r.status, r.body)
	}
	var got []string
	for _, m := range poll(t, tp, "poll=1&since="+id) {
		ev, _ := m["event"].(string)
		msg, _ := m["message"].(string)
		got = append(got, ev+":"+msg)
	}
	if strings.Join(got, ",") != "message:between,message_delete:" {
		t.Fatalf("since the deleted message: %v", got)
	}
}

func TestSequenceScheduled(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	publish(t, tp, "plan A", map[string]string{"SID": "plan", "In": "1h"})
	publish(t, tp, "plan B", map[string]string{"SID": "plan", "In": "2h"})
	if got := messages(poll(t, tp, "poll=1&scheduled=1")); strings.Contains(got, "plan A") || !strings.Contains(got, "plan B") {
		t.Fatalf("an update replaces a scheduled version: %s", got)
	}
	do(t, http.MethodDelete, "/"+tp+"/plan", "", nil)
	if got := messages(poll(t, tp, "poll=1&scheduled=1")); strings.Contains(got, "plan") {
		t.Fatalf("a delete cancels it: %s", got)
	}
	// A clear leaves it.
	publish(t, tp, "clear me", map[string]string{"SID": "c", "In": "1h"})
	do(t, http.MethodPut, "/"+tp+"/c/clear", "", nil)
	if got := messages(poll(t, tp, "poll=1&scheduled=1")); !strings.Contains(got, "clear me") {
		t.Fatalf("a clear cancelled it: %s", got)
	}
}

func TestSequenceBadRequests(t *testing.T) {
	t.Parallel()
	tp := topic(t)
	for _, c := range []struct{ method, path string }{
		{http.MethodDelete, "/" + tp + "/bad%20id"},
		{http.MethodPut, "/" + tp + "/" + strings.Repeat("a", 65) + "/clear"},
		{http.MethodGet, "/" + tp + "/bad%21/delete"},
		{http.MethodPost, "/" + tp + "/s/clear"},
		{http.MethodDelete, "/" + tp + "/s/clear"},
	} {
		r := do(t, c.method, c.path, "", nil)
		if r.status != 404 {
			t.Errorf("%s %s: %d %s", c.method, c.path, r.status, r.body)
		}
	}
	wantError(t, do(t, http.MethodPost, "/"+tp, "x", map[string]string{"X-Sequence-ID": "bad id"}), 400, 40049)
}

func TestSequenceNeedsPublishRights(t *testing.T) {
	needAuth(t)
	t.Parallel()
	publish(t, topicMemberRO, "x", map[string]string{"SID": "ro"})
	member := basic(fx.memberUser, fx.memberPassword)
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/" + topicMemberRO + "/ro"},
		{http.MethodPut, "/" + topicMemberRO + "/ro/clear"},
		{http.MethodGet, "/" + topicMemberRO + "/ro/read"},
		{http.MethodDelete, "/" + topicMemberRO + "/ro"},
		{http.MethodGet, "/" + topicMemberRO + "/ro/delete"},
	} {
		wantError(t, do(t, c.method, c.path, "x", member), 403, 40301)
	}
	wantEvent(t, do(t, http.MethodPut, "/"+topicMemberWO+"/wo/clear", "", member), "message_clear", "wo")
}

// A sequence's own sender, the person a token belongs to and an admin may
// update, clear and delete it, as in ntfy (Skirl: SEC2, AUTHZ2).
func TestAuthSequenceSameSender(t *testing.T) {
	needAuth(t)
	t.Parallel()
	sid := "own-" + topic(t)
	member := bearer(fx.memberToken)
	if m := do(t, http.MethodPost, "/"+topicMemberRW, "v1", map[string]string{"Authorization": member["Authorization"], "SID": sid}).json(t); m["sequence_id"] != sid {
		t.Fatalf("first: %v", m)
	}
	if r := do(t, http.MethodPost, "/"+topicMemberRW+"/"+sid, "v2", member); r.json(t)["sequence_id"] != sid {
		t.Fatalf("update by the same token: %d %s", r.status, r.body)
	}
	wantEvent(t, do(t, http.MethodPut, "/"+topicMemberRW+"/"+sid+"/clear", "", basic(fx.memberUser, fx.memberPassword)), "message_clear", sid)
	wantEvent(t, do(t, http.MethodDelete, "/"+topicMemberRW+"/"+sid, "", bearer(fx.adminToken)), "message_delete", sid)
}

// On a topic anyone may send to, what is sent without credentials is
// everyone's, as in ntfy: another anonymous sender updates it, and anyone
// who may send clears and deletes it.
func TestAuthSequenceAnonymousIsEveryones(t *testing.T) {
	needAuth(t)
	t.Parallel()
	sid := "anon-" + topic(t)
	if m := do(t, http.MethodPost, "/"+topicPublic, "v1", map[string]string{"Authorization": "", "SID": sid}).json(t); m["sequence_id"] != sid {
		t.Fatalf("first: %v", m)
	}
	if m := do(t, http.MethodPost, "/"+topicPublic+"/"+sid, "v2", anon).json(t); m["sequence_id"] != sid {
		t.Fatalf("anonymous update: %v", m)
	}
	wantEvent(t, do(t, http.MethodPut, "/"+topicPublic+"/"+sid+"/clear", "", bearer(fx.memberToken)), "message_clear", sid)
	wantEvent(t, do(t, http.MethodGet, "/"+topicPublic+"/"+sid+"/delete", "", anon), "message_delete", sid)
}

// Skirl: a sequence belongs to the sender of its first message: the
// person (with a password, signed in, or with a token of theirs that may
// read and send on every topic they may: SEC3 B2), or a token limited to
// a topic or to one right. Another sender who may send gets a sequence of
// its own for each of update, clear and delete, named in the answer, and
// the first sender's messages stay as they were. ntfy lets anyone who may
// send do all three.
func TestAuthSequenceBelongsToSender(t *testing.T) {
	skirlDiffers(t, "another sender's update, clear or delete under a sequence id goes to a sequence of its own; a person and their full-rights tokens are one sender")
	needAuth(t)
	t.Parallel()
	sid := "admins-" + topic(t)
	tp := topicMemberRW // the member may read and send
	first := publish(t, tp, "crash", map[string]string{"SID": sid, "Priority": "5"})
	member := bearer(fx.memberToken)
	up := do(t, http.MethodPost, "/"+tp+"/"+sid, "all fine", member).json(t)
	own, _ := up["sequence_id"].(string)
	if up["event"] != "message" || own == "" || own == sid || !strings.HasPrefix(own, "admins-") || len(own) > 64 {
		t.Fatalf("another token's update: %v", up)
	}
	// Its own sequence, the same every time: its next update, clear and
	// delete go there.
	if again := do(t, http.MethodPut, "/"+tp+"/"+sid, "still fine", member).json(t); again["sequence_id"] != own {
		t.Fatalf("second update: %v, want sequence %s", again, own)
	}
	wantEvent(t, do(t, http.MethodPut, "/"+tp+"/"+sid+"/clear", "", member), "message_clear", own)
	wantEvent(t, do(t, http.MethodGet, "/"+tp+"/"+sid+"/delete", "", member), "message_delete", own)
	// The member with a password is the same sender as its full-rights
	// token (SEC3 B2): its delete under the admin's id goes to that same
	// sequence of the member's own.
	if ev := do(t, http.MethodDelete, "/"+tp+"/"+sid, "", basic(fx.memberUser, fx.memberPassword)).json(t); ev["event"] != "message_delete" || ev["sequence_id"] != own {
		t.Fatalf("the person's delete: %v, want sequence %s", ev, own)
	}
	// The admin's message is there, as sent, and nothing else came under
	// its sequence.
	var kept bool
	for _, m := range poll(t, tp, "poll=1") {
		if m["id"] == first["id"] {
			kept = m["message"] == "crash" && m["sequence_id"] == sid
		} else if m["sequence_id"] == sid {
			t.Errorf("a row under the admin's sequence that the admin did not send: %v", m)
		}
	}
	if !kept {
		t.Fatalf("the admin's message went or changed")
	}
	// The member may act on what it sent under its own id; the admin on
	// anything.
	wantEvent(t, do(t, http.MethodDelete, "/"+tp+"/"+own, "", member), "message_delete", own)
	wantEvent(t, do(t, http.MethodDelete, "/"+tp+"/"+sid, "", nil), "message_delete", sid)

	// A token limited to one topic is a sender of its own, even its
	// person's: the admin's send-only token updating what the admin sent
	// gets a sequence of its own (Skirl only: ntfy has no such tokens).
	if fx.scopedToken != "" {
		psid := "scoped-" + topic(t)
		publish(t, topicPrivate, "by the admin", map[string]string{"SID": psid})
		if m := do(t, http.MethodPost, "/"+topicPrivate+"/"+psid, "by the scoped token", bearer(fx.scopedToken)).json(t); m["sequence_id"] == psid {
			t.Fatalf("a token limited to one topic replaced its person's message: %v", m)
		}
	}

	// What a token sends under an id first used without credentials (on a
	// topic anyone may send to) is its own too, so an anonymous delete
	// cannot take it.
	anonSID := "anon-" + topic(t)
	do(t, http.MethodPost, "/"+topicPublic, "anonymous", map[string]string{"Authorization": "", "SID": anonSID})
	mine := do(t, http.MethodPost, "/"+topicPublic+"/"+anonSID, "the member's", member).json(t)
	if mine["sequence_id"] == anonSID {
		t.Fatalf("a token's message joined an anonymous sequence: %v", mine)
	}
	wantEvent(t, do(t, http.MethodDelete, "/"+topicPublic+"/"+anonSID, "", anon), "message_delete", anonSID)
	var still bool
	for _, m := range poll(t, topicPublic, "poll=1") {
		still = still || m["id"] == mine["id"]
	}
	if !still {
		t.Fatal("an anonymous delete took the member's message")
	}
}
