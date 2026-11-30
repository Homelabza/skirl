// SPDX-License-Identifier: AGPL-3.0-only

package api

// SEC3's fixes of AUTHZ3 and AUTHZ5-AUTHZ8 (their proving tests are in
// authz_findings_test.go), each tried round the other ways that came to
// mind; and B2, a full-rights token counting as its person.

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// AUTHZ3: a narrow token cannot reach its owner's tokens another way.
func TestSEC3_AUTHZ3_NarrowTokenHasNoOtherWayIn(t *testing.T) {
	w := newAZWorld(t)
	narrow := azBearer(w.secrets["tok-publish"])
	// The app's token list takes sessions only.
	assertError(t, w.hs.api(http.MethodGet, "/api/v1/tokens", "", narrow), 403, 40301)
	// Revoking another of the owner's tokens by naming it: refused, the token kept.
	rec := w.hs.do(http.MethodDelete, "/v1/account/token", "", map[string]string{"Authorization": narrow["Authorization"], "X-Token": w.secrets["tok-full"]})
	assertError(t, rec, 403, 40301)
	if r := w.hs.do(http.MethodGet, "/granted/json?poll=1", "", azBearer(w.secrets["tok-full"])); r.Code != 200 {
		t.Errorf("a narrow token's revoke took another token: %d", r.Code)
	}
	// Making or changing a token: refused as for any token.
	assertError(t, w.hs.do(http.MethodPost, "/v1/account/token", "{}", narrow), 403, 40301)
}

// AUTHZ5: a topic taken from its creator stays taken, every way they might
// run it again; and capture is for managers who may read.
func TestSEC3_AUTHZ5_TakenTopicStaysTaken(t *testing.T) {
	w := newAZWorld(t)
	admin, mgr := w.cookie("admin"), w.cookie("mgr")
	if rec := w.hs.api(http.MethodDelete, "/api/v1/topics/granted/access/mgr", "", admin); rec.Code != 204 {
		t.Fatalf("admin removes mgr: %d", rec.Code)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPatch, "/api/v1/topics/granted", `{"visibility":"public"}`},
		{http.MethodDelete, "/api/v1/topics/granted", ""},
		{http.MethodGet, "/api/v1/topics/granted/access", ""},
		{http.MethodPost, "/api/v1/topics/granted/capture/preview", `{"message":"hi","body":{}}`},
		{http.MethodDelete, "/api/v1/topics/granted/capture", ""},
	} {
		if rec := w.hs.api(c.method, c.path, c.body, mgr); rec.Code/100 == 2 {
			t.Errorf("%s %s by the creator an admin removed: %d", c.method, c.path, rec.Code)
		}
	}
	// Given access again, they read and send, and still do not run it.
	if rec := w.hs.api(http.MethodPut, "/api/v1/topics/granted/access/mgr", `{"can_read":true,"can_publish":true}`, admin); rec.Code != 200 {
		t.Fatalf("admin adds mgr back: %d", rec.Code)
	}
	if rec := w.hs.do(http.MethodGet, "/granted/json?poll=1", "", azBasic("mgr")); rec.Code != 200 {
		t.Errorf("mgr, given read again, reads: %d", rec.Code)
	}
	assertError(t, w.hs.api(http.MethodPost, "/api/v1/topics/granted/capture", "", mgr), 403, 40301)
	assertError(t, w.hs.api(http.MethodPut, "/api/v1/topics/granted/access/gina", `{"can_read":true}`, mgr), 403, 40301)
	if got := w.hs.topicJSON(mgr, "granted"); got["can_manage"] == true {
		t.Errorf("the topic says mgr runs it again: %v", got)
	}
	// As the topic's manager mgr deleted anyone's messages; now another
	// sender, their delete goes to a sequence of their own.
	rec := w.hs.do(http.MethodDelete, "/granted/seq-granted", "", azBasic("mgr"))
	if rec.Code != 200 || strings.Contains(rec.Body.String(), `"sequence_id":"seq-granted"`) {
		t.Errorf("mgr's delete of another's sequence: %d %s", rec.Code, rec.Body)
	}

	// A creator who gave up their own grant still runs the topic, and an
	// admin can still take it from them.
	nora := w.cookie("nora")
	if rec := w.hs.api(http.MethodPost, "/api/v1/topics", `{"name":"mine"}`, nora); rec.Code != 201 {
		t.Fatalf("nora's topic: %d", rec.Code)
	}
	if rec := w.hs.api(http.MethodDelete, "/api/v1/topics/mine/access/nora", "", nora); rec.Code != 204 {
		t.Fatalf("nora removes herself: %d", rec.Code)
	}
	if rec := w.hs.api(http.MethodGet, "/api/v1/topics/mine/access", "", nora); rec.Code != 200 {
		t.Fatalf("nora still runs her topic: %d", rec.Code)
	}
	if rec := w.hs.api(http.MethodDelete, "/api/v1/topics/mine/access/nora", "", admin); rec.Code != 204 {
		t.Fatalf("admin takes the topic from nora, who has no grant: %d %s", rec.Code, rec.Body)
	}
	assertError(t, w.hs.api(http.MethodGet, "/api/v1/topics/mine/access", "", nora), 403, 40301)

	// Capture is for those who may read: the creator still runs the topic
	// but an admin left her Send only.
	if rec := w.hs.api(http.MethodPost, "/api/v1/topics", `{"name":"hers"}`, nora); rec.Code != 201 {
		t.Fatalf("hers: %d", rec.Code)
	}
	if rec := w.hs.api(http.MethodPost, "/api/v1/topics/hers/capture", "", nora); rec.Code != 200 {
		t.Fatalf("capture: %d", rec.Code)
	}
	if rec := w.hs.api(http.MethodPut, "/api/v1/topics/hers/access/nora", `{"can_publish":true}`, admin); rec.Code != 200 {
		t.Fatalf("send only: %d", rec.Code)
	}
	w.hs.publish("hers", `{"pw":"s3cret-from-the-ci"}`, map[string]string{"Content-Type": "application/json", "Authorization": azBasic("nora")["Authorization"]})
	assertError(t, w.hs.api(http.MethodGet, "/api/v1/topics/hers/capture", "", nora), 403, 40301)
	assertError(t, w.hs.api(http.MethodPost, "/api/v1/topics/hers/capture", "", nora), 403, 40301)
	if rec := w.hs.api(http.MethodGet, "/api/v1/topics/hers/capture", "", admin); !strings.Contains(rec.Body.String(), "s3cret-from-the-ci") {
		t.Fatalf("the admin reads what was caught: %s", rec.Body)
	}
	// Taking the topic forgets what was caught for her.
	if rec := w.hs.api(http.MethodDelete, "/api/v1/topics/hers/access/nora", "", admin); rec.Code != 204 {
		t.Fatalf("take hers: %d", rec.Code)
	}
	if rec := w.hs.api(http.MethodGet, "/api/v1/topics/hers/capture", "", admin); strings.Contains(rec.Body.String(), "s3cret-from-the-ci") {
		t.Errorf("what capture caught for the creator stayed after the topic was taken from her: %s", rec.Body)
	}
}

// AUTHZ6: an admin's scripts do not feed a topic someone else runs by any
// way of sending, and do once the admin chose it.
func TestSEC3_AUTHZ6_AdminScriptsOnOthersTopics(t *testing.T) {
	w := newAZWorld(t)
	ctx := context.Background()
	nora, admin := w.cookie("nora"), w.cookie("admin")
	if rec := w.hs.api(http.MethodPost, "/api/v1/topics", `{"name":"docker"}`, nora); rec.Code != 201 {
		t.Fatalf("docker: %d", rec.Code)
	}
	tok := func(nt auth.NewToken) map[string]string {
		nt.UserID, nt.Name = w.users["admin"].ID, "t"
		s, _, err := w.hs.h.auth.CreateToken(ctx, nt)
		if err != nil {
			t.Fatal(err)
		}
		return azBearer(s)
	}
	sendOnly := tok(auth.NewToken{Publish: true})
	// The topic's page tells the admin who runs it.
	if got := w.hs.topicJSON(admin, "docker"); got["run_by"] != "nora" {
		t.Errorf("the topic's page does not tell the admin that nora runs it: %v", got["run_by"])
	}
	if got := w.hs.topicJSON(nora, "docker"); got["run_by"] != nil {
		t.Errorf("run_by is for admins: %v", got["run_by"])
	}
	refused := func(why string, rec int, body string) {
		t.Helper()
		if rec != 403 || !strings.Contains(body, "40375") {
			t.Errorf("%s: %d %s, want 403 40375", why, rec, body)
		}
	}
	for name, hdr := range map[string]map[string]string{
		"token": azBearer(w.hs.adminToken), "password": azBasic("admin"), "send-only token": sendOnly,
	} {
		r := w.hs.do(http.MethodPost, "/docker", "x", hdr)
		refused(name, r.Code, r.Body.String())
	}
	r := w.hs.do(http.MethodPost, "/", `{"topic":"docker","message":"x"}`, nil)
	refused("JSON publish", r.Code, r.Body.String())
	r = w.hs.do(http.MethodGet, "/docker/publish?message=x", "", nil)
	refused("GET publish", r.Code, r.Body.String())
	r = w.hs.do(http.MethodPost, "/docker/some-sid", "x", nil)
	refused("an update by sequence", r.Code, r.Body.String())
	r = w.hs.do(http.MethodPost, "/docker?template=generic", `{"a":1}`, map[string]string{"Content-Type": "application/json"})
	refused("a webhook", r.Code, r.Body.String())
	// Opened to anyone, it is still someone else's.
	w.hs.setVisibility("docker", store.VisibilityPublic)
	r = w.hs.do(http.MethodPost, "/docker", "x", nil)
	refused("made public by its creator", r.Code, r.Body.String())
	// A member's token on that public topic is not an admin's: as in ntfy.
	if r := w.hs.do(http.MethodPost, "/docker", "from gina", azBearer(w.secrets["tok-full"])); r.Code != 200 {
		t.Errorf("a member sending to a public topic: %d", r.Code)
	}

	// Chosen: the app; a token limited to the topic; Send on its Access tab.
	if r := w.hs.api(http.MethodPost, "/api/v1/messages", `{"topic":"docker","message":"from the app"}`, admin); r.Code != 200 {
		t.Errorf("the admin in the app: %d %s", r.Code, r.Body)
	}
	docker, err := w.hs.store.TopicByName(ctx, w.hs.ws, "docker")
	if err != nil {
		t.Fatal(err)
	}
	if r := w.hs.do(http.MethodPost, "/docker", "x", tok(auth.NewToken{Topic: "docker", Publish: true})); r.Code != 200 {
		t.Errorf("an admin's token limited to the topic: %d %s", r.Code, r.Body)
	}
	if err := w.hs.store.SetGrant(ctx, docker.ID, w.users["admin"].ID, store.Grant{CanPublish: true}); err != nil {
		t.Fatal(err)
	}
	if r := w.hs.do(http.MethodPost, "/docker", "x", nil); r.Code != 200 {
		t.Errorf("with Send on its Access tab: %d %s", r.Code, r.Body)
	}
	if err := w.hs.store.DeleteGrant(ctx, docker.ID, w.users["admin"].ID); err != nil {
		t.Fatal(err)
	}
	// Taken from its creator, it is the admins'.
	if rec := w.hs.api(http.MethodDelete, "/api/v1/topics/docker/access/nora", "", admin); rec.Code != 204 {
		t.Fatalf("take docker: %d", rec.Code)
	}
	if r := w.hs.do(http.MethodPost, "/docker", "x", nil); r.Code != 200 {
		t.Errorf("after the admin took the topic: %d %s", r.Code, r.Body)
	}
}

// AUTHZ7: a file of a topic not open to read goes to nobody else by any
// other way of asking.
func TestSEC3_AUTHZ7_FileLinkOtherWays(t *testing.T) {
	w := newAZWorld(t)
	path := w.file["granted"]
	link := strings.TrimSuffix(strings.TrimPrefix(path, "/file/"), ".png")
	native := "/api/v1/files/" + strings.TrimPrefix(path, "/file/")
	get := func(method, p string, hdr map[string]string) int { return w.hs.do(method, p, "", hdr).Code }
	if c := get(http.MethodGet, path, azBearer(w.secrets["tok-read"])); c != 200 {
		t.Fatalf("a token that may read granted: %d", c)
	}
	for name, c := range map[string]int{
		"no extension":                   get(http.MethodGet, "/file/"+link, noAuth),
		"another extension":              get(http.MethodGet, "/file/"+link+".html", noAuth),
		"HEAD":                           get(http.MethodHead, path, noAuth),
		"a send-only token":              get(http.MethodGet, path, azBearer(w.secrets["tok-publish"])),
		"a revoked token":                get(http.MethodGet, path, azBearer(w.secrets["revoked-token"])),
		"a member without access":        get(http.MethodGet, path, azBasic("nora")),
		"a session cookie on /file/":     get(http.MethodGet, path, map[string]string{"Authorization": "", "Cookie": w.cookie("gina")["Cookie"]}),
		"a reader's password, embedded":  get(http.MethodGet, path, map[string]string{"Authorization": azBasic("gina")["Authorization"], "Sec-Fetch-Dest": "image"}),
		"made-up signature":              get(http.MethodGet, path+"?until=9999999999&sig=AAAAAAAAAAAAAAAAAAAAAA", noAuth),
		"a token in /api/v1/files":       w.hs.api(http.MethodGet, native, "", azBearer(w.secrets["tok-read"])).Code,
		"the app's cookie from a page":   w.hs.api(http.MethodGet, native, "", map[string]string{"Cookie": w.cookie("gina")["Cookie"], "Sec-Fetch-Site": "cross-site", "Sec-Fetch-Dest": "image"}).Code,
		"signed-out app (no session)":    w.hs.api(http.MethodGet, native, "", nil).Code,
		"a path that leaves /api/v1/...": w.hs.api(http.MethodGet, "/api/v1/files/..%2F..%2Fapi%2Fv1%2Fauth%2Fme", "", w.cookie("gina")).Code,
	} {
		if c/100 == 2 {
			t.Errorf("%s: %d, want refused", name, c)
		}
	}
	// The app's way in: its session, and nothing the browser keeps or
	// another site reads.
	if rec := w.hs.api(http.MethodGet, native, "", w.cookie("gina")); rec.Code != 200 ||
		rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Access-Control-Allow-Origin") != "" ||
		rec.Header().Get("Content-Security-Policy") != "sandbox; default-src 'none'" {
		t.Errorf("/api/v1/files for a reader: %d %v", rec.Code, rec.Header())
	}
	// A notification's picture: signed by this server, for its own link,
	// until its time.
	a := &store.Attachment{Link: link, Ext: "png", FileID: store.FileKey(link)}
	now := w.hs.h.now()
	if c := get(http.MethodGet, w.hs.h.SignedFilePath(a, now.Add(time.Hour)), noAuth); c != 200 {
		t.Errorf("a notification picture's signed link: %d", c)
	}
	if c := get(http.MethodGet, w.hs.h.SignedFilePath(a, now.Add(-time.Second)), noAuth); c == 200 {
		t.Errorf("an expired signed link still works")
	}
	other := strings.TrimSuffix(strings.TrimPrefix(w.file["priv"], "/file/"), ".png")
	sig := strings.SplitN(w.hs.h.SignedFilePath(a, now.Add(time.Hour)), "?", 2)[1]
	if c := get(http.MethodGet, "/file/"+other+".png?"+sig, noAuth); c == 200 {
		t.Errorf("one file's signature opened another file")
	}
	// "Anyone can send" is not "anyone can read": its files need a reader.
	w.hs.setVisibility("granted", store.VisibilityPublicWrite)
	if c := get(http.MethodGet, path, noAuth); c == 200 {
		t.Errorf("a file of an Anyone-can-send topic, anonymously: %d", c)
	}
	// A file of a message never stored (Cache: no): its topic is kept with it.
	_, uncached := w.hs.upload("priv", pngHead, map[string]string{"Filename": "b.png", "Cache": "no"})
	if c := get(http.MethodGet, uncached, noAuth); c == 200 {
		t.Errorf("a Cache: no file of a private topic, anonymously: %d", c)
	}
	if c := get(http.MethodGet, uncached, azBearer(w.hs.adminToken)); c != 200 {
		t.Errorf("a Cache: no file, to a reader: %d", c)
	}
	if c := get(http.MethodGet, uncached, azBasic("victim")); c != 200 {
		t.Errorf("a Cache: no file, to a member who may read the topic: %d", c)
	}
}

// AUTHZ8: user-name tries cannot be had faster another way.
func TestSEC3_AUTHZ8_NameTriesOtherWays(t *testing.T) {
	w := newAZWorld(t)
	nora := w.cookie("nora")
	for _, tp := range []string{"probe1", "probe2"} {
		if rec := w.hs.api(http.MethodPost, "/api/v1/topics", `{"name":"`+tp+`"}`, nora); rec.Code != 201 {
			t.Fatalf("%s: %d", tp, rec.Code)
		}
	}
	// Real names give their try back: adding people never runs out.
	for range 3 * nameMissLimit {
		if c := w.hs.api(http.MethodPut, "/api/v1/topics/probe1/access/victim", `{"can_read":true}`, nora).Code; c != 200 {
			t.Fatalf("adding a real person: %d", c)
		}
	}
	// At once, over two topics: still at most the limit.
	var mu sync.Mutex
	var wg sync.WaitGroup
	misses := 0
	for i := range 3 * nameMissLimit {
		wg.Go(func() {
			tp := "probe" + strconv.Itoa(1+i%2)
			if w.hs.api(http.MethodPut, "/api/v1/topics/"+tp+"/access/ghost-"+strconv.Itoa(i), `{"can_read":true}`, nora).Code == 404 {
				mu.Lock()
				misses++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if misses > nameMissLimit {
		t.Errorf("%d names that do not exist tried at once, over two topics; at most %d", misses, nameMissLimit)
	}
	// Removing a name: someone without access and nobody answer the same.
	fake := w.hs.api(http.MethodDelete, "/api/v1/topics/probe2/access/ghost-x", "", nora)
	known := w.hs.api(http.MethodDelete, "/api/v1/topics/probe2/access/dina", "", nora)
	if fake.Code != known.Code || fake.Body.String() != known.Body.String() {
		t.Errorf("removing: nobody %d %s, someone without access %d %s", fake.Code, fake.Body, known.Code, known.Body)
	}
	// Admins list everyone anyway, and are not held back.
	for i := range 2 * nameMissLimit {
		if c := w.hs.api(http.MethodPut, "/api/v1/topics/pub/access/ghost-"+strconv.Itoa(i), `{"can_read":true}`, w.cookie("admin")).Code; c != 404 {
			t.Fatalf("an admin's try %d: %d", i, c)
		}
	}
}

// B2 (SEC3): a full-rights token counts as its person for owning a
// sequence, so a tool whose token was replaced still updates and clears
// what it sent; a token limited to a topic or one right stays a sender of
// its own, and another person is another sender.
func TestSEC3_B2_FullRightsTokenOwnsAsItsPerson(t *testing.T) {
	w := newAZWorld(t)
	ctx := context.Background()
	newFull, _, err := w.hs.h.auth.CreateToken(ctx, auth.NewToken{UserID: w.users["gina"].ID, Name: "replacement", Read: true, Publish: true})
	if err != nil {
		t.Fatal(err)
	}
	seqOf := func(rec int, body string) string {
		t.Helper()
		if rec != 200 {
			t.Fatalf("%d %s", rec, body)
		}
		return decode(t, []byte(body))["sequence_id"].(string)
	}
	send := func(path, body string, hdr map[string]string) string {
		rec := w.hs.do(http.MethodPost, path, body, hdr)
		return seqOf(rec.Code, rec.Body.String())
	}
	if s := send("/granted/backup-job", "running", azBearer(w.secrets["tok-full"])); s != "backup-job" {
		t.Fatalf("first: %s", s)
	}
	if s := send("/granted/backup-job", "done", azBearer(newFull)); s != "backup-job" {
		t.Errorf("the replacement full token's update went to %s, not the person's sequence", s)
	}
	rec := w.hs.do(http.MethodPut, "/granted/backup-job/clear", "", azBearer(newFull))
	if s := seqOf(rec.Code, rec.Body.String()); s != "backup-job" {
		t.Errorf("the replacement token's clear went to %s", s)
	}
	if s := send("/granted/backup-job", "with the password", azBasic("gina")); s != "backup-job" {
		t.Errorf("the person's update went to %s", s)
	}
	if s := send("/granted/backup-job", "the send-only token", azBearer(w.secrets["tok-publish"])); s == "backup-job" {
		t.Errorf("a send-only token joined its person's sequence")
	}
	// What a full-rights token sent before 1.0.0-test.13 (owned by the
	// token itself) is the person's too, and still not a limited token's.
	granted := w.topics["granted"]
	var full store.Token
	for _, tk := range mustTokens(t, w, "gina") {
		if tk.CanRead && tk.CanPublish && tk.ScopeTopicID == 0 && tk.Name == "sec1" && tk.RevokedAt == 0 && tk.ExpiresAt == 0 {
			full = tk
			break
		}
	}
	if full.ID == 0 || full.ID == w.gtok {
		t.Fatalf("no full token of gina's besides target: %+v", full)
	}
	if _, err := w.hs.store.ClaimSequence(ctx, granted.ID, "old-job", store.SequenceOwner{Kind: store.OwnerToken, UserID: full.UserID, TokenID: full.ID},
		testNow.Unix()+3600, testNow.Unix()); err != nil {
		t.Fatal(err)
	}
	if s := send("/granted/old-job", "after the upgrade", azBearer(newFull)); s != "old-job" {
		t.Errorf("a full token's update of what another full token of its person sent before test.13: %s", s)
	}
	if s := send("/granted/old-job", "send-only", azBearer(w.secrets["tok-publish"])); s == "old-job" {
		t.Errorf("a send-only token joined what its person's full token sent before test.13")
	}
	// Another person's full token is another sender.
	if s := send("/pub/pub-job", "gina's", azBearer(w.secrets["tok-full"])); s != "pub-job" {
		t.Fatalf("pub-job: %s", s)
	}
	if s := send("/pub/pub-job", "nora's", azBearer(w.secrets["own:nora"])); s == "pub-job" {
		t.Errorf("another person's full token joined gina's sequence")
	}
}

func mustTokens(t *testing.T, w *azWorld, user string) []store.Token {
	t.Helper()
	tks, err := w.hs.store.ListTokens(context.Background(), w.hs.ws, w.users[user].ID)
	if err != nil {
		t.Fatal(err)
	}
	return tks
}

// tokens.md: "each person makes and rotates their own". An admin can list
// and revoke anyone's tokens, but neither make one in their name nor
// rotate theirs and receive the secret.
func TestSEC3_Claim_EachPersonMakesAndRotatesTheirOwn(t *testing.T) {
	w := newAZWorld(t)
	admin := w.cookie("admin")
	gina := strconv.FormatInt(w.gtok, 10)
	assertError(t, w.hs.api(http.MethodPost, "/api/v1/tokens?user=gina", `{"name":"by admin","can_read":true,"can_publish":true}`, admin), 403, 40376)
	assertError(t, w.hs.api(http.MethodPost, "/api/v1/tokens/"+gina+"/rotate", "", admin), 403, 40376)
	if rec := w.hs.api(http.MethodGet, "/api/v1/tokens?user=gina", "", admin); rec.Code != 200 || !strings.Contains(rec.Body.String(), "target") {
		t.Errorf("the admin lists gina's tokens: %d", rec.Code)
	}
	// The rotate refused, gina's token is as it was; she rotates it herself.
	if rec := w.hs.api(http.MethodPost, "/api/v1/tokens/"+gina+"/rotate", `{"password":"gina-password"}`, w.cookie("gina")); rec.Code != 201 {
		t.Errorf("gina rotates her own token: %d %s", rec.Code, rec.Body)
	}
	// "Make" in the API names no one else either: ?user= of oneself is fine.
	if rec := w.hs.api(http.MethodPost, "/api/v1/tokens?user=admin", `{"name":"mine","can_read":true,"password":"admin-password"}`, admin); rec.Code != 201 {
		t.Errorf("the admin makes their own token with ?user=admin: %d", rec.Code)
	}
}
