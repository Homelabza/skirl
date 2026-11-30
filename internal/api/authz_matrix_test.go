// SPDX-License-Identifier: AGPL-3.0-only

package api

// "Who may do what" (docs/specs/SEC1.md; in normal CI since SEC2): every
// route of both APIs, issued as every role, on a public, a private and a
// granted topic, against what each role should be allowed by security
// principle (least privilege, private by default, tokens are for scripts).
// The route list is read from api.go and native.go (go/ast), so a route
// added there without a line in azRoutes (authz_routes_test.go) fails
// "every-route-in-table".
//
//	go test -run TestSEC1_AUTHZ_Matrix ./internal/api/
//	AUTHZ_WRITE_TABLE=$PWD/docs/security/who-may-do-what.md go test -run TestSEC1_AUTHZ_Matrix ./internal/api/
//
// AUTHZ_WRITE_TABLE writes the table it observed to that file (the path is
// opened from internal/api, so give it absolute); it is written even when
// cells fail, which the table then marks. Run it after any change to who
// may use a route, and commit the table with the change.
//
// To add a route: one azR line in azRoutes (authz_routes_test.go) with how
// to call it (path, body, the topics it takes, how it reads credentials)
// and what each role should get: an azExp built from the role and topic
// rights at the top of this file (azRead, azPublish, azManage, ...), or a
// new one beside them. Placeholders in paths and bodies ({T}, {SID},
// {MSG}, ...) are filled by azWorld.expand; a route that needs an object
// the world does not have yet gets it in newAZWorld. When "allowed" means
// more than a 2xx answer, say what with okIf (and own() when a 2xx that is
// not allowed means "only what the role sent itself").
//
// Attackers 2, 3, 4 and 5. A failing cell is something a role can do that
// it should not (or a route that refuses a role it should serve); passing
// means the route treats every role as the table says.

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// azRoles: the live roles, then credentials that must no longer work.
var azRoles = []string{
	"anon", "tok-read", "tok-publish", "tok-full", "member", "member-granted", "manager", "admin", "admin-token",
	"revoked-token", "expired-token", "disabled-token", "deleted-token", "disabled-user", "deleted-user",
}

// azUserOf is whose credentials a role presents.
var azUserOf = map[string]string{
	"tok-read": "gina", "tok-publish": "gina", "tok-full": "gina", "member": "nora", "member-granted": "gina",
	"manager": "mgr", "admin": "admin", "admin-token": "admin", "revoked-token": "gina", "expired-token": "gina",
	"disabled-token": "dina", "disabled-user": "dina", "deleted-token": "del", "deleted-user": "del",
}

func azDead(role string) bool {
	switch role {
	case "revoked-token", "expired-token", "disabled-token", "deleted-token", "disabled-user", "deleted-user":
		return true
	}
	return false
}

func azTokenRole(role string) bool {
	return strings.HasPrefix(role, "tok-") || strings.HasSuffix(role, "-token")
}

// azIsSession: a person signed in (a session on /api/v1, Basic on ntfy routes).
func azIsSession(role string) bool {
	return role == "member" || role == "member-granted" || role == "manager" || role == "admin"
}

func azAdminAny(role string) bool { return role == "admin" || role == "admin-token" }

// azCanCreate: may make a topic by publishing (members may by default).
func azCanCreate(role string) bool {
	switch role {
	case "admin", "admin-token", "tok-full", "member", "member-granted", "manager":
		return true
	}
	return false
}

// azRead and azPublish are the topic rights of each live role: pub is
// public, priv private (admin's), granted private, made by mgr, gina holds
// read and publish on it; gina's tok-read and tok-publish are limited to it.
func azRead(role, topic string) bool {
	if a, b, ok := strings.Cut(topic, "+"); ok {
		return azRead(role, a) && azRead(role, b)
	}
	if azAdminAny(role) {
		return true // and may wait for a topic that does not exist (ntfy routes)
	}
	switch topic {
	case "pub":
		return role != "tok-read" && role != "tok-publish"
	case "granted":
		return role == "tok-read" || role == "tok-full" || role == "member-granted" || role == "manager"
	}
	return false
}

func azPublish(role, topic string) bool {
	if topic == "new" {
		return azCanCreate(role)
	}
	if azAdminAny(role) {
		return true
	}
	switch topic {
	case "pub":
		return role != "tok-read" && role != "tok-publish"
	case "granted":
		return role == "tok-publish" || role == "tok-full" || role == "member-granted" || role == "manager"
	}
	return false
}

func azManage(role, topic string) bool {
	return (role == "admin" && topic != "new") || (role == "manager" && topic == "granted")
}

type azVerdict int

const (
	azAllow azVerdict = iota
	azDeny
	azAny // either answer is acceptable
)

type azExp func(role, topic string) azVerdict

func azIf(cond func(role, topic string) bool) azExp {
	return func(role, topic string) azVerdict {
		if cond(role, topic) {
			return azAllow
		}
		return azDeny
	}
}

// azKind is how a route authenticates, which decides what dead credentials get.
type azKind int

const (
	azNone         azKind = iota // reads no credentials
	azNtfy                       // ntfy: Basic or Bearer, never cookies
	azNative                     // /api/v1: Bearer, else the session cookie
	azNativePublic               // /api/v1, open to anyone
)

type azRoute struct {
	pattern  string // as Register / registerNative add it; fallback: a Fallback path
	method   string
	path     string // placeholders: see azWorld.expand
	body     string
	hdr      map[string]string
	topics   []string // nil: one column, "-"
	kind     azKind
	expect   azExp
	fallback bool // served by Fallback (mux pattern "/")
	stream   bool // never ends by itself: cut after a moment
	mutates  bool // a GET that changes something
	ownOnly  bool // a 2xx that is not allowed did only what the role sent itself
	ok       func(w *azWorld, topic string, rec *httptest.ResponseRecorder) bool
}

func (rt azRoute) cols() []string {
	if rt.topics == nil {
		return []string{"-"}
	}
	return rt.topics
}

func (rt azRoute) allowed(w *azWorld, topic string, rec *httptest.ResponseRecorder) bool {
	if rt.ok != nil {
		return rt.ok(w, topic, rec)
	}
	return rec.Code >= 200 && rec.Code < 300
}

// want is the expected verdict, dead credentials included: a dead token is
// refused wherever credentials are read; a dead session is no session.
func (rt azRoute) want(role, topic string) azVerdict {
	if !azDead(role) {
		return rt.expect(role, topic)
	}
	switch {
	case rt.kind == azNone:
		return rt.expect("anon", topic)
	case rt.kind == azNtfy:
		return azDeny // a password or token that no longer works: 401
	case azTokenRole(role) && rt.kind == azNativePublic:
		return azAny
	case azTokenRole(role):
		return azDeny
	}
	return rt.expect("anon", topic)
}

// azWorld is one server with every role, topic and object of the matrix.
type azWorld struct {
	hs       *harness
	fake     *fakePush
	users    map[string]store.User
	sessions map[string]string // user -> session id
	secrets  map[string]string // role -> token; "own:<user>" -> that user's own full token
	topics   map[string]store.Topic
	msg      map[string]string // topic -> a message (sequence seq-<topic>)
	sched    map[string]string // topic -> a scheduled message
	file     map[string]string // topic -> /file/ path of an attachment
	gtok     int64             // gina's token "target"
	gdev     int64             // gina's device
	gdel     int64             // a delivery to it
	p256     string
	authKey  string
	dirty    bool // a request changed something: build again
}

func newAZWorld(t *testing.T) *azWorld {
	t.Helper()
	fake := newFakePush(t)
	hs := newHarness(t, withPush(fake))
	ctx := context.Background()
	a := hs.h.auth
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w := &azWorld{hs: hs, fake: fake, users: map[string]store.User{"admin": hs.admin}, sessions: map[string]string{},
		secrets: map[string]string{"admin-token": hs.adminToken}, topics: map[string]store.Topic{},
		msg: map[string]string{}, sched: map[string]string{}, file: map[string]string{}}
	for _, name := range []string{"mgr", "gina", "nora", "victim", "dina", "del"} {
		u, own := hs.member(name, auth.NewUser{})
		w.users[name], w.secrets["own:"+name] = u, own
	}
	tok := func(user string, nt auth.NewToken) (string, store.Token) {
		t.Helper()
		nt.UserID = w.users[user].ID
		if nt.Name == "" {
			nt.Name = "sec1"
		}
		s, tk, err := a.CreateToken(ctx, nt)
		must(err)
		return s, tk
	}
	w.secrets["own:admin"], _ = tok("admin", auth.NewToken{Read: true, Publish: true})
	create := func(by, name, vis string) {
		u := w.users[by]
		tp, err := a.CreateTopicAs(ctx, auth.Identity{User: &u}, store.Topic{Name: name, Visibility: vis, RetentionDays: 30, CreatedAt: testNow.Unix()})
		must(err)
		w.topics[name] = tp
	}
	create("admin", "pub", store.VisibilityPublic)
	create("admin", "priv", store.VisibilityPrivate)
	create("mgr", "granted", store.VisibilityPrivate)
	must(hs.store.SetGrant(ctx, w.topics["granted"].ID, w.users["gina"].ID, store.Grant{CanRead: true, CanPublish: true}))
	// The admin's scripts send to mgr's topic on purpose: the admin is on
	// its Access tab with Send (SEC3 AUTHZ6, auth.FeedsOther; without it
	// the admin's token and password are refused there, 40375, which
	// TestSEC1_AUTHZ6_* check).
	must(hs.store.SetGrant(ctx, w.topics["granted"].ID, hs.admin.ID, store.Grant{CanPublish: true}))
	for _, name := range []string{"pub", "priv", "granted"} {
		must(hs.store.SetGrant(ctx, w.topics[name].ID, w.users["victim"].ID, store.Grant{CanRead: true}))
	}
	sub := func(user, topic string) {
		_, err := hs.store.Subscribe(ctx, w.users[user].ID, w.topics[topic].ID, false, testNow.Unix())
		must(err)
	}
	sub("admin", "granted")
	for _, u := range []string{"mgr", "gina", "nora"} {
		sub(u, "pub")
	}
	w.secrets["tok-read"], _ = tok("gina", auth.NewToken{Topic: "granted", Read: true})
	w.secrets["tok-publish"], _ = tok("gina", auth.NewToken{Topic: "granted", Publish: true})
	w.secrets["tok-full"], _ = tok("gina", auth.NewToken{Read: true, Publish: true})
	_, target := tok("gina", auth.NewToken{Name: "target", Read: true, Publish: true})
	w.gtok = target.ID
	var revoked, expired store.Token
	w.secrets["revoked-token"], revoked = tok("gina", auth.NewToken{Read: true, Publish: true})
	must(hs.store.RevokeToken(ctx, hs.ws, revoked.ID, testNow.Unix()-1))
	w.secrets["expired-token"], expired = tok("gina", auth.NewToken{Read: true, Publish: true, ExpiresIn: time.Hour})
	past := testNow.Unix() - 1
	_, err := hs.store.UpdateToken(ctx, hs.ws, expired.ID, store.TokenChange{ExpiresAt: &past})
	must(err)
	w.secrets["disabled-token"], _ = tok("dina", auth.NewToken{Read: true, Publish: true})
	w.secrets["deleted-token"], _ = tok("del", auth.NewToken{Read: true, Publish: true})
	for name, u := range w.users {
		sid, err := a.StartSession(ctx, u, "sec1", "127.0.0.1")
		must(err)
		w.sessions[name] = sid
	}
	_, err = hs.h.settings.SetBaseURL(ctx, "https://skirl.test", "sec1")
	must(err)
	for _, name := range []string{"pub", "priv", "granted"} {
		w.msg[name] = hs.publish(name, "hello "+name, map[string]string{"X-Sequence-ID": "seq-" + name})["id"].(string)
		w.sched[name] = hs.publish(name, "later "+name, map[string]string{"X-Delay": "1h"})["id"].(string)
		_, w.file[name] = hs.upload(name, pngHead, map[string]string{"Filename": "a.png"})
	}
	gina := w.cookie("gina")
	d, code := hs.register(gina, fake.URL+"/push/gina")
	if code != 201 {
		t.Fatalf("gina's device: %d %v", code, d)
	}
	w.gdev = int64(d["id"].(float64))
	rec := hs.api(http.MethodPost, "/api/v1/devices/"+strconv.FormatInt(w.gdev, 10)+"/test", "", gina)
	if rec.Code != 200 {
		t.Fatalf("gina's test push: %d %s", rec.Code, rec.Body)
	}
	w.gdel = int64(decode(t, rec.Body.Bytes())["id"].(float64))
	if rec := hs.api(http.MethodPut, "/api/v1/admin/templates/mytpl", `{"message":"hi"}`, w.cookie("admin")); rec.Code/100 != 2 {
		t.Fatalf("template: %d %s", rec.Code, rec.Body)
	}
	_, err = a.DisableUser(ctx, w.users["dina"].ID)
	must(err)
	must(a.DeleteUser(ctx, w.users["del"].ID))
	w.p256, w.authKey = subKeys(t)
	return w
}

func (w *azWorld) cookie(user string) map[string]string {
	return map[string]string{"Cookie": plainSessionCookie + "=" + w.sessions[user]}
}

// expand fills a route's placeholders for one role and topic column.
func (w *azWorld) expand(s, role, topic string) string {
	user := azUserOf[role]
	own := ""
	if !azTokenRole(role) && role != "anon" {
		own = w.secrets["own:"+user]
	}
	tq, tt := "", ""
	if topic != "-" {
		tq, tt = "?topic="+topic, topic
	}
	itoa := func(n int64) string { return strconv.FormatInt(n, 10) }
	return strings.NewReplacer(
		"{T}", strings.ReplaceAll(topic, "+", ","), "{TQ}", tq, "{TT}", tt,
		"{MSG}", w.msg[topic], "{SID}", "seq-"+topic, "{SCHED}", w.sched[topic], "{FILE}", w.file[topic],
		"{NFILE}", strings.TrimPrefix(w.file[topic], "/file/"),
		"{GTOK}", itoa(w.gtok), "{GDEV}", itoa(w.gdev), "{GDEL}", itoa(w.gdel),
		"{GINA}", itoa(w.users["gina"].ID), "{VICTIM}", itoa(w.users["victim"].ID),
		"{VSESSION}", auth.SessionRef(auth.HashSessionID(w.sessions["victim"])),
		"{OWN}", own, "{PW}", user+"-password", "{ROLE}", role, "{FAKE}", w.fake.URL, "{P256}", w.p256, "{AUTH}", w.authKey,
	).Replace(s)
}

// creds presents a role's credentials: a token as Bearer; a person as the
// session cookie on /api/v1 and as Basic user:password on ntfy routes.
func (w *azWorld) creds(req *http.Request, role string, native bool) {
	user := azUserOf[role]
	switch {
	case role == "anon":
	case azTokenRole(role):
		req.Header.Set("Authorization", "Bearer "+w.secrets[role])
	case native:
		req.Header.Set("Cookie", plainSessionCookie+"="+w.sessions[user])
	default:
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(user+":"+user+"-password")))
	}
}

// run issues one cell and returns the answer and the mux pattern it reached.
func (w *azWorld) run(rt azRoute, role, topic string) (*httptest.ResponseRecorder, string) {
	var body io.Reader
	if rt.body != "" {
		body = strings.NewReader(w.expand(rt.body, role, topic))
	}
	req := httptest.NewRequest(rt.method, w.expand(rt.path, role, topic), body)
	native := rt.kind == azNative || rt.kind == azNativePublic
	if rt.body != "" && native {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range rt.hdr {
		req.Header.Set(k, w.expand(v, role, topic))
	}
	w.creds(req, role, native)
	_, pattern := w.hs.mux.Handler(req)
	if rt.stream {
		ctx, cancel := context.WithTimeout(req.Context(), 150*time.Millisecond)
		defer cancel()
		req = req.WithContext(ctx)
	}
	rec := httptest.NewRecorder()
	w.hs.mux.ServeHTTP(rec, req)
	safe := rt.method == http.MethodGet || rt.method == http.MethodHead || rt.method == http.MethodOptions
	if rt.allowed(w, topic, rec) && (rt.mutates || !safe) {
		w.dirty = true
	}
	return rec, pattern
}

func azName(rt azRoute) string {
	return strings.NewReplacer(" ", "_", "/", ".").Replace(rt.pattern)
}

type azCell struct {
	code     int
	want     azVerdict
	allowed  bool
	mismatch bool
	own      bool // 2xx, not allowed: the role's own (azRoute.ownOnly)
}

type azRow struct {
	pattern, topic string
	cells          map[string]azCell
}

func TestSEC1_AUTHZ_Matrix(t *testing.T) {
	routes := azRoutes()
	t.Run("every-route-in-table", func(t *testing.T) { azCheckComplete(t, routes) })
	if raceDetector {
		// Thousands of requests one after another, nothing concurrent:
		// under -race the walk takes about nine minutes and finds nothing
		// the plain run (CI's Go job) does not.
		t.Skip("the who-may-do-what walk runs without -race")
	}
	var rows []azRow
	for _, rt := range routes {
		t.Run(azName(rt), func(t *testing.T) {
			var w *azWorld
			type key struct{ role, topic string }
			got := map[key]*httptest.ResponseRecorder{}
			reached := map[key]string{}
			cells := map[string]map[string]azCell{}
			for _, role := range azRoles {
				for _, topic := range rt.cols() {
					if w == nil || w.dirty {
						w = newAZWorld(t)
					}
					rec, pattern := w.run(rt, role, topic)
					got[key{role, topic}], reached[key{role, topic}] = rec, pattern
					want := rt.want(role, topic)
					allowed := rt.allowed(w, topic, rec)
					if cells[topic] == nil {
						cells[topic] = map[string]azCell{}
					}
					cells[topic][role] = azCell{code: rec.Code, want: want, allowed: allowed,
						mismatch: (want == azAllow && !allowed) || (want == azDeny && allowed),
						own:      rt.ownOnly && !allowed && rec.Code/100 == 2}
				}
			}
			for _, topic := range rt.cols() {
				rows = append(rows, azRow{pattern: rt.pattern, topic: topic, cells: cells[topic]})
			}
			wantPattern := rt.pattern
			if rt.fallback {
				wantPattern = "/"
			}
			for _, role := range azRoles {
				t.Run(role, func(t *testing.T) {
					for _, topic := range rt.cols() {
						t.Run(topic, func(t *testing.T) {
							k := key{role, topic}
							if reached[k] != wantPattern {
								t.Errorf("the request reached %q, not %q: the table does not exercise this route", reached[k], wantPattern)
							}
							c := cells[topic][role]
							body := strings.TrimSpace(got[k].Body.String())
							if len(body) > 160 {
								body = body[:160] + "..."
							}
							switch {
							case c.want == azDeny && c.allowed:
								t.Errorf("%s as %s on %s: answered %d (allowed), want it refused: %s", rt.pattern, role, topic, c.code, body)
							case c.want == azAllow && !c.allowed:
								t.Errorf("%s as %s on %s: answered %d (refused), want it allowed: %s", rt.pattern, role, topic, c.code, body)
							}
						})
					}
				})
			}
		})
	}
	if path := os.Getenv("AUTHZ_WRITE_TABLE"); path != "" {
		if err := os.WriteFile(path, []byte(azTable(rows)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
