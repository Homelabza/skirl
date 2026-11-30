// SPDX-License-Identifier: AGPL-3.0-only

package api

// SEC2, AUTHZ1 and AUTHZ2: the ways round "a sequence belongs to its
// sender" and "scheduled text is for readers" that were tried, each kept as
// a test (sequence_owner.go, native_scheduled.go). The world is the
// matrix's (authz_matrix_test.go): seq-<topic> and the scheduled messages
// were sent with the admin's token; gina's tok-publish may only send to
// granted; nora is a member with no grant.

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// seqOf is the sequence a publish or an event answer names.
func seqOf(t *testing.T, body []byte) string {
	t.Helper()
	m := decode(t, body)
	s, _ := m["sequence_id"].(string)
	if s == "" {
		s, _ = m["id"].(string) // a message of its own sequence
	}
	return s
}

// unchanged fails unless topic's seq-<topic> still holds only the admin's
// "hello <topic>", with no later version.
func (w *azWorld) unchanged(t *testing.T, topic string) {
	t.Helper()
	rec := w.hs.api(http.MethodGet, "/api/v1/messages/"+w.msg[topic], "", w.cookie("admin"))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"hello `+topic+`"`) || !strings.Contains(rec.Body.String(), `"updates":0`) {
		t.Fatalf("the admin's message on %s changed: %d %s", topic, rec.Code, rec.Body)
	}
	poll := w.hs.do(http.MethodGet, "/"+topic+"/json?poll=1", "", nil).Body.String()
	for _, m := range lines(t, poll) {
		if m["sequence_id"] == "seq-"+topic && m["id"] != w.msg[topic] {
			t.Fatalf("a row under the admin's sequence on %s that the admin did not send: %v", topic, m)
		}
	}
}

// Every way a sequence id reaches a publish: the path, the three headers,
// the query, JSON and a template's sequence_id part.
func TestSequenceOwnerEveryWayToNameIt(t *testing.T) {
	w := newAZWorld(t)
	if rec := w.hs.api(http.MethodPut, "/api/v1/admin/templates/takeover", `{"message":"all fine","sequence_id":"seq-granted"}`, w.cookie("admin")); rec.Code/100 != 2 {
		t.Fatalf("template: %d %s", rec.Code, rec.Body)
	}
	pub := azBearer(w.secrets["tok-publish"])
	with := func(k, v string) map[string]string {
		return map[string]string{"Authorization": pub["Authorization"], k: v}
	}
	for name, rec := range map[string]func() []byte{
		"path":     func() []byte { return w.hs.do(http.MethodPost, "/granted/seq-granted", "x", pub).Body.Bytes() },
		"put path": func() []byte { return w.hs.do(http.MethodPut, "/GRANTED/seq-granted", "x", pub).Body.Bytes() },
		"X-Sequence": func() []byte {
			return w.hs.do(http.MethodPost, "/granted", "x", with("X-Sequence-ID", "seq-granted")).Body.Bytes()
		},
		"Sequence-ID": func() []byte {
			return w.hs.do(http.MethodPost, "/granted", "x", with("Sequence-ID", "seq-granted")).Body.Bytes()
		},
		"SID": func() []byte {
			return w.hs.do(http.MethodPost, "/granted", "x", with("SID", "seq-granted")).Body.Bytes()
		},
		"query": func() []byte {
			return w.hs.do(http.MethodGet, "/granted/publish?message=x&sid=seq-granted", "", pub).Body.Bytes()
		},
		"json": func() []byte {
			return w.hs.do(http.MethodPost, "/", `{"topic":"granted","message":"x","sequence_id":"seq-granted"}`, pub).Body.Bytes()
		},
		"template": func() []byte {
			return w.hs.do(http.MethodPost, "/granted?template=takeover", `{"a":1}`, pub).Body.Bytes()
		},
		"cache no": func() []byte {
			return w.hs.do(http.MethodPost, "/granted/seq-granted", "x", with("Cache", "no")).Body.Bytes()
		},
	} {
		body := rec()
		if s := seqOf(t, body); s == "seq-granted" || !strings.HasPrefix(s, "seq-granted-") {
			t.Errorf("%s: published under %q: %s", name, s, body)
		}
	}
	w.unchanged(t, "granted")
}

// A message sent without a sequence id is a sequence of its own (its id):
// another sender cannot delete or replace it by that id either.
func TestSequenceOwnerPlainMessageByID(t *testing.T) {
	w := newAZWorld(t)
	id := w.hs.publish("granted", "plain one", nil)["id"].(string)
	pub := azBearer(w.secrets["tok-publish"])
	for _, path := range []string{"/granted/" + id, "/granted/" + id + "/delete"} {
		method := http.MethodDelete
		if strings.HasSuffix(path, "/delete") {
			method = http.MethodGet
		}
		if s := seqOf(t, w.hs.do(method, path, "", pub).Body.Bytes()); s == id {
			t.Errorf("%s %s acted on the admin's message", method, path)
		}
	}
	if s := seqOf(t, w.hs.do(http.MethodPost, "/granted/"+id, "replaced", pub).Body.Bytes()); s == id {
		t.Error("an update by the message's id joined it")
	}
	if rec := w.hs.api(http.MethodGet, "/api/v1/messages/"+id, "", w.cookie("admin")); rec.Code != 200 || !strings.Contains(rec.Body.String(), "plain one") {
		t.Fatalf("the plain message: %d %s", rec.Code, rec.Body)
	}
	// Its sender still can.
	if s := seqOf(t, w.hs.do(http.MethodDelete, "/granted/"+id, "", nil).Body.Bytes()); s != id {
		t.Errorf("its own sender's delete went to %q", s)
	}
}

// An update replaces a version of the sequence still waiting for its time:
// not one of someone else's.
func TestSequenceOwnerScheduledIsNotReplaced(t *testing.T) {
	w := newAZWorld(t)
	w.hs.publish("granted", "the real plan", map[string]string{"SID": "plan", "In": "1h"})
	pub := azBearer(w.secrets["tok-publish"])
	w.hs.do(http.MethodPost, "/granted/plan", "a fake plan", map[string]string{"Authorization": pub["Authorization"], "In": "1h"})
	w.hs.do(http.MethodDelete, "/granted/plan", "", pub)
	got := w.hs.do(http.MethodGet, "/granted/json?poll=1&scheduled=1", "", nil).Body.String()
	if !strings.Contains(got, "the real plan") {
		t.Fatalf("another sender replaced or cancelled a scheduled message: %s", got)
	}
}

// Live subscribers never get another sender's message, clear or delete
// under the owner's id (an ntfy client would act on it).
func TestSequenceOwnerStreamsNeverCarryTheOwnersID(t *testing.T) {
	w := newAZWorld(t)
	srv := w.hs.serve()
	s := w.hs.openStream(srv, "/granted/json")
	if s.json()["event"] != "open" {
		t.Fatal("no open")
	}
	pub := azBearer(w.secrets["tok-publish"])
	w.hs.do(http.MethodPost, "/granted/seq-granted", "fake", pub)
	w.hs.do(http.MethodPost, "/granted/seq-granted", "fake, not kept", map[string]string{"Authorization": pub["Authorization"], "Cache": "no"})
	w.hs.do(http.MethodPut, "/granted/seq-granted/clear", "", pub)
	w.hs.do(http.MethodDelete, "/granted/seq-granted", "", pub)
	for i := 0; i < 4; i++ {
		if m := s.json(); m["sequence_id"] == "seq-granted" {
			t.Errorf("the stream got %v under the owner's id", m)
		}
	}
}

// Two senders using a new sequence id at the same moment: exactly one owns
// it; every other gets one of its own.
func TestSequenceOwnerConcurrentFirstUse(t *testing.T) {
	w := newAZWorld(t)
	const n = 8
	toks := make([]string, n) // pub is public: anyone may send
	for i := range toks {
		_, toks[i] = w.hs.member(fmt.Sprintf("racer%d", i), auth.NewUser{})
	}
	var wg sync.WaitGroup
	got := make([]string, n)
	start := make(chan struct{})
	for i := range toks {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			got[i] = seqOf(t, w.hs.do(http.MethodPost, "/pub/race", fmt.Sprint(i), azBearer(toks[i])).Body.Bytes())
		}(i)
	}
	close(start)
	wg.Wait()
	owners, seen := 0, map[string]bool{}
	for _, s := range got {
		if s == "race" {
			owners++
		}
		if seen[s] {
			t.Errorf("two senders share %q", s)
		}
		seen[s] = true
	}
	if owners != 1 {
		t.Fatalf("%d senders got the sequence itself: %v", owners, got)
	}
}

// A delete sent at the moment someone first sends under an id never takes
// their message: the first of the two owns the id, in one statement.
func TestSequenceOwnerDeleteRacingTheFirstMessage(t *testing.T) {
	w := newAZWorld(t)
	victim, attacker := azBearer(w.secrets["own:gina"]), azBearer(w.secrets["own:nora"])
	for i := 0; i < 40; i++ {
		sid := fmt.Sprintf("race-%d", i)
		var wg sync.WaitGroup
		var sent []byte
		wg.Add(2)
		go func() { defer wg.Done(); sent = w.hs.do(http.MethodPost, "/pub/"+sid, "alert", victim).Body.Bytes() }()
		go func() { defer wg.Done(); w.hs.do(http.MethodDelete, "/pub/"+sid, "", attacker) }()
		wg.Wait()
		m := decode(t, sent)
		if rec := w.hs.api(http.MethodGet, "/api/v1/messages/"+m["id"].(string), "", w.cookie("admin")); rec.Code != 200 {
			t.Fatalf("round %d: the alert under %v went: %d", i, m["sequence_id"], rec.Code)
		}
	}
}

// On a topic anyone may send to, what is sent without credentials is
// everyone's; what a token or person sends under the same id is theirs,
// so an anonymous delete cannot take it.
func TestSequenceOwnerAnonymousCannotTakeWhatOthersSent(t *testing.T) {
	w := newAZWorld(t)
	w.hs.publish("pub", "anonymous first", map[string]string{"Authorization": "", "SID": "squat"})
	nora := w.hs.publish("pub", "nora's alert", map[string]string{"Authorization": azBasic("nora")["Authorization"], "SID": "squat"})
	if s := nora["sequence_id"]; s == "squat" {
		t.Fatalf("nora's message joined the anonymous sequence")
	}
	for _, path := range []string{"/pub/squat", "/pub/" + nora["sequence_id"].(string)} {
		w.hs.do(http.MethodDelete, path, "", noAuth)
	}
	if rec := w.hs.api(http.MethodGet, "/api/v1/messages/"+nora["id"].(string), "", w.cookie("nora")); rec.Code != 200 {
		t.Fatalf("an anonymous delete took nora's message: %d", rec.Code)
	}
	// The anonymous one is everyone's: nora deletes it, as on ntfy.
	if s := seqOf(t, w.hs.do(http.MethodDelete, "/pub/squat", "", azBasic("nora")).Body.Bytes()); s != "squat" {
		t.Errorf("nora's delete of the anonymous sequence went to %q", s)
	}
}

// The topic's maker acts as themselves, not through a token; an admin's
// token limited to a topic is not the admin.
func TestSequenceOwnerManagersAreThemselves(t *testing.T) {
	w := newAZWorld(t)
	mgrTok := azBearer(w.secrets["own:mgr"]) // mgr's own unlimited token
	if s := seqOf(t, w.hs.do(http.MethodDelete, "/granted/seq-granted", "", mgrTok).Body.Bytes()); s == "seq-granted" {
		t.Error("the topic's maker acted on another's sequence with a token")
	}
	adminScoped := w.hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"scoped","topic":"granted","can_publish":true}`, w.cookie("admin"))
	if adminScoped.Code != 201 {
		t.Fatalf("admin's scoped token: %d %s", adminScoped.Code, adminScoped.Body)
	}
	tok := decode(t, adminScoped.Body.Bytes())["token"].(string)
	// mgr sent this one with a password: the admin's limited token is not the admin.
	sent := w.hs.publish("granted", "mgr's", map[string]string{"Authorization": azBasic("mgr")["Authorization"], "SID": "mgrs"})
	if sent["sequence_id"] != "mgrs" {
		t.Fatalf("mgr: %v", sent)
	}
	if s := seqOf(t, w.hs.do(http.MethodDelete, "/granted/mgrs", "", azBearer(tok)).Body.Bytes()); s == "mgrs" {
		t.Error("an admin's token limited to a topic acted as the admin")
	}
	if s := seqOf(t, w.hs.do(http.MethodDelete, "/granted/seq-granted", "", azBasic("mgr")).Body.Bytes()); s != "seq-granted" {
		t.Errorf("the topic's maker, with their password, got %q", s)
	}
}

// A rotated token is the same sender.
func TestSequenceOwnerRotatedTokenKeepsIt(t *testing.T) {
	w := newAZWorld(t)
	gina := w.cookie("gina")
	made := w.hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"script","topic":"granted","can_publish":true}`, gina)
	if made.Code != 201 {
		t.Fatalf("token: %d %s", made.Code, made.Body)
	}
	m := decode(t, made.Body.Bytes())
	w.hs.publish("granted", "v1", map[string]string{"Authorization": "Bearer " + m["token"].(string), "SID": "nightly"})
	rot := w.hs.api(http.MethodPost, fmt.Sprintf("/api/v1/tokens/%v/rotate", m["id"]), "", gina)
	if rot.Code != 201 {
		t.Fatalf("rotate: %d %s", rot.Code, rot.Body)
	}
	fresh := decode(t, rot.Body.Bytes())["token"].(string)
	if s := seqOf(t, w.hs.do(http.MethodPost, "/granted/nightly", "v2", azBearer(fresh)).Body.Bytes()); s != "nightly" {
		t.Errorf("after Rotate the token's update went to %q", s)
	}
}

// AUTHZ1: scheduled text by every other way a send-only caller could ask.
func TestScheduledTextOnlyForReaders(t *testing.T) {
	w := newAZWorld(t)
	pub := azBearer(w.secrets["tok-publish"])
	if rec := w.hs.do(http.MethodGet, "/granted/json?poll=1&scheduled=1", "", pub); rec.Code != 403 {
		t.Errorf("a send-only token polled scheduled messages: %d", rec.Code)
	}
	w.hs.setVisibility("priv", store.VisibilityPublicWrite)
	nora := w.cookie("nora")
	for _, path := range []string{"/api/v1/messages/" + w.sched["priv"], "/api/v1/messages/" + w.sched["priv"] + "/versions"} {
		if rec := w.hs.api(http.MethodGet, path, "", nora); rec.Code/100 == 2 {
			t.Errorf("a send-only member read %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	// What nora schedules herself she sees and may cancel; the admin's she
	// neither sees nor can cancel by its id.
	mine := w.hs.publish("priv", "nora's own later", map[string]string{"Authorization": azBasic("nora")["Authorization"], "In": "2h"})["id"].(string)
	list := w.hs.api(http.MethodGet, "/api/v1/topics/priv/scheduled", "", nora).Body.String()
	if !strings.Contains(list, "nora's own later") || strings.Contains(list, "later priv") || !strings.Contains(list, `"can_delete":true`) {
		t.Fatalf("nora's scheduled list: %s", list)
	}
	assertError(t, w.hs.api(http.MethodDelete, "/api/v1/topics/priv/scheduled/"+w.sched["priv"], "", nora), 404, 40490)
	if rec := w.hs.api(http.MethodDelete, "/api/v1/topics/priv/scheduled/"+mine, "", nora); rec.Code != 204 {
		t.Errorf("nora cancels her own: %d %s", rec.Code, rec.Body)
	}
	// A reader who may send sees everything, and may cancel only their own.
	gina := w.cookie("gina")
	list = w.hs.api(http.MethodGet, "/api/v1/topics/granted/scheduled", "", gina).Body.String()
	if !strings.Contains(list, "later granted") || !strings.Contains(list, `"can_delete":false`) {
		t.Fatalf("gina's scheduled list: %s", list)
	}
	assertError(t, w.hs.api(http.MethodDelete, "/api/v1/topics/granted/scheduled/"+w.sched["granted"], "", gina), 403, 40371)
	// Waiting for its time is not the same as gone: the admin's is still there.
	if !strings.Contains(w.hs.api(http.MethodGet, "/api/v1/topics/granted/scheduled", "", w.cookie("admin")).Body.String(), "later granted") {
		t.Fatal("the admin's scheduled message went")
	}
}
