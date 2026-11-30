// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

// captured reads an answer ntfy v2.38.2 gave (testdata/ntfy, tokens
// redacted).
func captured(t *testing.T, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "ntfy", name))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// sameShape fails unless got has want's keys with values of the same
// JSON type, recursively for objects, and no others. The keys listed in
// differs are known differences (docs/ntfy-compat.md), either way.
func sameShape(t *testing.T, what string, got, want map[string]any, differs ...string) {
	t.Helper()
	for k, wv := range want {
		if slices.Contains(differs, k) {
			continue
		}
		gv, ok := got[k]
		if !ok {
			t.Errorf("%s: no %q (ntfy sends %v)", what, k, wv)
			continue
		}
		switch w := wv.(type) {
		case map[string]any:
			g, ok := gv.(map[string]any)
			if !ok {
				t.Errorf("%s.%s: %T, ntfy sends an object", what, k, gv)
				continue
			}
			sameShape(t, what+"."+k, g, w)
		default:
			if jsonType(gv) != jsonType(wv) {
				t.Errorf("%s.%s: %s, ntfy sends %s", what, k, jsonType(gv), jsonType(wv))
			}
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok && k != "tokens" && !slices.Contains(differs, k) {
			t.Errorf("%s: %q, which ntfy does not send", what, k)
		}
	}
}

func jsonType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "bool"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "null"
}

var ntfyToken = regexp.MustCompile(`^tk_[a-z0-9]{29}$`)

func TestAccountAnswersLikeNtfy(t *testing.T) {
	hs := newHarness(t)
	hs.member("ann", auth.NewUser{})
	ann := basicAuth("ann", "ann-password")

	anon := decode(t, hs.do(http.MethodGet, "/v1/account", "", map[string]string{"Authorization": ""}).Body.Bytes())
	sameShape(t, "anonymous", anon, captured(t, "account-anonymous.json"))
	if anon["username"] != "*" || anon["role"] != "anonymous" {
		t.Fatalf("anonymous %v", anon)
	}
	// Seventeen thousand two hundred and eighty a day, as ntfy's default.
	if anon["limits"].(map[string]any)["messages"] != float64(17280) {
		t.Errorf("anonymous message limit %v", anon["limits"])
	}

	user := decode(t, hs.do(http.MethodGet, "/v1/account", "", ann).Body.Bytes())
	sameShape(t, "user", user, captured(t, "account-user.json"), "sync_topic", "tokens")
	if user["username"] != "ann" || user["role"] != "user" {
		t.Fatalf("user %v", user)
	}
	admin := decode(t, hs.do(http.MethodGet, "/v1/account", "", basicAuth("admin", "admin-password")).Body.Bytes())
	sameShape(t, "admin", admin, captured(t, "account-admin.json"), "sync_topic")
	if admin["role"] != "admin" {
		t.Fatalf("admin %v", admin)
	}

	// Cookies never count here: a session alone is anonymous.
	if got := decode(t, hs.api(http.MethodGet, "/v1/account", "", hs.adminSession()).Body.Bytes()); got["username"] != "*" {
		t.Fatalf("a session cookie signed in on an ntfy route: %v", got)
	}

	wrong := hs.do(http.MethodGet, "/v1/account", "", basicAuth("ann", "nope"))
	assertError(t, wrong, 401, 40101)
	if w := captured(t, "account-wrong-password.json"); decode(t, wrong.Body.Bytes())["error"] != w["error"] {
		t.Errorf("wrong password: %s, ntfy %v", wrong.Body, w)
	}
}

// What Home Assistant's integration does (aiontfy 0.8.6): sign in with a
// password, make a token "Home Assistant" that never expires, then use it.
func TestAccountTokenLifecycle(t *testing.T) {
	hs := newHarness(t)
	annUser, scoped := hs.member("ann", auth.NewUser{})
	ann := basicAuth("ann", "ann-password")
	hs.publish("ops", "creates the topic", nil)
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "ops").ID, annUser.ID, store.Grant{CanRead: true, CanPublish: true})

	rec := hs.do(http.MethodPost, "/v1/account/token", `{"label":"Home Assistant","expires":0}`, ann)
	created := decode(t, rec.Body.Bytes())
	sameShape(t, "create", created, captured(t, "token-create-no-expiry.json"))
	secret, _ := created["token"].(string)
	if rec.Code != 200 || !ntfyToken.MatchString(secret) || created["label"] != "Home Assistant" || created["expires"] != nil {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if r := hs.do(http.MethodPost, "/ops", "from Home Assistant", bearer(secret)); r.Code != 200 {
		t.Fatalf("publish with it: %d %s", r.Code, r.Body)
	}
	// It is ann's, unscoped, and listed like any other token.
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/tokens", "", hs.session("ann")).Body.String())
	var found bool
	for _, tk := range list {
		if tk["name"] == "Home Assistant" && tk["topic"] == nil && tk["can_read"] == true && tk["can_publish"] == true && tk["expires_at"] == nil {
			found = true
		}
	}
	if !found {
		t.Fatalf("not in ann's token list: %v", list)
	}
	// The account lists it, masked.
	acct := decode(t, hs.do(http.MethodGet, "/v1/account", "", bearer(secret)).Body.Bytes())
	toks, _ := acct["tokens"].([]any)
	if len(toks) == 0 || strings.Contains(fmtJSON(acct), secret) || !strings.Contains(fmtJSON(acct), "tk_••••••••"+secret[28:]) {
		t.Fatalf("account tokens %v", acct["tokens"])
	}

	// No body: 72 hours, as in ntfy; no label: ntfy's wording of Skirl's.
	def := decode(t, hs.do(http.MethodPost, "/v1/account/token", "", ann).Body.Bytes())
	sameShape(t, "create (default)", def, captured(t, "token-create-default.json"), "label")
	if def["expires"] != float64(testNow.Unix()+72*3600) || def["label"] != "Created by an ntfy client" {
		t.Fatalf("default expiry %v", def["expires"])
	}
	assertError(t, hs.do(http.MethodPost, "/v1/account/token", `{"expires":1}`, ann), 400, 40074)

	// Rename it, then let it expire in an hour; with no fields, 72 h on.
	patch := decode(t, hs.do(http.MethodPatch, "/v1/account/token", `{"token":"`+secret+`","label":"renamed"}`, ann).Body.Bytes())
	// Skirl does not record where a token was last used from.
	sameShape(t, "patch", patch, captured(t, "token-patch.json"), "last_origin")
	if patch["label"] != "renamed" || patch["expires"] != nil {
		t.Fatalf("patch %v", patch)
	}
	hour := testNow.Unix() + 3600
	if p := decode(t, hs.do(http.MethodPatch, "/v1/account/token", `{"token":"`+secret+`","expires":`+num(hour)+`}`, ann).Body.Bytes()); p["expires"] != float64(hour) {
		t.Fatalf("expires %v", p)
	}
	if p := decode(t, hs.do(http.MethodPatch, "/v1/account/token", `{"token":"`+secret+`"}`, ann).Body.Bytes()); p["expires"] != float64(testNow.Unix()+72*3600) {
		t.Fatalf("extend %v", p)
	}
	assertError(t, hs.do(http.MethodPatch, "/v1/account/token", `{"label":"x"}`, ann), 400, 40023)
	assertError(t, hs.do(http.MethodPatch, "/v1/account/token", `{"token":"tk_aaaaaaaaaaaaaaaaaaaaaaaaaaaaa","label":"x"}`, ann), 404, 40490)

	// Someone else cannot touch it.
	hs.member("bob", auth.NewUser{})
	assertError(t, hs.do(http.MethodDelete, "/v1/account/token", "", map[string]string{"Authorization": basicAuth("bob", "bob-password")["Authorization"], "X-Token": secret}), 404, 40490)

	// Delete it: {"success":true}, as ntfy, and it no longer works.
	del := hs.do(http.MethodDelete, "/v1/account/token", "", map[string]string{"Authorization": ann["Authorization"], "X-Token": secret})
	if del.Code != 200 || !mapsEqual(decode(t, del.Body.Bytes()), captured(t, "token-delete.json")) {
		t.Fatalf("delete: %d %s", del.Code, del.Body)
	}
	assertError(t, hs.do(http.MethodPost, "/ops", "x", bearer(secret)), 401, 40101)

	// Signed out: no tokens to be had. With a token: see
	// TestAccountTokensNeedAPassword.
	assertError(t, hs.do(http.MethodPost, "/v1/account/token", "{}", map[string]string{"Authorization": ""}), 401, 40101)
	assertError(t, hs.do(http.MethodPost, "/v1/account/token", `{"label":"via token"}`, bearer(scoped)), 403, 40301)
}

// A token can never create or extend tokens (the M2 rule), full rights or
// not, however it is sent; ntfy lets one. Revoking stays open to a
// full-rights token.
func TestAccountTokensNeedAPassword(t *testing.T) {
	hs := newHarness(t)
	annUser, full := hs.member("ann", auth.NewUser{})
	ann := basicAuth("ann", "ann-password")
	hs.publish("ops", "creates the topic", nil)
	narrow, _, err := hs.h.auth.CreateToken(t.Context(), auth.NewToken{UserID: annUser.ID, Name: "ops only", Topic: "ops", Publish: true})
	if err != nil {
		t.Fatal(err)
	}
	other := decode(t, hs.do(http.MethodPost, "/v1/account/token", `{"label":"other"}`, ann).Body.Bytes())["token"].(string)
	countTokens := func() int {
		n := 0
		for _, tk := range decodeList(t, hs.api(http.MethodGet, "/api/v1/tokens", "", hs.session("ann")).Body.String()) {
			if tk["revoked_at"] == nil {
				n++
			}
		}
		return n
	}
	before := countTokens()

	forms := map[string]func(tok string) (path string, h map[string]string){
		"bearer":            func(tok string) (string, map[string]string) { return "/v1/account/token", bearer(tok) },
		"basic, empty user": func(tok string) (string, map[string]string) { return "/v1/account/token", basicAuth("", tok) },
		"?auth=": func(tok string) (string, map[string]string) {
			return "/v1/account/token?auth=" + base64.RawURLEncoding.EncodeToString([]byte("Bearer "+tok)), map[string]string{"Authorization": ""}
		},
	}
	for name, form := range forms {
		for tokName, tok := range map[string]string{"full": full, "narrow": narrow} {
			path, h := form(tok)
			for _, req := range []struct{ method, body string }{
				{http.MethodPost, `{"label":"minted"}`},
				{http.MethodPost, ""},
				{http.MethodPatch, `{"token":"` + other + `","label":"renamed","expires":0}`},
				{http.MethodPatch, ""}, // extend the token it came with
			} {
				rec := hs.do(req.method, path, req.body, h)
				assertError(t, rec, 403, 40301)
				if body := decode(t, rec.Body.Bytes()); body["http"] != float64(403) || body["error"] != "forbidden" {
					t.Errorf("%s %s token, %s: not ntfy's error shape: %s", name, tokName, req.method, rec.Body)
				}
			}
		}
	}
	if n := countTokens(); n != before {
		t.Fatalf("a token made tokens: %d, was %d", n, before)
	}
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/tokens", "", hs.session("ann")).Body.String())
	for _, tk := range list {
		if tk["name"] == "renamed" || (tk["name"] == "other" && tk["expires_at"] == nil) {
			t.Fatalf("a token changed a token: %v", tk)
		}
	}

	// A password still does all three; GET /v1/account works with a token.
	if r := hs.do(http.MethodPost, "/v1/account/token", `{"label":"by password"}`, ann); r.Code != 200 {
		t.Fatalf("password create: %d %s", r.Code, r.Body)
	}
	if r := hs.do(http.MethodPatch, "/v1/account/token", `{"token":"`+other+`","label":"renamed"}`, ann); r.Code != 200 {
		t.Fatalf("password patch: %d %s", r.Code, r.Body)
	}
	if r := hs.do(http.MethodGet, "/v1/account", "", bearer(full)); r.Code != 200 {
		t.Fatalf("account with a token: %d", r.Code)
	}

	// Revoking: a full-rights token may revoke another, and itself; a
	// narrowed one may not.
	assertError(t, hs.do(http.MethodDelete, "/v1/account/token", "", map[string]string{"Authorization": "Bearer " + narrow, "X-Token": other}), 403, 40301)
	if r := hs.do(http.MethodDelete, "/v1/account/token", "", map[string]string{"Authorization": "Bearer " + full, "X-Token": other}); r.Code != 200 {
		t.Fatalf("revoke another with a token: %d %s", r.Code, r.Body)
	}
	assertError(t, hs.do(http.MethodPost, "/ops", "x", bearer(other)), 401, 40101)
	if r := hs.do(http.MethodDelete, "/v1/account/token", "", bearer(full)); r.Code != 200 {
		t.Fatalf("revoke itself: %d %s", r.Code, r.Body)
	}
	assertError(t, hs.do(http.MethodGet, "/v1/account", "", bearer(full)), 401, 40101)
}

func TestAccountTokensCountAgainstTheCap(t *testing.T) {
	hs := newHarness(t)
	ann, _ := hs.member("ann", auth.NewUser{})
	for i := 1; i < auth.MaxTokensPerUser; i++ { // member() made one
		if _, _, err := hs.h.auth.CreateToken(t.Context(), auth.NewToken{UserID: ann.ID, Name: "t" + num(int64(i)), Read: true}); err != nil {
			t.Fatal(err)
		}
	}
	assertError(t, hs.do(http.MethodPost, "/v1/account/token", "{}", basicAuth("ann", "ann-password")), 409, 40992)
}

func TestTopicAuth(t *testing.T) {
	hs := newHarness(t)
	ann, _ := hs.member("ann", auth.NewUser{})
	hs.publish("probe", "x", nil)
	hs.publish("other", "x", nil)
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "probe").ID, ann.ID, store.Grant{CanRead: true})
	a := basicAuth("ann", "ann-password")

	ok := hs.do(http.MethodGet, "/probe/auth", "", a)
	if ok.Code != 200 || !mapsEqual(decode(t, ok.Body.Bytes()), captured(t, "topic-auth-ok.json")) {
		t.Fatalf("ok: %d %s", ok.Code, ok.Body)
	}
	for _, path := range []string{"/other/auth", "/probe,other/auth", "/nope/auth"} {
		rec := hs.do(http.MethodGet, path, "", a)
		assertError(t, rec, 403, 40301)
		if decode(t, rec.Body.Bytes())["error"] != captured(t, "topic-auth-forbidden.json")["error"] {
			t.Errorf("%s: %s", path, rec.Body)
		}
	}
	assertError(t, hs.do(http.MethodGet, "/probe/auth", "", map[string]string{"Authorization": ""}), 403, 40301)
	assertError(t, hs.do(http.MethodGet, "/probe/auth", "", basicAuth("ann", "nope")), 401, 40101)
	assertError(t, hs.do(http.MethodGet, "/bad%20name/auth", "", a), 400, 40009)
}

func fmtJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func mapsEqual(a, b map[string]any) bool { return fmtJSON(a) == fmtJSON(b) }

func num(n int64) string { return strconv.FormatInt(n, 10) }

func TestVersion(t *testing.T) {
	hs := newHarness(t, withBuild(BuildInfo{Version: "1.2.3", Commit: "abc", Date: "2026-11-25T00:00:00Z"}))
	rec := hs.do(http.MethodGet, "/v1/version", "", bearer(hs.adminToken))
	if rec.Code != 200 || rec.Body.String() != `{"version":"1.2.3","commit":"abc","date":"2026-11-25T00:00:00Z"}`+"\n" {
		t.Fatalf("admin: %d %s", rec.Code, rec.Body)
	}
	_, tok := hs.member("ann", auth.NewUser{})
	assertError(t, hs.do(http.MethodGet, "/v1/version", "", bearer(tok)), 401, 40101)
	assertError(t, hs.do(http.MethodGet, "/v1/version", "", map[string]string{"Authorization": ""}), 401, 40101)
	// Other /v1 paths: ntfy's JSON 404, not the web app.
	for _, accept := range []string{"*/*", "text/html"} {
		assertError(t, hs.do(http.MethodGet, "/v1/stats", "", map[string]string{"Accept": accept}), 404, 40401)
	}
}
