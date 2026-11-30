// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/homelabza/skirl/internal/ratelimit"
	"github.com/homelabza/skirl/internal/store"
)

// fakeLimiter counts as ratelimit.Limiter does, without the windows or the
// account: every failure per address (which refuses tokens), wrong
// passwords per address and name (which refuse that name's passwords).
// Each check is counted when it is reserved, and taken back when its
// Attempt says it was right or undecided.
type fakeLimiter struct {
	mu       sync.Mutex
	failures map[netip.Addr]int
	names    map[string]int // address and name
	max      int
	// right and undecided count the Attempts settled each way.
	right, undecided int
}

type fakeAttempt struct {
	f    *fakeLimiter
	addr netip.Addr
	name string // "" for a token
	done bool
}

func (a *fakeAttempt) settle(right bool) {
	f := a.f
	f.mu.Lock()
	defer f.mu.Unlock()
	if a.done {
		return
	}
	a.done = true
	f.failures[a.addr]--
	if a.name != "" {
		f.names[a.addr.String()+" "+a.name]--
	}
	if right {
		f.right++
	} else {
		f.undecided++
	}
}

func (a *fakeAttempt) Right()     { a.settle(true) }
func (a *fakeAttempt) Undecided() { a.settle(false) }

func (f *fakeLimiter) ReserveToken(a netip.Addr) (ratelimit.Attempt, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failures[a] >= f.max {
		return nil, time.Minute
	}
	f.failures[a]++
	return &fakeAttempt{f: f, addr: a}, 0
}

func (f *fakeLimiter) ReservePassword(a netip.Addr, name string) (ratelimit.Attempt, time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.names[a.String()+" "+name] >= f.max {
		return nil, time.Minute, false
	}
	f.failures[a]++
	f.names[a.String()+" "+name]++
	return &fakeAttempt{f: f, addr: a, name: name}, 0, false
}

type env struct {
	t      *testing.T
	path   string
	st     *store.SQLite
	svc    *Service
	lim    *fakeLimiter
	now    time.Time
	ws     int64
	admin  store.User
	member store.User
}

var addr = netip.MustParseAddr("192.0.2.7")

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "skirl.db")
	st, err := store.OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, _ := st.DefaultWorkspace(ctx)
	e := &env{t: t, path: path, st: st, lim: &fakeLimiter{failures: map[netip.Addr]int{}, names: map[string]int{}, max: 1000}, now: time.Unix(2_000_000_000, 0), ws: ws.ID}
	p := fastParams
	e.svc = NewService(Config{Store: st, WorkspaceID: ws.ID, Params: &p, Limits: e.lim, Now: func() time.Time { return e.now }})
	if e.admin, err = e.svc.CreateFirstAdmin(ctx, NewUser{Username: "Ops", Password: "admin-password"}); err != nil {
		t.Fatal(err)
	}
	if e.member, err = e.svc.CreateUser(ctx, NewUser{Username: "ann", Password: "member-password"}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) token(nt NewToken) string {
	e.t.Helper()
	secret, _, err := e.svc.CreateToken(context.Background(), nt)
	if err != nil {
		e.t.Fatal(err)
	}
	return secret
}

func (e *env) ntfy(header, query string) (Identity, error) {
	r := httptest.NewRequest(http.MethodGet, "/t/json"+query, nil)
	if header != "" {
		r.Header.Set("Authorization", header)
	}
	r.AddCookie(&http.Cookie{Name: "__Host-skirl_session", Value: "ignored"})
	return e.svc.Ntfy(context.Background(), r, addr)
}

func basic(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func authParam(enc *base64.Encoding, header string) string {
	return "?auth=" + url.QueryEscape(enc.EncodeToString([]byte(header)))
}

func TestNtfyAuthForms(t *testing.T) {
	e := newEnv(t)
	tok := e.token(NewToken{UserID: e.admin.ID, Name: "ci", Read: true, Publish: true})
	forms := map[string][2]string{
		"basic password":                  {basic("ops", "admin-password"), ""},
		"basic, username in capitals":     {basic("OPS", "admin-password"), ""},
		"bearer":                          {"Bearer " + tok, ""},
		"lowercase bearer":                {"bearer " + tok, ""},
		"basic, empty user, token":        {basic("", tok), ""},
		"auth param, raw url base64":      {"", authParam(base64.RawURLEncoding, "Bearer "+tok)},
		"auth param, std padded base64":   {"", authParam(base64.StdEncoding, basic("ops", "admin-password")+" ")},
		"auth param, basic password":      {"", authParam(base64.RawURLEncoding, basic("ops", "admin-password"))},
		"authorization param":             {"", strings.Replace(authParam(base64.RawURLEncoding, "Bearer "+tok), "auth=", "authorization=", 1)},
		"auth param wins over the header": {basic("ops", "wrong-password"), authParam(base64.RawURLEncoding, "Bearer "+tok)},
	}
	for name, f := range forms {
		id, err := e.ntfy(f[0], f[1])
		if err != nil || id.UserID() != e.admin.ID {
			t.Errorf("%s: identity %+v, err %v", name, id, err)
		}
	}
	// The std-alphabet case must really contain + or / to prove anything.
	if !strings.ContainsAny(base64.StdEncoding.EncodeToString([]byte("Bearer ~~~~~~")), "+/") {
		t.Fatal("test value has no + or /")
	}
	if _, err := e.ntfy("", authParam(base64.StdEncoding, "Bearer tk_~~~~~~")); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("std base64 with +: %v, want invalid credentials (decoded, token unknown)", err)
	}
}

func TestNtfyAnonymousAndInvalid(t *testing.T) {
	e := newEnv(t)
	for name, h := range map[string]string{"none": "", "digest scheme": "Digest abc", "bare basic": "Basic", "whitespace": "   ", "empty bearer (ntfy trims it)": "Bearer "} {
		if id, err := e.ntfy(h, ""); err != nil || !id.Anonymous() {
			t.Errorf("%s: %+v %v; want anonymous", name, id, err)
		}
	}
	// The session cookie is ignored on ntfy routes, even a valid one.
	sid, _ := e.svc.StartSession(context.Background(), e.admin, "ua", "ip")
	r := httptest.NewRequest(http.MethodGet, "/t/json", nil)
	r.AddCookie(&http.Cookie{Name: "__Host-skirl_session", Value: sid})
	r.AddCookie(&http.Cookie{Name: "skirl_session", Value: sid})
	if id, err := e.svc.Ntfy(context.Background(), r, addr); err != nil || !id.Anonymous() {
		t.Fatalf("cookie on an ntfy route: %+v %v", id, err)
	}

	expired := e.token(NewToken{UserID: e.member.ID, Name: "old", Read: true, ExpiresIn: time.Second})
	revoked, revokedTok, _ := e.svc.CreateToken(context.Background(), NewToken{UserID: e.member.ID, Name: "gone", Read: true})
	_ = e.st.RevokeToken(context.Background(), e.ws, revokedTok.ID, e.now.Unix())
	disabledTok := e.token(NewToken{UserID: e.member.ID, Name: "d", Read: true})
	e.now = e.now.Add(2 * time.Second)

	bad := map[string][2]string{
		"wrong password":      {basic("ops", "nope-nope"), ""},
		"unknown user":        {basic("nobody", "whatever-1"), ""},
		"invalid username":    {basic("Bad Name!", "whatever-1"), ""},
		"unknown token":       {"Bearer skl_" + strings.Repeat("a", 43), ""},
		"ntfy-style token":    {"Bearer tk_aaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ""},
		"expired token":       {"Bearer " + expired, ""},
		"revoked token":       {"Bearer " + revoked, ""},
		"malformed basic":     {"Basic !!!", ""},
		"basic without colon": {"Basic " + base64.StdEncoding.EncodeToString([]byte("ops")), ""},
		"undecodable param":   {"", "?auth=!!!notbase64"},
	}
	for name, f := range bad {
		before := e.lim.failures[addr]
		if _, err := e.ntfy(f[0], f[1]); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s: %v, want invalid credentials", name, err)
		}
		if e.lim.failures[addr] != before+1 {
			t.Errorf("%s: failure not counted", name)
		}
	}
	if _, err := e.svc.DisableUser(context.Background(), e.member.ID); err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]string{"disabled user's token": "Bearer " + disabledTok, "disabled user's password": basic("ann", "member-password")} {
		if _, err := e.ntfy(h, ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPasswordCacheAndRehash(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Login(ctx, "ops", "admin-password", addr); err != nil {
		t.Fatal(err)
	}
	if !e.svc.cache.check(e.admin.ID, e.admin.PasswordHash, "admin-password", e.now) {
		t.Fatal("successful login not cached")
	}
	if _, err := e.svc.Login(ctx, "ops", "wrong-password", addr); err == nil {
		t.Fatal("wrong password accepted")
	}
	// A password changed by another process (the CLI) stops the old one at once.
	other := NewService(Config{Store: e.st, WorkspaceID: e.ws, Params: &fastParams})
	if err := other.SetPassword(ctx, e.admin.ID, "new-password-1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Login(ctx, "ops", "admin-password", addr); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password after a change elsewhere: %v", err)
	}

	// Stronger parameters: the next good login upgrades the stored hash.
	stronger := fastParams
	stronger.Time = 2
	up := NewService(Config{Store: e.st, WorkspaceID: e.ws, Params: &stronger})
	if _, err := up.Login(ctx, "ops", "new-password-1", addr); err != nil {
		t.Fatal(err)
	}
	u, _ := e.st.UserByID(ctx, e.ws, e.admin.ID)
	if !strings.Contains(u.PasswordHash, ",t=2,") {
		t.Fatalf("hash not upgraded: %q", u.PasswordHash)
	}
	if _, err := up.Login(ctx, "ops", "new-password-1", addr); err != nil {
		t.Fatalf("login after the upgrade: %v", err)
	}
}

func TestSessions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	native := func(sid string) (Identity, bool) {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
		id, info, err := e.svc.Native(ctx, r, sid, addr)
		if err != nil {
			t.Fatal(err)
		}
		return id, info.Resend
	}
	start := e.now
	sid, err := e.svc.StartSession(ctx, e.member, strings.Repeat("u", 600), "192.0.2.7")
	if err != nil || len(sid) != 43 {
		t.Fatalf("session id %q %v", sid, err)
	}
	if id, resend := native(sid); id.UserID() != e.member.ID || resend || id.SessionHash != HashSessionID(sid) {
		t.Fatalf("fresh session: %+v resend=%v", id, resend)
	}
	// A browser session no longer slides (SEC2, AUTH5): it ends a fixed
	// time after sign-in however much it is used.
	e.now = e.now.Add(25 * time.Hour)
	if _, resend := native(sid); resend {
		t.Fatal("a browser session's cookie was sent again a day later: it slid")
	}
	ss, _, _ := e.st.SessionByHash(ctx, HashSessionID(sid))
	if ss.ExpiresAt != start.Add(SessionLifetime).Unix() || ss.Kind != store.SessionBrowser || len(ss.UserAgent) != 512 || !strings.HasSuffix(ss.UserAgent, "…") {
		t.Fatalf("after a day: %+v", ss)
	}
	// A long user agent is shortened at a character boundary (docs/specs/T3.md, D12).
	wide, err := e.svc.StartSession(ctx, e.member, "a"+strings.Repeat("é", 300), "192.0.2.7")
	if err != nil {
		t.Fatal(err)
	}
	if ws, _, _ := e.st.SessionByHash(ctx, HashSessionID(wide)); len(ws.UserAgent) > 512 || !utf8.ValidString(ws.UserAgent) || !strings.HasSuffix(ws.UserAgent, "é…") {
		t.Fatalf("user agent %d bytes, valid %v: %q", len(ws.UserAgent), utf8.ValidString(ws.UserAgent), ws.UserAgent[len(ws.UserAgent)-8:])
	}
	e.now = e.now.Add(SessionLifetime)
	if id, _ := native(sid); !id.Anonymous() {
		t.Fatal("expired session still valid")
	}
	if id, _ := native("not-a-session"); !id.Anonymous() || e.lim.failures[addr] != 0 {
		t.Fatal("unknown session must be anonymous and not counted")
	}

	// A password change ends the other sessions, keeping the current one.
	keep, _ := e.svc.StartSession(ctx, e.member, "", "")
	drop, _ := e.svc.StartSession(ctx, e.member, "", "")
	if err := e.svc.SetPassword(ctx, e.member.ID, "changed-password", HashSessionID(keep)); err != nil {
		t.Fatal(err)
	}
	if id, _ := native(keep); id.Anonymous() {
		t.Fatal("current session ended by a password change")
	}
	if id, _ := native(drop); !id.Anonymous() {
		t.Fatal("other session survived a password change")
	}

	// Bearer wins over the cookie on /api/v1.
	tok := e.token(NewToken{UserID: e.admin.ID, Name: "x", Read: true, Publish: true})
	r := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	if id, _, err := e.svc.Native(ctx, r, keep, addr); err != nil || id.UserID() != e.admin.ID || id.Token == nil {
		t.Fatalf("bearer on /api/v1: %+v %v", id, err)
	}
	r.Header.Set("Authorization", basic("ops", "admin-password"))
	if id, _, err := e.svc.Native(ctx, r, "", addr); err != nil || !id.Anonymous() {
		t.Fatalf("basic auth on /api/v1 must be ignored: %+v %v", id, err)
	}
}

func TestTokenShapeAndLastUsed(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	secret, tok, err := e.svc.CreateToken(ctx, NewToken{UserID: e.admin.ID, Name: "ci", Publish: true})
	if err != nil {
		t.Fatal(err)
	}
	// ntfy's format: tk_ and 29 of [a-z0-9]; only a mask is kept.
	if !regexp.MustCompile(`^tk_[a-z0-9]{29}$`).MatchString(secret) || !LooksLikeToken(secret) ||
		tok.DisplayPrefix != "tk_••••••••"+secret[28:] || DisplayToken(tok.DisplayPrefix) != tok.DisplayPrefix ||
		tok.Hash != HashToken(secret) || strings.Contains(tok.Hash, secret) || strings.Contains(tok.DisplayPrefix, secret[3:28]) {
		t.Fatalf("token %q stored as %+v", secret, tok)
	}
	for _, bad := range []string{"", "skl_short", "tk_" + strings.Repeat("a", 28), "tk_" + strings.Repeat("a", 30),
		"tk_" + strings.Repeat("A", 29), "tk_" + strings.Repeat("-", 29), "skl_" + strings.Repeat("-", 43), "TK_" + strings.Repeat("a", 29)} {
		if LooksLikeToken(bad) {
			t.Errorf("LooksLikeToken(%q)", bad)
		}
	}
	// Tokens made before M6a (skl_ and 43 base62) keep working.
	legacy := "skl_" + strings.Repeat("Ab3", 14) + "Z"
	old := store.Token{WorkspaceID: e.ws, UserID: e.admin.ID, Name: "old", CanPublish: true, CanRead: true,
		Hash: HashToken(legacy), DisplayPrefix: legacy[4:12], CreatedAt: 1}
	if err := e.st.CreateToken(ctx, &old, MaxTokensPerUser); err != nil {
		t.Fatal(err)
	}
	if !LooksLikeToken(legacy) || DisplayToken(old.DisplayPrefix) != "skl_Ab3Ab3Ab…" {
		t.Fatalf("legacy token shape: %v %q", LooksLikeToken(legacy), DisplayToken(old.DisplayPrefix))
	}
	if id, err := e.ntfy("Bearer "+legacy, ""); err != nil || id.UserID() != e.admin.ID {
		t.Fatalf("legacy token: %+v %v", id, err)
	}
	use := func() int64 {
		if _, err := e.ntfy("Bearer "+secret, ""); err != nil {
			t.Fatal(err)
		}
		got, _ := e.st.TokenByID(ctx, e.ws, tok.ID)
		return got.LastUsedAt
	}
	first := use()
	e.now = e.now.Add(30 * time.Second)
	if use() != first {
		t.Fatal("last_used_at written twice within a minute")
	}
	e.now = e.now.Add(31 * time.Second)
	if use() != e.now.Unix() {
		t.Fatal("last_used_at not updated after a minute")
	}

	for name, nt := range map[string]NewToken{
		"no rights":     {UserID: e.admin.ID, Name: "x"},
		"no name":       {UserID: e.admin.ID, Read: true},
		"negative time": {UserID: e.admin.ID, Name: "x", Read: true, ExpiresIn: -time.Second},
	} {
		if _, _, err := e.svc.CreateToken(ctx, nt); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, err := e.svc.CreateToken(ctx, NewToken{UserID: e.admin.ID, Name: "x", Read: true, Topic: "missing"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("scope to a missing topic: %v", err)
	}
}

func TestUserValidation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for name, nu := range map[string]NewUser{
		"short password": {Username: "x", Password: "short"},
		"bad username":   {Username: "-x", Password: "long-enough"},
		"long username":  {Username: strings.Repeat("a", 65), Password: "long-enough"},
		"bad role":       {Username: "x", Password: "long-enough", Role: "root"},
		"long display":   {Username: "x", Password: "long-enough", DisplayName: strings.Repeat("d", 129)},
	} {
		if _, err := e.svc.CreateUser(ctx, nu); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := e.svc.CreateUser(ctx, NewUser{Username: "ANN", Password: "long-enough"}); !errors.Is(err, store.ErrConflict) {
		t.Errorf("duplicate (case-insensitive) username: %v", err)
	}
	if _, err := e.svc.CreateFirstAdmin(ctx, NewUser{Username: "late", Password: "long-enough"}); !errors.Is(err, store.ErrConflict) {
		t.Errorf("second first admin: %v", err)
	}
	u, err := e.svc.CreateUser(ctx, NewUser{Username: "a.b_c-1", Password: "long-enough", NoTopicCreation: true})
	if err != nil || u.Username != "a.b_c-1" || u.CanCreateTopics || u.Role != store.RoleMember {
		t.Fatalf("CreateUser = %+v, %v", u, err)
	}
}

func TestTopicAccessThroughTheStore(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	adminID := Identity{User: &e.admin}
	memberID := Identity{User: &e.member}

	// The member creates "theirs" by publishing; the admin creates "ops-only".
	if _, exists, err := e.svc.PublishTarget(ctx, memberID, "theirs"); err != nil || exists {
		t.Fatalf("member may create: exists=%v err=%v", exists, err)
	}
	theirs, err := e.svc.CreateTopic(ctx, memberID, "theirs")
	if err != nil || theirs.CreatedBy != e.member.ID || theirs.Visibility != store.VisibilityPrivate {
		t.Fatalf("created %+v, %v", theirs, err)
	}
	opsOnly, _ := e.svc.CreateTopic(ctx, adminID, "ops-only")

	if _, _, err := e.svc.PublishTarget(ctx, memberID, "Theirs"); err != nil {
		t.Errorf("creator cannot publish to their topic: %v", err)
	}
	if _, _, err := e.svc.ReadTopic(ctx, memberID, "theirs"); err != nil {
		t.Errorf("creator cannot read their topic: %v", err)
	}
	if _, _, err := e.svc.ReadTopic(ctx, memberID, "ops-only"); !errors.Is(err, ErrForbidden) {
		t.Errorf("member reads admin's topic: %v", err)
	}
	if _, _, err := e.svc.ReadTopic(ctx, memberID, "nothing-here"); !errors.Is(err, ErrForbidden) {
		t.Errorf("member reads a missing topic: %v", err)
	}
	if _, exists, err := e.svc.ReadTopic(ctx, adminID, "nothing-here"); err != nil || exists {
		t.Errorf("admin waits for a missing topic: exists=%v err=%v", exists, err)
	}
	if _, _, err := e.svc.PublishTarget(ctx, Identity{}, "nothing-here"); !errors.Is(err, ErrForbidden) {
		t.Errorf("anonymous may create: %v", err)
	}
	if _, err := e.svc.CreateTopic(ctx, Identity{}, "nothing-here"); !errors.Is(err, ErrForbidden) {
		t.Errorf("anonymous created a topic: %v", err)
	}

	pub := store.VisibilityPublicRead
	_, _ = e.st.UpdateTopic(ctx, e.ws, opsOnly.ID, store.TopicChange{Visibility: &pub})
	if _, _, err := e.svc.ReadTopic(ctx, Identity{}, "ops-only"); err != nil {
		t.Errorf("anonymous read of a public_read topic: %v", err)
	}
	if _, _, err := e.svc.PublishTarget(ctx, Identity{}, "ops-only"); !errors.Is(err, ErrForbidden) {
		t.Errorf("anonymous publish to a public_read topic: %v", err)
	}
	if _, g, err := e.svc.UsableTopic(ctx, memberID, "ops-only"); err != nil || !g.CanRead || g.CanPublish {
		t.Errorf("UsableTopic(member, public_read) = %+v %v", g, err)
	}
	if _, _, err := e.svc.UsableTopic(ctx, adminID, "nothing-here"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("UsableTopic(admin, missing) = %v", err)
	}

	// A topic-scoped token cannot create topics.
	secret := e.token(NewToken{UserID: e.admin.ID, Name: "scoped", Topic: "ops-only", Publish: true})
	r := httptest.NewRequest(http.MethodPost, "/x", nil)
	r.Header.Set("Authorization", "Bearer "+secret)
	tokID, _ := e.svc.Ntfy(ctx, r, addr)
	if _, _, err := e.svc.PublishTarget(ctx, tokID, "brand-new"); !errors.Is(err, ErrForbidden) {
		t.Errorf("scoped token creates: %v", err)
	}
	if _, _, err := e.svc.PublishTarget(ctx, tokID, "ops-only"); err != nil {
		t.Errorf("scoped token on its topic: %v", err)
	}
	if tokID.Admin() || tokID.Unrestricted() {
		t.Error("a scoped admin token must not count as an admin for admin operations")
	}
}
