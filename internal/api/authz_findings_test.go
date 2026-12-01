// SPDX-License-Identifier: AGPL-3.0-only

package api

// SEC1's AUTHZ findings: AUTHZ1 and AUTHZ2, fixed in SEC2
// (sequence_owner.go, native_scheduled.go), AUTHZ3 and AUTHZ5-AUTHZ8, fixed
// in SEC3, and the helpers the AUTHZ tests share. Each test asserts the
// secure behaviour. How each SEC3 fix was tried round: authz_lows_test.go.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

func azBasic(user string) map[string]string { return basicAuth(user, user+"-password") }

func azBearer(tok string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + tok}
}

// AUTHZ1 (attackers 2, 3): GET /api/v1/topics/{name}/scheduled needs only
// the right to publish, and takes tokens, so a sender who may not read the
// topic reads the text of every message waiting there, written by anyone:
// gina's publish-only token limited to "granted", and a member with no grant
// on a topic open to "Anyone can send" (whose readers are only the people
// listed). Passing: the scheduled list is refused to whoever cannot read.
func TestSEC1_AUTHZ1_SendOnlyReadsScheduledMessages(t *testing.T) {
	w := newAZWorld(t)
	rec := w.hs.api(http.MethodGet, "/api/v1/topics/granted/scheduled", "", azBearer(w.secrets["tok-publish"]))
	if rec.Code == 200 && strings.Contains(rec.Body.String(), "later granted") {
		t.Errorf("a publish-only token read a scheduled message's text: %d %s", rec.Code, rec.Body)
	}
	w.hs.setVisibility("priv", store.VisibilityPublicWrite)
	if rec := w.hs.do(http.MethodGet, "/priv/json?poll=1", "", azBasic("nora")); rec.Code != 403 {
		t.Fatalf("nora should not read priv: %d", rec.Code)
	}
	rec = w.hs.api(http.MethodGet, "/api/v1/topics/priv/scheduled", "", w.cookie("nora"))
	if rec.Code == 200 && strings.Contains(rec.Body.String(), "later priv") {
		t.Errorf("a member who may only send (\"Anyone can send\") read a scheduled message's text: %d %s", rec.Code, rec.Body)
	}
}

// AUTHZ2 (attackers 1, 2): clearing and deleting by sequence id need only
// the right to publish. Skirl's delete removes the messages for everyone
// (sequence.go), so a sender who cannot read the topic destroys messages it
// never saw: gina's publish-only token deletes the admin's message on
// "granted", and anyone on the internet does the same on a topic open to
// "Anyone can send". Sequence ids are often guessable names (X-Sequence-ID).
// Passing: a caller who may not read the topic cannot clear or delete in it.
func TestSEC1_AUTHZ2_WriteOnlyDeletesMessages(t *testing.T) {
	w := newAZWorld(t)
	stillThere := func(topic string) bool {
		return w.hs.api(http.MethodGet, "/api/v1/messages/"+w.msg[topic], "", w.cookie("admin")).Code == 200
	}
	rec := w.hs.do(http.MethodDelete, "/granted/seq-granted", "", azBearer(w.secrets["tok-publish"]))
	if !stillThere("granted") {
		t.Errorf("a publish-only token deleted another sender's message (DELETE /granted/seq-granted: %d)", rec.Code)
	}
	w.hs.setVisibility("priv", store.VisibilityPublicWrite)
	rec = w.hs.do(http.MethodGet, "/priv/seq-priv/delete", "", noAuth)
	if !stillThere("priv") {
		t.Errorf("an anonymous sender deleted the admin's message on an \"Anyone can send\" topic (GET /priv/seq-priv/delete: %d)", rec.Code)
	}
	// The built-in templates name sequences after what anyone can see: the
	// docker template's crash alert is docker-<sha256("host/container")[:20]>
	// (internal/tmpl/builtin/docker.yml), host and container in its title.
	sum := sha256.Sum256([]byte("pve01/nextcloud"))
	sid := "docker-" + hex.EncodeToString(sum[:])[:20]
	m := w.hs.publish("granted", "nextcloud crashed · pve01", map[string]string{"X-Sequence-ID": sid, "X-Priority": "4"})
	w.msg["crash"] = m["id"].(string)
	rec = w.hs.do(http.MethodDelete, "/granted/"+sid, "", azBearer(w.secrets["tok-publish"]))
	if !stillThere("crash") {
		t.Errorf("a publish-only token worked out a crash alert's sequence id and deleted it for everyone (%d)", rec.Code)
	}
}

// AUTHZ3 (attacker 2): GET /v1/account answered any token, however
// narrow, with its owner's role and every token they hold (label, last
// use, expiry): a leaked publish-only token told its finder whether its
// owner is an admin and what else they run. Fixed in SEC3
// (ntfy_account.go): a token narrowed to a topic or to one right learns
// its owner's user name (Home Assistant compares it) and itself, never a
// role or another token, however it is sent; full rights keep ntfy's
// answer. Passing: no narrow token sees another token or a role.
func TestSEC1_AUTHZ3_NarrowTokenReadsOwnersAccount(t *testing.T) {
	w := newAZWorld(t)
	ctx := context.Background()
	a := w.hs.h.auth
	if _, _, err := a.CreateToken(ctx, auth.NewToken{UserID: w.users["gina"].ID,
		Name: "nightly-db-backup on 10.0.0.5", Read: true, Publish: true}); err != nil {
		t.Fatal(err)
	}
	readAll, _, err := a.CreateToken(ctx, auth.NewToken{UserID: w.users["gina"].ID, Name: "reads every topic", Read: true})
	if err != nil {
		t.Fatal(err)
	}
	adminNarrow, _, err := a.CreateToken(ctx, auth.NewToken{UserID: w.users["admin"].ID, Name: "admin send-only", Topic: "pub", Publish: true})
	if err != nil {
		t.Fatal(err)
	}
	q := "?auth=" + base64.RawURLEncoding.EncodeToString([]byte("Bearer "+w.secrets["tok-publish"]))
	for name, c := range map[string]struct {
		query string
		hdr   map[string]string
	}{
		"publish-only, one topic":    {"", azBearer(w.secrets["tok-publish"])},
		"read-only, one topic":       {"", azBearer(w.secrets["tok-read"])},
		"read-only, every topic":     {"", azBearer(readAll)},
		"as Basic, no user name":     {"", basicAuth("", w.secrets["tok-publish"])},
		"as ?auth=":                  {q, noAuth},
		"an admin's send-only token": {"", azBearer(adminNarrow)},
	} {
		rec := w.hs.do(http.MethodGet, "/v1/account"+c.query, "", c.hdr)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
		m := decode(t, rec.Body.Bytes())
		if strings.Contains(rec.Body.String(), "nightly-db-backup") || strings.Contains(rec.Body.String(), "target") {
			t.Errorf("%s: a narrow token listed its owner's other tokens: %s", name, rec.Body)
		}
		if _, ok := m["role"]; ok {
			t.Errorf("%s: a narrow token learned its owner's role: %v", name, m["role"])
		}
		if toks, _ := m["tokens"].([]any); len(toks) > 1 {
			t.Errorf("%s: %d tokens listed, want only itself", name, len(toks))
		}
		if _, ok := m["stats"].(map[string]any); !ok || m["username"] == "" || m["username"] == "*" {
			t.Errorf("%s: what aiontfy needs (username, stats) is missing: %s", name, rec.Body)
		}
	}
	// Full rights and a password keep ntfy's answer: the role and every token.
	for name, hdr := range map[string]map[string]string{"full-rights token": azBearer(w.secrets["tok-full"]), "password": azBasic("gina")} {
		m := decode(t, w.hs.do(http.MethodGet, "/v1/account", "", hdr).Body.Bytes())
		if toks, _ := m["tokens"].([]any); m["role"] != "user" || len(toks) < 4 {
			t.Errorf("%s: role %v, %d tokens; want ntfy's answer", name, m["role"], len(toks))
		}
	}
}

// AUTHZ5 (attacker 4): a topic's creator ran it for good (mayManage):
// after an admin took their access away they gave it straight back to
// themselves, and while they had none they still turned on "Listen for a
// real message" and read the bodies others sent. Fixed in SEC3: an admin
// removing the person who runs a topic takes it from them (migration 0032,
// store.Topic.RunBy), and capture is for managers who may read the topic.
// Passing: once an admin removed the creator, the creator can neither
// restore their access nor read what the topic receives.
func TestSEC1_AUTHZ5_CreatorCannotBeRemoved(t *testing.T) {
	w := newAZWorld(t)
	mgr := w.cookie("mgr")
	if rec := w.hs.api(http.MethodDelete, "/api/v1/topics/granted/access/mgr", "", w.cookie("admin")); rec.Code != 204 {
		t.Fatalf("admin removes mgr: %d %s", rec.Code, rec.Body)
	}
	if rec := w.hs.do(http.MethodGet, "/granted/json?poll=1", "", azBasic("mgr")); rec.Code != 403 {
		t.Fatalf("mgr reads after removal: %d", rec.Code)
	}
	if rec := w.hs.api(http.MethodPost, "/api/v1/topics/granted/capture", "", mgr); rec.Code == 200 {
		w.hs.publish("granted", `{"token":"made-up-secret-from-the-ci"}`, map[string]string{"Content-Type": "application/json"})
		if got := w.hs.api(http.MethodGet, "/api/v1/topics/granted/capture", "", mgr); strings.Contains(got.Body.String(), "made-up-secret-from-the-ci") {
			t.Errorf("with no access left, the creator still captured a webhook body sent to the topic: %s", got.Body)
		}
	}
	rec := w.hs.api(http.MethodPut, "/api/v1/topics/granted/access/mgr", `{"can_read":true,"can_publish":true}`, mgr)
	if rec.Code == 200 {
		if r := w.hs.do(http.MethodGet, "/granted/json?poll=1", "", azBasic("mgr")); r.Code == 200 && strings.Contains(r.Body.String(), "hello granted") {
			t.Errorf("the creator gave themselves back the access an admin removed, and reads the topic again")
		}
	}
}

// AUTHZ6 (attackers 3, 4): members may make topics by default, and
// whoever makes a topic runs it. A member who took a name before an
// admin's integration used it (the Docker companion's default "docker", a
// "grafana", "backups") owned everything the admin's scripts then sent
// there, raw webhook bodies included with "Listen for a real message" on;
// the admin's token published to the member's topic without a word. Fixed
// in SEC3 (auth.FeedsOther): an admin's token or password sends to a topic
// someone else runs only once the admin chose it, and is otherwise refused
// with 40375, which says why. Passing: the member does not end up with
// what the admin's integration sent, and the integration is told.
func TestSEC1_AUTHZ6_MemberSquatsIntegrationTopic(t *testing.T) {
	w := newAZWorld(t)
	nora := w.cookie("nora")
	if rec := w.hs.api(http.MethodPost, "/api/v1/topics", `{"name":"docker"}`, nora); rec.Code != 201 {
		t.Fatalf("nora could not make the topic: %d %s", rec.Code, rec.Body)
	}
	if rec := w.hs.api(http.MethodPost, "/api/v1/topics/docker/capture", "", nora); rec.Code != 200 {
		t.Fatalf("capture: %d %s", rec.Code, rec.Body)
	}
	// Later, the admin points the companion (or any script) at /docker with their token.
	rec := w.hs.do(http.MethodPost, "/docker", `{"container":"db","env":"POSTGRES_PASSWORD=hunter2"}`,
		map[string]string{"Content-Type": "application/json"})
	if rec.Code == 200 {
		t.Errorf("the admin's token sent to a topic a member runs without a word (200)")
	} else {
		assertError(t, rec, 403, 40375)
	}
	got := w.hs.api(http.MethodGet, "/api/v1/topics/docker/capture", "", nora).Body.String() +
		w.hs.do(http.MethodGet, "/docker/json?poll=1", "", azBasic("nora")).Body.String()
	if strings.Contains(got, "hunter2") {
		t.Errorf("a member who took the name first holds what the admin's integration sent (captured body and message)")
	}
}

// AUTHZ7 (attacker 5): /file/<id> served a private topic's attachment to
// anyone with the link ("the link is the secret"), until it expired: a
// person removed from Skirl, or from the topic, kept every link they saw.
// Fixed in SEC3 (file_access.go): a file of a topic not open to read goes
// only to someone who may read the topic now (a password or token on
// /file/, the app's session on /api/v1/files/). Passing: an attachment of
// a topic that is not readable without signing in is not served to an
// anonymous request, nor to a person who lost access.
func TestSEC1_AUTHZ7_FileLinkOutlivesAccess(t *testing.T) {
	w := newAZWorld(t)
	path := w.file["granted"]
	if rec := w.hs.api(http.MethodDelete, "/api/v1/users/"+strconv.FormatInt(w.users["gina"].ID, 10), "", w.cookie("admin")); rec.Code != 204 {
		t.Fatalf("delete gina: %d", rec.Code)
	}
	if rec := w.hs.do(http.MethodGet, path, "", noAuth); rec.Code == 200 {
		t.Errorf("an anonymous request (gina, deleted, with the link she saw) downloaded a private topic's file: GET %s -> 200", path)
	}
	// victim may read granted; once removed, neither her password nor her
	// signed-in app gets the file.
	native := "/api/v1/files/" + strings.TrimPrefix(path, "/file/")
	if rec := w.hs.do(http.MethodGet, path, "", azBasic("victim")); rec.Code != 200 {
		t.Fatalf("victim, who may read granted, downloads its file: %d %s", rec.Code, rec.Body)
	}
	if rec := w.hs.api(http.MethodGet, native, "", w.cookie("victim")); rec.Code != 200 {
		t.Fatalf("victim, who may read granted, downloads its file in the app: %d %s", rec.Code, rec.Body)
	}
	if rec := w.hs.api(http.MethodDelete, "/api/v1/topics/granted/access/victim", "", w.cookie("admin")); rec.Code != 204 {
		t.Fatalf("remove victim: %d", rec.Code)
	}
	if rec := w.hs.do(http.MethodGet, path, "", azBasic("victim")); rec.Code == 200 {
		t.Errorf("victim, removed from granted, still downloads its file with her password")
	}
	if rec := w.hs.api(http.MethodGet, native, "", w.cookie("victim")); rec.Code == 200 {
		t.Errorf("victim, removed from granted, still downloads its file in the app")
	}
	// A topic made private takes its files with it.
	pub := w.file["pub"]
	if rec := w.hs.do(http.MethodGet, pub, "", noAuth); rec.Code != 200 {
		t.Fatalf("a public topic's file, anonymously: %d", rec.Code)
	}
	w.hs.setVisibility("pub", store.VisibilityPrivate)
	if rec := w.hs.do(http.MethodGet, pub, "", noAuth); rec.Code == 200 {
		t.Errorf("a topic made private still hands its files to anyone with the link")
	}
}

// AUTHZ8 (attacker 3): any member who may make topics can tell which user
// names exist, and read their display names: grant a made-up name on a
// topic of their own (404 "no such user") against a real one (200), then
// list the topic's access. SEC3 chose to say so rather than hide it
// (access_names.go): the Access tab must tell whoever runs a topic that a
// name they typed is nobody's, and the list of who has access shows them.
// So Help says it, and a member may try only nameMissLimit names that do
// not exist in nameMissWindow; after that every name waits, real or not.
// Passing: the help says it, and a member cannot try names faster.
func TestSEC1_AUTHZ8_MemberEnumeratesPeople(t *testing.T) {
	w := newAZWorld(t)
	nora := w.cookie("nora")
	if rec := w.hs.api(http.MethodPost, "/api/v1/topics", `{"name":"probe"}`, nora); rec.Code != 201 {
		t.Fatalf("topic: %d", rec.Code)
	}
	try := func(name string) int {
		return w.hs.api(http.MethodPut, "/api/v1/topics/probe/access/"+name, `{"can_read":true}`, nora).Code
	}
	misses := 0
	for i := range 4 * nameMissLimit {
		if try("nobody-"+strconv.Itoa(i)) == 404 {
			misses++
		}
	}
	if misses > nameMissLimit {
		t.Errorf("a member tried %d user names that do not exist in a row; at most %d may be tried in %v", misses, nameMissLimit, nameMissWindow)
	}
	if code := try("admin"); code != 429 {
		t.Errorf("after the limit a real user name answers %d, a made-up one 429: still an oracle", code)
	}
	help, err := os.ReadFile("../../docs/help/people.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(help), "can find out whether a user name exists") {
		t.Errorf("people.md does not say that whoever runs a topic can find out which user names exist")
	}
}

// azLines reads a stream line by line.
type azLines struct {
	ch   chan string
	done chan struct{} // closed when the stream ends
}

func azOpen(t *testing.T, url string, hdr map[string]string) *azLines {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d", url, resp.StatusCode)
	}
	l := &azLines{ch: make(chan string, 256), done: make(chan struct{})}
	go func() {
		r := bufio.NewReader(resp.Body)
		for {
			s, err := r.ReadString('\n')
			if s != "" {
				l.ch <- s
			}
			if err != nil {
				close(l.done)
				return
			}
		}
	}()
	return l
}

// waitFor reports whether a line holding text arrives within d.
func (l *azLines) waitFor(text string, d time.Duration) bool {
	timeout := time.After(d)
	for {
		select {
		case s := <-l.ch:
			if strings.Contains(s, text) {
				return true
			}
		case <-l.done:
			for {
				select {
				case s := <-l.ch:
					if strings.Contains(s, text) {
						return true
					}
				default:
					return false
				}
			}
		case <-timeout:
			return false
		}
	}
}
