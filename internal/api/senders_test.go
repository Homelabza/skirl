// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// SEC3, A3: a topic's senders are the templates that post to it, shown to
// people signed in who may send to it, so a sender's Help page can open
// their setup and the Send tab can say what to repeat after an upgrade.

// A Wazuh alert as the integration posts it (a test alert: Everything else).
const wazuhAlert = `{"rule":{"level":8,"description":"New user added to the system.","id":"5902","groups":["syslog","adduser"]},"agent":{"id":"000","name":"wazuh"},"id":"1764.1","full_log":"useradd[1]: new user: name=skirl-test"}`

type topicWithSenders struct {
	Name    string       `json:"name"`
	Senders []senderJSON `json:"senders"`
}

func (hs *harness) topicSenders(header map[string]string) map[string][]senderJSON {
	hs.t.Helper()
	rec := hs.api(http.MethodGet, "/api/v1/topics", "", header)
	if rec.Code != 200 {
		hs.t.Fatalf("topics: %d %s", rec.Code, rec.Body)
	}
	var list []topicWithSenders
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		hs.t.Fatal(err)
	}
	out := map[string][]senderJSON{}
	for _, t := range list {
		out[t.Name] = t.Senders
	}
	return out
}

func TestTopicSendersAreTheTemplatesThatPostToIt(t *testing.T) {
	now := testNow
	hs := newHarness(t, withNow(func() time.Time { return now }))
	admin := hs.adminSession()
	for _, name := range []string{"wazuh", "code", "plain"} {
		if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"`+name+`"}`, admin); rec.Code != 201 {
			t.Fatalf("topic %s: %d %s", name, rec.Code, rec.Body)
		}
	}
	post := func(target, body, agent string) {
		t.Helper()
		h := map[string]string{"Content-Type": "application/json"}
		if agent != "" {
			h["User-Agent"] = agent
		}
		if rec := hs.do(http.MethodPost, target, body, h); rec.Code != 200 {
			t.Fatalf("%s: %d %s", target, rec.Code, rec.Body)
		}
	}
	// Wazuh's integration from before revision 5 says none.
	post("/wazuh?template=wazuh", wazuhAlert, "wazuh-custom-skirl")
	post("/code?template=forgejo", `{"ref":"refs/heads/main","commits":[],"repository":{"full_name":"a/b"}}`, "")
	post("/plain", "no template", "curl/8.5.0")
	got := hs.topicSenders(admin)
	if w := got["wazuh"]; len(w) != 1 || w[0].Template != "wazuh" || w[0].FilesRevision != 0 || w[0].FirstAt != now.Unix() || w[0].LastAt != now.Unix() {
		t.Fatalf("wazuh: %+v", w)
	}
	if c := got["code"]; len(c) != 1 || c[0].Template != "gitea" {
		t.Fatalf("forgejo is gitea's other name: %+v", c)
	}
	if p := got["plain"]; p != nil {
		t.Fatalf("a publish without a template is no sender: %+v", p)
	}

	// The files installed from 1.0.0-test.13 name that build: they are revision 5, written at once.
	now = now.Add(time.Minute)
	post("/wazuh?template=wazuh", wazuhAlert, "wazuh-custom-skirl/1.0.0-test.13")
	if w := hs.topicSenders(admin)["wazuh"]; w[0].FilesRevision != 5 || w[0].LastAt != now.Unix() || w[0].FirstAt != testNow.Unix() {
		t.Fatalf("files: %+v", w)
	}
	// Then at most every five minutes; a sender that says nothing keeps what was known.
	now = now.Add(time.Minute)
	post("/wazuh?template=wazuh", wazuhAlert, "wazuh-custom-skirl")
	if w := hs.topicSenders(admin)["wazuh"]; w[0].LastAt != testNow.Add(time.Minute).Unix() || w[0].FilesRevision != 5 {
		t.Fatalf("written again within five minutes: %+v", w)
	}
	now = now.Add(senderNoteEvery * time.Second)
	post("/wazuh?template=wazuh&events=signin", wazuhAlert, "wazuh-custom-skirl")
	if w := hs.topicSenders(admin)["wazuh"]; w[0].LastAt != now.Unix() || w[0].FilesRevision != 5 {
		t.Fatalf("an alert its events drop still counts, and keeps the files: %+v", w)
	}
	// Files that say their revision; a new one is written at once.
	now = now.Add(time.Minute)
	post("/wazuh?template=wazuh", wazuhAlert, "wazuh-custom-skirl/6")
	if w := hs.topicSenders(admin)["wazuh"]; w[0].FilesRevision != 6 || w[0].LastAt != now.Unix() {
		t.Fatalf("revision 6: %+v", w)
	}
}

// RC1 review, 9: the files have a revision of their own. The files
// installed from 1.0.0-test.13 name that build in its place, and are
// revision 5; those from before name nothing; nothing else names a revision.
func TestTopicSendersFilesAreOnlyARevisionFromSkirlsOwnIntegration(t *testing.T) {
	for _, c := range []struct{ template, agent, want string }{
		{"wazuh", "wazuh-custom-skirl/5", "5"},
		{"wazuh", "wazuh-custom-skirl/12", "12"},
		{"wazuh", "wazuh-custom-skirl/9999", "9999"},
		{"wazuh", "wazuh-custom-skirl/1.0.0-test.13", "5"},
		// No files ever sent these: no revision.
		{"wazuh", "wazuh-custom-skirl/1.0.0-test.12", ""},
		{"wazuh", "wazuh-custom-skirl/1.0.0-rc.1", ""},
		{"wazuh", "wazuh-custom-skirl/1.0.0", ""},
		{"wazuh", "wazuh-custom-skirl/0", ""},
		{"wazuh", "wazuh-custom-skirl/05", ""},
		{"wazuh", "wazuh-custom-skirl/-5", ""},
		{"wazuh", "wazuh-custom-skirl/+5", ""},
		{"wazuh", "wazuh-custom-skirl/10000", ""},
		{"wazuh", "wazuh-custom-skirl/99999999999999999999", ""},
		{"wazuh", "wazuh-custom-skirl/5 extra", ""},
		{"wazuh", "wazuh-custom-skirl/5\n", ""},
		{"wazuh", "wazuh-custom-skirl/1.0.0-test.13 extra", ""},
		{"wazuh", "wazuh-custom-skirl/<script>", ""},
		{"wazuh", "wazuh-custom-skirl/5\x1b[2J", ""},
		{"wazuh", "wazuh-custom-skirl/\u0665", ""}, // an Arabic-Indic 5
		{"wazuh", "wazuh-custom-skirl", ""},
		{"wazuh", "wazuh-custom-skirl/", ""},
		{"wazuh", "Wazuh-Custom-Skirl/5", ""},
		{"wazuh", "curl/8.5.0", ""},
		{"wazuh", "", ""},
		{"grafana", "wazuh-custom-skirl/5", ""},
		{"grafana", "wazuh-custom-skirl/1.0.0-test.13", ""},
		{"generic", "Grafana/12.0", ""},
	} {
		if got := filesOf(c.template, c.agent); got != c.want {
			t.Errorf("%s with %q: %q, want %q", c.template, c.agent, got, c.want)
		}
	}
}

// What a topic's sender was stored with before the revisions is answered as
// its revision, so the Send tab never sees a build's name, and nothing on the
// server needs the files reinstalled to say it.
func TestTopicSendersStoredBeforeTheRevisionsAreAnsweredAsOne(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	ctx := context.Background()
	for i, stored := range []string{"1.0.0-test.13", "", "5", "1.0.0-rc.2", "<b>"} {
		name := fmt.Sprintf("wazuh%d", i)
		if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"`+name+`"}`, admin); rec.Code != 201 {
			t.Fatal(rec.Body)
		}
		topic, err := hs.store.TopicByName(ctx, hs.ws, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := hs.store.NoteSender(ctx, topic.ID, "wazuh", stored, testNow.Unix()); err != nil {
			t.Fatal(err)
		}
		want := map[string]int{"1.0.0-test.13": 5, "5": 5}[stored]
		got := hs.topicSenders(admin)[name]
		if len(got) != 1 || got[0].FilesRevision != want {
			t.Errorf("stored %q: %+v, want revision %d", stored, got, want)
		}
		rec := hs.api(http.MethodGet, "/api/v1/topics/"+name, "", admin)
		if strings.Contains(rec.Body.String(), "test.") || strings.Contains(rec.Body.String(), `"files"`) {
			t.Errorf("stored %q: answered %s", stored, rec.Body)
		}
	}
}

// The files' own revision and the data the Send tab reads agree with what
// is parsed here: the files in the tree are read as their REVISION, and the
// files that named 1.0.0-test.13 as reports_from, the first revision to say.
func TestTopicSendersRevisionsMatchTheFilesAndTheirData(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "deploy", "wazuh", "custom-skirl.py"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^REVISION = (\d+)$`).FindSubmatch(script)
	if m == nil {
		t.Fatal("custom-skirl.py has no REVISION line")
	}
	if !bytes.Contains(script, []byte(`"User-Agent": "wazuh-%s/%d" % (NAME, REVISION)`)) {
		t.Fatal("custom-skirl.py no longer sends wazuh-custom-skirl/<REVISION>: change filesOf with it")
	}
	if got := filesOf("wazuh", "wazuh-custom-skirl/"+string(m[1])); got != string(m[1]) {
		t.Fatalf("the files in the tree send revision %s, read as %q", m[1], got)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "topic", "upgrades", "wazuh.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		ReportsFrom int `json:"reports_from"`
		Revisions   []struct {
			Revision int `json:"revision"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Revisions) == 0 || strconv.Itoa(data.Revisions[0].Revision) != string(m[1]) {
		t.Fatalf("wazuh.json's newest revision is not the files' %s: %+v", m[1], data.Revisions)
	}
	for named, rev := range filesAgents["wazuh"].named {
		if rev != data.ReportsFrom {
			t.Errorf("%s: read as revision %d, but the first to say is %d (reports_from)", named, rev, data.ReportsFrom)
		}
	}
}

func TestTopicSendersAreShownOnlyToThoseWhoMaySendThere(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"wazuh"}`, admin); rec.Code != 201 {
		t.Fatal(rec.Body)
	}
	if rec := hs.do(http.MethodPost, "/wazuh?template=wazuh", wazuhAlert, map[string]string{"Content-Type": "application/json"}); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	ctx := context.Background()
	topic, err := hs.store.TopicByName(ctx, hs.ws, "wazuh")
	if err != nil {
		t.Fatal(err)
	}
	reader, _ := hs.member("reader", auth.NewUser{})
	sender, senderToken := hs.member("sender", auth.NewUser{})
	if err := hs.store.SetGrant(ctx, topic.ID, reader.ID, store.Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	if err := hs.store.SetGrant(ctx, topic.ID, sender.ID, store.Grant{CanPublish: true}); err != nil {
		t.Fatal(err)
	}
	if got := hs.topicSenders(hs.session("sender"))["wazuh"]; len(got) != 1 {
		t.Fatalf("one who may send sees the sender: %+v", got)
	}
	if got := hs.topicSenders(hs.session("reader"))["wazuh"]; got != nil {
		t.Fatalf("one who may only read sees no sender: %+v", got)
	}
	if got := hs.topicSenders(map[string]string{"Authorization": "Bearer " + senderToken})["wazuh"]; got != nil {
		t.Fatalf("a token sees no sender: %+v", got)
	}
	rec := hs.api(http.MethodGet, "/api/v1/topics/wazuh", "", hs.session("sender"))
	var one topicWithSenders
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil || len(one.Senders) != 1 || one.Senders[0].Template != "wazuh" {
		t.Fatalf("one topic: %v %s", err, rec.Body)
	}
	rec = hs.api(http.MethodGet, "/api/v1/topics/wazuh", "", map[string]string{"Authorization": "Bearer " + senderToken})
	one = topicWithSenders{}
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil || one.Senders != nil {
		t.Fatalf("one topic, by token: %v %s", err, rec.Body)
	}
	// A topic deleted takes its senders with it.
	if rec := hs.api(http.MethodDelete, "/api/v1/topics/wazuh", "", admin); rec.Code != 200 && rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	left, err := hs.store.TopicSenders(ctx, []int64{topic.ID})
	if err != nil || len(left[topic.ID]) != 0 {
		t.Fatalf("after delete: %v %+v", err, left)
	}
}

// A stranger on a topic anyone may send to is a sender too, but cannot say
// what its files are: the Send tab's advice after an upgrade is not theirs
// to steer.
func TestTopicSendersFilesNeedCredentials(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	if rec := hs.api(http.MethodPost, "/api/v1/topics", `{"name":"open"}`, admin); rec.Code != 201 {
		t.Fatal(rec.Body)
	}
	hs.setVisibility("open", "public")
	h := map[string]string{"Authorization": "", "Content-Type": "application/json", "User-Agent": "wazuh-custom-skirl/5"}
	if rec := hs.do(http.MethodPost, "/open?template=wazuh", wazuhAlert, h); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := hs.topicSenders(admin)["open"]; len(got) != 1 || got[0].Template != "wazuh" || got[0].FilesRevision != 0 {
		t.Fatalf("anonymous: %+v", got)
	}
}

// What is remembered of the writes stays bounded, however many topics and
// templates a sender names.
func TestTopicSenderNotesAreBounded(t *testing.T) {
	var n senderNotes
	for i := range senderNoteMax * 3 {
		if !n.due(topicSenderKey{int64(i), "wazuh"}, "", 1000) {
			t.Fatalf("key %d: a first write is always due", i)
		}
		if len(n.seen) > senderNoteMax {
			t.Fatalf("%d remembered", len(n.seen))
		}
	}
	if n.due(topicSenderKey{int64(senderNoteMax*3 - 1), "wazuh"}, "", 1001) {
		t.Fatal("written again within five minutes")
	}
	if !n.due(topicSenderKey{int64(senderNoteMax*3 - 1), "wazuh"}, "5", 1001) {
		t.Fatal("new files are written at once")
	}
}
