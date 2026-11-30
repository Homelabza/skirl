// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

var noAuth = map[string]string{"Authorization": ""}

func bearer(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

func basicAuth(user, pass string) map[string]string {
	return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))}
}

// member creates a member and returns them with a full-rights token.
func (hs *harness) member(name string, nu auth.NewUser) (store.User, string) {
	hs.t.Helper()
	ctx := context.Background()
	nu.Username, nu.Password = name, name+"-password"
	u, err := hs.h.auth.CreateUser(ctx, nu)
	if err != nil {
		hs.t.Fatal(err)
	}
	tok, _, err := hs.h.auth.CreateToken(ctx, auth.NewToken{UserID: u.ID, Name: "t", Read: true, Publish: true})
	if err != nil {
		hs.t.Fatal(err)
	}
	return u, tok
}

func (hs *harness) setVisibility(topic, vis string) {
	hs.t.Helper()
	ctx := context.Background()
	t, err := hs.store.TopicByName(ctx, hs.ws, topic)
	if err != nil {
		hs.t.Fatal(err)
	}
	if _, err := hs.store.UpdateTopic(ctx, hs.ws, t.ID, store.TopicChange{Visibility: &vis}); err != nil {
		hs.t.Fatal(err)
	}
}

func TestFreshInstallRefusesEverything(t *testing.T) {
	hs := newHarness(t)
	assertError(t, hs.do(http.MethodPost, "/t", "hi", noAuth), 403, 40301)
	assertError(t, hs.do(http.MethodGet, "/t/json?poll=1", "", noAuth), 403, 40301)
	if rec := hs.do(http.MethodGet, "/v1/health", "", noAuth); rec.Code != 200 {
		t.Fatalf("health: %d", rec.Code)
	}
}

func TestWrongCredentialsAre401WithoutWWWAuthenticate(t *testing.T) {
	hs := newHarness(t)
	for name, h := range map[string]map[string]string{
		"wrong password": basicAuth("admin", "nope-nope"),
		"unknown user":   basicAuth("nobody", "whatever1"),
		"unknown token":  bearer("skl_" + strings.Repeat("x", 43)),
	} {
		for _, target := range []string{"/t", "/t/json?poll=1"} {
			method := http.MethodPost
			if strings.Contains(target, "json") {
				method = http.MethodGet
			}
			rec := hs.do(method, target, "hi", h)
			assertError(t, rec, 401, 40101)
			if rec.Header().Get("WWW-Authenticate") != "" {
				t.Errorf("%s %s: WWW-Authenticate sent; ntfy sends none", name, target)
			}
		}
	}
	// Credentials are ignored on the health check.
	if rec := hs.do(http.MethodGet, "/v1/health", "", basicAuth("admin", "nope-nope")); rec.Code != 200 {
		t.Fatalf("health with bad credentials: %d", rec.Code)
	}
}

func TestPublishCreatesPrivateTopicsAndSubscribeDoesNot(t *testing.T) {
	hs := newHarness(t)
	ann, annTok := hs.member("ann", auth.NewUser{})
	_, bobTok := hs.member("bob", auth.NewUser{NoTopicCreation: true})

	assertError(t, hs.do(http.MethodGet, "/fresh/json?poll=1", "", bearer(annTok)), 403, 40301)
	if _, err := hs.store.TopicByName(context.Background(), hs.ws, "fresh"); err == nil {
		t.Fatal("subscribing created the topic")
	}
	assertError(t, hs.do(http.MethodPost, "/fresh", "hi", bearer(bobTok)), 403, 40301)
	if rec := hs.do(http.MethodPost, "/fresh", "hi", bearer(annTok)); rec.Code != 200 {
		t.Fatalf("member with can_create_topics: %d %s", rec.Code, rec.Body)
	}
	topic, _ := hs.store.TopicByName(context.Background(), hs.ws, "fresh")
	if topic.Visibility != store.VisibilityPrivate || topic.CreatedBy != ann.ID {
		t.Fatalf("created topic %+v", topic)
	}
	if rec := hs.do(http.MethodGet, "/fresh/json?poll=1", "", bearer(annTok)); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"hi"`) {
		t.Fatalf("creator reads: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.do(http.MethodGet, "/fresh/json?poll=1", "", bearer(bobTok)), 403, 40301)
	assertError(t, hs.do(http.MethodPost, "/fresh", "hi", noAuth), 403, 40301)

	// An invalid publish to a new topic creates nothing.
	assertError(t, hs.do(http.MethodPost, "/never", "x", map[string]string{"Authorization": "Bearer " + annTok, "Priority": "9"}), 400, 40007)
	if _, err := hs.store.TopicByName(context.Background(), hs.ws, "never"); err == nil {
		t.Fatal("a refused publish created its topic")
	}
}

// ntfy decides access before it reads parameters, so a bad priority on a
// private topic is a 403, not a 400.
func TestAccessComesBeforeValidation(t *testing.T) {
	hs := newHarness(t)
	hs.publish("t", "x", nil)
	assertError(t, hs.do(http.MethodPost, "/t", "x", map[string]string{"Authorization": "", "Priority": "9"}), 403, 40301)
	assertError(t, hs.do(http.MethodPost, "/", `{"topic":"t","priority":"high"}`, noAuth), 400, 40024) // JSON shape first
	assertError(t, hs.do(http.MethodPost, "/", `{"topic":"t","priority":9}`, noAuth), 403, 40301)
	assertError(t, hs.do(http.MethodGet, "/t/json?since=nonsense", "", noAuth), 403, 40301)
	assertError(t, hs.do(http.MethodGet, "/t/ws", "", noAuth), 403, 40301)
	assertError(t, hs.do(http.MethodPost, "/docs", "x", noAuth), 400, 40010) // names before access
}

// "No access" and "no such topic" must be indistinguishable.
func TestNoAccessLooksLikeNoSuchTopic(t *testing.T) {
	hs := newHarness(t)
	hs.publish("secret", "x", nil)
	_, tok := hs.member("ann", auth.NewUser{NoTopicCreation: true})
	ids := regexp.MustCompile(`"(id|time)":"?[^,"]*"?`)
	for _, who := range []map[string]string{noAuth, bearer(tok)} {
		for _, c := range []struct{ method, existing, missing string }{
			{http.MethodPost, "/secret", "/nosuchtopic"},
			{http.MethodGet, "/secret/json?poll=1", "/nosuchtopic/json?poll=1"},
			{http.MethodGet, "/secret/sse", "/nosuchtopic/sse"},
			{http.MethodGet, "/secret/publish?m=x", "/nosuchtopic/publish?m=x"},
		} {
			a, b := hs.do(c.method, c.existing, "x", who), hs.do(c.method, c.missing, "x", who)
			if a.Code != 403 || a.Code != b.Code || ids.ReplaceAllString(a.Body.String(), "") != ids.ReplaceAllString(b.Body.String(), "") ||
				a.Header().Get("Content-Type") != b.Header().Get("Content-Type") || len(a.Header()) != len(b.Header()) {
				t.Errorf("%s %s vs %s: %d %q %v / %d %q %v", c.method, c.existing, c.missing,
					a.Code, a.Body, a.Header(), b.Code, b.Body, b.Header())
			}
		}
	}
}

func TestMultiTopicNeedsEveryTopic(t *testing.T) {
	hs := newHarness(t)
	hs.publish("open", "o", nil)
	hs.publish("closed", "c", nil)
	hs.setVisibility("open", store.VisibilityPublicRead)
	assertError(t, hs.do(http.MethodGet, "/open,closed/json?poll=1", "", noAuth), 403, 40301)
	if rec := hs.do(http.MethodGet, "/open/json?poll=1", "", noAuth); rec.Code != 200 {
		t.Fatalf("public_read alone: %d", rec.Code)
	}
}

func TestPublicVisibilities(t *testing.T) {
	hs := newHarness(t)
	for vis, want := range map[string][2]int{ // publish, subscribe
		store.VisibilityPrivate:     {403, 403},
		store.VisibilityPublicRead:  {403, 200},
		store.VisibilityPublicWrite: {200, 403},
		store.VisibilityPublic:      {200, 200},
	} {
		hs.publish(vis, "x", nil)
		hs.setVisibility(vis, vis)
		if p, s := hs.do(http.MethodPost, "/"+vis, "x", noAuth).Code, hs.do(http.MethodGet, "/"+vis+"/json?poll=1", "", noAuth).Code; p != want[0] || s != want[1] {
			t.Errorf("anonymous on %s: publish %d subscribe %d, want %v", vis, p, s, want)
		}
	}
}

// A token scoped to one topic with publish only.
func TestScopedToken(t *testing.T) {
	hs := newHarness(t)
	hs.publish("t", "x", nil)
	hs.publish("other", "x", nil)
	tok, _, err := hs.h.auth.CreateToken(context.Background(), auth.NewToken{UserID: hs.admin.ID, Name: "ci", Topic: "t", Publish: true})
	if err != nil {
		t.Fatal(err)
	}
	if rec := hs.do(http.MethodPost, "/t", "x", bearer(tok)); rec.Code != 200 {
		t.Fatalf("publish to its topic: %d", rec.Code)
	}
	assertError(t, hs.do(http.MethodPost, "/other", "x", bearer(tok)), 403, 40301)
	assertError(t, hs.do(http.MethodPost, "/brand-new", "x", bearer(tok)), 403, 40301)
	assertError(t, hs.do(http.MethodGet, "/t/json?poll=1", "", bearer(tok)), 403, 40301)
}

func TestCookiesAreIgnoredOnNtfyRoutes(t *testing.T) {
	hs := newHarness(t)
	hs.publish("t", "x", nil)
	sid, err := hs.h.auth.StartSession(context.Background(), hs.admin, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{httpsSessionCookie, plainSessionCookie} {
		rec := hs.do(http.MethodGet, "/t/json?poll=1", "", map[string]string{"Authorization": "", "Cookie": name + "=" + sid})
		assertError(t, rec, 403, 40301)
	}
}

// An admin may wait on a topic that does not exist yet.
func TestAdminWaitsForAMissingTopic(t *testing.T) {
	hs := newHarness(t)
	srv := hs.serve()
	s := hs.openStream(srv, "/later/json")
	if open := s.json(); open["event"] != "open" {
		t.Fatalf("open %v", open)
	}
	hs.publish("later", "first", nil)
	if m := s.json(); m["message"] != "first" {
		t.Fatalf("got %v", m)
	}
}

func TestCORSOnNtfyRoutes(t *testing.T) {
	hs := newHarness(t)
	for _, rec := range []interface {
		Header() http.Header
	}{
		hs.do(http.MethodPost, "/t", "x", map[string]string{"Origin": "https://elsewhere.example"}),
		hs.do(http.MethodPost, "/t", "x", map[string]string{"Authorization": ""}),
		hs.do(http.MethodGet, "/t/json?poll=1", "", nil),
		hs.do(http.MethodGet, "/v1/health", "", nil),
	} {
		if rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Errorf("headers %v", rec.Header())
		}
	}
	rec := hs.do(http.MethodOptions, "/t", "", map[string]string{"Origin": "https://elsewhere.example",
		"Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "authorization,x-title"})
	allow := strings.ToLower(rec.Header().Get("Access-Control-Allow-Headers"))
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(rec.Header().Get("Access-Control-Allow-Methods"), "POST") ||
		!strings.Contains(allow, "authorization") || !strings.Contains(allow, "x-title") || !strings.Contains(allow, "x-priority") || strings.Contains(allow, "*") {
		t.Fatalf("preflight: %d %v", rec.Code, rec.Header())
	}
	// /api/v1 is same-origin: no CORS answer.
	rec = hs.do(http.MethodOptions, "/api/v1/auth/login", "", map[string]string{"Origin": "https://elsewhere.example"})
	if rec.Header().Get("Access-Control-Allow-Origin") != "" || rec.Code != 404 {
		t.Fatalf("/api/v1 preflight: %d %v", rec.Code, rec.Header())
	}
}

func TestRequestLimit(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	for i := 1; i <= 60; i++ {
		if rec := hs.do(http.MethodPost, "/t", "x", noAuth); rec.Code != 403 {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	rec := hs.do(http.MethodPost, "/t", "x", noAuth)
	assertError(t, rec, 429, 42901)
	if rec.Header().Get("Retry-After") != "5" {
		t.Errorf("Retry-After %q, want 5", rec.Header().Get("Retry-After"))
	}
	if rec := hs.do(http.MethodGet, "/v1/health", "", noAuth); rec.Code != 200 {
		t.Fatal("health is not rate-limited")
	}
	if rec := hs.do(http.MethodPost, "/t", "x", nil); rec.Code != 200 {
		t.Fatalf("a signed-in user has their own bucket: %d", rec.Code)
	}
}

func TestFailedLoginLimit(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	for i := 1; i <= 10; i++ {
		assertError(t, hs.do(http.MethodPost, "/t", "x", basicAuth("admin", "wrong-password")), 401, 40101)
	}
	for _, h := range []map[string]string{basicAuth("admin", "wrong-password"), basicAuth("admin", "admin-password"), nil} {
		rec := hs.do(http.MethodPost, "/t", "x", h)
		assertError(t, rec, 429, 42909)
		if rec.Header().Get("Retry-After") != "600" {
			t.Errorf("Retry-After %q", rec.Header().Get("Retry-After"))
		}
	}
	if rec := hs.do(http.MethodGet, "/t/json?poll=1", "", noAuth); rec.Code != 403 {
		t.Fatalf("no credentials must not be limited: %d", rec.Code)
	}
}

// One bad script must not lock everyone out (docs/specs/T3.md, item 1):
// bad tokens pause token requests from the address, and nothing else.
func TestBadTokensDoNotBlockPasswords(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	bad := bearer("tk_" + strings.Repeat("x", 29))
	for i := 1; i <= 50; i++ {
		rec := hs.do(http.MethodPost, "/t", "x", bad)
		if i <= 10 {
			assertError(t, rec, 401, 40101)
			continue
		}
		assertError(t, rec, 429, 42909)
		if rec.Header().Get("Retry-After") != "600" {
			t.Fatalf("bad token %d: Retry-After %q", i, rec.Header().Get("Retry-After"))
		}
	}
	// Tokens from this address wait, the good ones too...
	assertError(t, hs.do(http.MethodPost, "/t", "x", nil), 429, 42909)
	// ...but a password does not: on the sign-in page, as Basic auth, and
	// as the current password for a change.
	session := cookie(hs.login("admin", "admin-password"))
	if rec := hs.do(http.MethodPost, "/t", "x", basicAuth("admin", "admin-password")); rec.Code != 200 {
		t.Fatalf("Basic auth after 50 bad tokens: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api(http.MethodPost, "/api/v1/auth/password", `{"current":"admin-password","new":"admin-password-2"}`, session); rec.Code != 200 {
		t.Fatalf("password change after 50 bad tokens: %d %s", rec.Code, rec.Body)
	}
	// Another address's tokens are not paused.
	req := httptest.NewRequest(http.MethodPost, "/t", strings.NewReader("x"))
	req.RemoteAddr = "198.51.100.9:4000"
	req.Header.Set("Authorization", "Bearer "+hs.adminToken)
	rec := httptest.NewRecorder()
	hs.mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("a token from another address: %d %s", rec.Code, rec.Body)
	}
}

// Wrong passwords count per address and user name: one account under
// attack does not block another one at the same address.
func TestPasswordLimitIsPerUserName(t *testing.T) {
	hs := newHarness(t, withLimits(ratelimit.DefaultConfig()))
	hs.member("ann", auth.NewUser{})
	for i := 1; i <= 10; i++ {
		assertError(t, hs.api(http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"wrong-password"}`, nil), 401, 40101)
	}
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"sign-in":    hs.api(http.MethodPost, "/api/v1/auth/login", `{"username":"Admin","password":"admin-password"}`, nil),
		"Basic auth": hs.do(http.MethodPost, "/t", "x", basicAuth("admin", "admin-password")),
	} {
		assertError(t, rec, 429, 42909)
		if rec.Header().Get("Retry-After") != "600" {
			t.Errorf("%s: Retry-After %q", name, rec.Header().Get("Retry-After"))
		}
	}
	// ann, at the same address, still signs in, both ways.
	hs.login("ann", "ann-password")
	if rec := hs.do(http.MethodGet, "/v1/account", "", basicAuth("ann", "ann-password")); rec.Code != 200 {
		t.Fatalf("ann's Basic auth: %d %s", rec.Code, rec.Body)
	}
	// As in ntfy (the golden run's TestAuthFailureLimit), the address's
	// tokens wait too once it has that many failures.
	assertError(t, hs.do(http.MethodPost, "/t", "x", nil), 429, 42909)
}

func TestSubscriptionAndTopicCreationLimits(t *testing.T) {
	cfg := noLimits()
	cfg.Disabled = false
	cfg.Anonymous.RequestBurst, cfg.Authenticated.RequestBurst = 0, 0
	cfg.Anonymous.Subscriptions, cfg.Authenticated.Subscriptions = 2, 2
	cfg.Authenticated.TopicBurst, cfg.Authenticated.TopicEvery = 2, time.Hour
	hs := newHarness(t, withLimits(cfg))
	srv := hs.serve()
	hs.openStream(srv, "/a/json").json()
	hs.openStream(srv, "/b/json").json()
	assertError(t, hs.do(http.MethodGet, "/c/json?poll=1", "", nil), 429, 42903)

	hs.publish("one", "x", nil)
	hs.publish("two", "x", nil)
	rec := hs.do(http.MethodPost, "/three", "x", nil)
	assertError(t, rec, 429, 42911)
	if rec.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	hs.publish("one", "existing topics are fine", nil)
}

func TestSenderAddressBehindProxy(t *testing.T) {
	hs := newHarness(t)
	senders := func() []string {
		plan, _ := hs.store.PlanReplay(context.Background(), store.MessageQuery{TopicIDs: []int64{1}, Since: store.Since{Kind: store.SinceAll}, Now: testNow.Unix()})
		var ips []string
		_ = hs.store.Replay(context.Background(), plan, func(m *store.Message) error { ips = append(ips, m.SenderIP); return nil })
		return ips
	}
	// httptest requests come from 192.0.2.1, which is not a trusted proxy:
	// the header is ignored.
	hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: ratelimit.PrivateRanges()})
	hs.publish("t", "x", map[string]string{"X-Forwarded-For": "198.51.100.4"})
	hs.setProxy(ratelimit.Proxy{Enabled: true, Trusted: append(ratelimit.DefaultTrusted(), netip.MustParsePrefix("192.0.2.0/24"))})
	hs.publish("t", "x", map[string]string{"X-Forwarded-For": "198.51.100.4"})
	if got := strings.Join(senders(), ","); got != "192.0.2.1,198.51.100.4" {
		t.Fatalf("sender_ip %q", got)
	}
}
