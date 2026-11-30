// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
	"github.com/homelabza/skirl/internal/store"
)

func decodeList(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("not a JSON list: %q", body)
	}
	return out
}

func TestUsersAPI(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	hs.member("ann", auth.NewUser{})
	assertError(t, hs.api(http.MethodGet, "/api/v1/users", "", nil), 401, 40101)
	assertError(t, hs.api(http.MethodGet, "/api/v1/users", "", hs.session("ann")), 403, 40301)

	rec := hs.api(http.MethodPost, "/api/v1/users", `{"username":"Bob","password":"bob-password","role":"member","can_create_topics":false}`, admin)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	bob := decode(t, rec.Body.Bytes())
	if bob["username"] != "bob" || bob["can_create_topics"] != false || bob["role"] != "member" || bob["disabled"] != false {
		t.Fatalf("created %v", bob)
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Fatal("the password hash left the server")
	}
	bobPath := "/api/v1/users/" + strconv.Itoa(int(bob["id"].(float64)))
	assertError(t, hs.api(http.MethodPost, "/api/v1/users", `{"username":"bob","password":"bob-password"}`, admin), 409, 40901)
	assertError(t, hs.api(http.MethodPost, "/api/v1/users", `{"username":"x","password":"bob-password","role":"root"}`, admin), 400, 40092)
	if list := decodeList(t, hs.api(http.MethodGet, "/api/v1/users", "", admin).Body.String()); len(list) != 3 {
		t.Fatalf("list: %v", list)
	}
	if rec := hs.api(http.MethodGet, bobPath, "", admin); rec.Code != 200 || decode(t, rec.Body.Bytes())["username"] != "bob" {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/users/999", "", admin), 404, 40490)

	rec = hs.api(http.MethodPatch, bobPath, `{"display_name":"Bob B","role":"admin","disabled":true,"password":"new-bob-pass"}`, admin)
	if u := decode(t, rec.Body.Bytes()); rec.Code != 200 || u["display_name"] != "Bob B" || u["role"] != "admin" || u["disabled"] != true {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/auth/login", `{"username":"bob","password":"new-bob-pass"}`, nil), 401, 40101) // disabled
	hs.api(http.MethodPatch, bobPath, `{"disabled":false}`, admin)
	hs.login("bob", "new-bob-pass")
	assertError(t, hs.api(http.MethodPatch, bobPath, `{"password":"short"}`, admin), 400, 40091)

	if rec := hs.api(http.MethodDelete, bobPath, "", admin); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.api(http.MethodDelete, bobPath, "", admin), 404, 40490)
}

func TestLastAdminCannotBeRemoved(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	self := "/api/v1/users/" + strconv.FormatInt(hs.admin.ID, 10)
	assertError(t, hs.api(http.MethodDelete, self, "", admin), 409, 40991)
	assertError(t, hs.api(http.MethodPatch, self, `{"role":"member"}`, admin), 409, 40991)
	assertError(t, hs.api(http.MethodPatch, self, `{"disabled":true}`, admin), 409, 40991)
	hs.member("second", auth.NewUser{Role: store.RoleAdmin})
	if rec := hs.api(http.MethodPatch, self, `{"role":"member"}`, admin); rec.Code != 200 {
		t.Fatalf("demote with another admin: %d %s", rec.Code, rec.Body)
	}
	// The demoted caller's session no longer has admin rights.
	assertError(t, hs.api(http.MethodGet, "/api/v1/users", "", admin), 403, 40301)
}

func TestTopicsAPI(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	ann, annTok := hs.member("ann", auth.NewUser{})
	hs.publish("ops", "x", nil)
	hs.publish("shared", "x", nil)
	hs.publish("news", "x", nil)
	hs.setVisibility("news", store.VisibilityPublicRead)
	if err := hs.store.SetGrant(t.Context(), mustTopic(t, hs, "shared").ID, ann.ID, store.Grant{CanPublish: true}); err != nil {
		t.Fatal(err)
	}

	for name, who := range map[string]map[string]string{"admin session": admin, "admin token": bearer(hs.adminToken)} {
		if all := decodeList(t, hs.api(http.MethodGet, "/api/v1/topics", "", who).Body.String()); len(all) != 3 {
			t.Fatalf("%s: list %v", name, all)
		}
	}
	readOnly, _, _ := hs.h.auth.CreateToken(t.Context(), auth.NewToken{UserID: hs.admin.ID, Name: "ro", Read: true})
	if n := len(decodeList(t, hs.api(http.MethodGet, "/api/v1/topics", "", bearer(readOnly)).Body.String())); n != 3 {
		t.Fatalf("an admin's read-only token lists %d topics, want all 3 (readable)", n)
	}
	// Tokens keep GET /topics; the member's lists what they can use.
	mine := decodeList(t, hs.api(http.MethodGet, "/api/v1/topics", "", bearer(annTok)).Body.String())
	if len(mine) != 2 || mine[0]["name"] != "news" || mine[0]["can_read"] != true || mine[0]["can_publish"] != false ||
		mine[1]["name"] != "shared" || mine[1]["can_read"] != false || mine[1]["can_publish"] != true {
		t.Fatalf("member list: %v", mine)
	}
	// No access and no such topic look the same to a member.
	a := hs.api(http.MethodGet, "/api/v1/topics/ops", "", bearer(annTok))
	b := hs.api(http.MethodGet, "/api/v1/topics/nope", "", bearer(annTok))
	if a.Code != 403 || a.Body.String() != b.Body.String() || a.Code != b.Code {
		t.Fatalf("ops: %d %s / nope: %d %s", a.Code, a.Body, b.Code, b.Body)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/topics/nope", "", admin), 404, 40490)

	rec := hs.api(http.MethodPatch, "/api/v1/topics/OPS", `{"visibility":"public_write","retention_days":7,"display_name":"Ops alerts"}`, admin)
	if got := decode(t, rec.Body.Bytes()); rec.Code != 200 || got["visibility"] != "public_write" || got["retention_days"] != float64(7) ||
		got["display_name"] != "Ops alerts" || got["created_by"] != "admin" {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/ops", `{"visibility":"everyone"}`, admin), 400, 40096)
	assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/ops", `{"retention_days":0}`, admin), 400, 40097)
	assertError(t, hs.api(http.MethodPatch, "/api/v1/topics/ops", `{"visibility":"public"}`, hs.session("ann")), 403, 40301)
	if rec := hs.do(http.MethodPost, "/ops", "anyone may write now", noAuth); rec.Code != 200 {
		t.Fatalf("anonymous publish after public_write: %d", rec.Code)
	}

	rec = hs.api(http.MethodPut, "/api/v1/topics/ops/access/ANN", `{"can_read":true,"can_publish":false}`, admin)
	got := decode(t, rec.Body.Bytes())
	access, _ := got["access"].([]any)
	if rec.Code != 200 || len(access) != 2 { // the creator's grant and ann's
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}
	if r := hs.do(http.MethodGet, "/ops/json?poll=1", "", bearer(annTok)); r.Code != 200 {
		t.Fatalf("ann reads after the grant: %d", r.Code)
	}
	assertError(t, hs.api(http.MethodPut, "/api/v1/topics/ops/access/ann", `{"can_read":false,"can_publish":false}`, admin), 400, 40094)
	assertError(t, hs.api(http.MethodPut, "/api/v1/topics/ops/access/nobody", `{"can_read":true}`, admin), 404, 40490)
	if rec := hs.api(http.MethodDelete, "/api/v1/topics/ops/access/ann", "", admin); rec.Code != 204 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	assertError(t, hs.api(http.MethodDelete, "/api/v1/topics/ops/access/ann", "", admin), 404, 40490)
	assertError(t, hs.do(http.MethodGet, "/ops/json?poll=1", "", bearer(annTok)), 403, 40301)
}

func mustTopic(t *testing.T, hs *harness, name string) store.Topic {
	t.Helper()
	tp, err := hs.store.TopicByName(t.Context(), hs.ws, name)
	if err != nil {
		t.Fatal(err)
	}
	return tp
}

func TestTokensAPI(t *testing.T) {
	hs := newHarness(t)
	admin := hs.adminSession()
	ann, _ := hs.member("ann", auth.NewUser{})
	annSess := hs.session("ann")
	hs.publish("secret", "x", nil)
	hs.publish("t", "x", nil)
	_ = hs.store.SetGrant(t.Context(), mustTopic(t, hs, "t").ID, ann.ID, store.Grant{CanRead: true, CanPublish: true})

	rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"ci","topic":"t","can_publish":true,"expires_in":"30d"}`, annSess)
	created := decode(t, rec.Body.Bytes())
	secret, _ := created["token"].(string)
	if rec.Code != 201 || !auth.LooksLikeToken(secret) || created["topic"] != "t" || created["can_read"] != false ||
		created["expires_at"] != float64(testNow.Unix()+30*86400) || created["prefix"] != "tk_••••••••"+secret[28:] || created["user"] != "ann" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if r := hs.do(http.MethodPost, "/t", "via the new token", bearer(secret)); r.Code != 200 {
		t.Fatalf("using it: %d", r.Code)
	}
	list := hs.api(http.MethodGet, "/api/v1/tokens", "", annSess)
	if strings.Contains(list.Body.String(), secret) || len(decodeList(t, list.Body.String())) != 2 {
		t.Fatalf("list: %s", list.Body)
	}

	// Scoping to a topic the member cannot use, or one that does not exist: the same 403.
	a := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"x","topic":"secret","can_read":true}`, annSess)
	b := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"x","topic":"missing","can_read":true}`, annSess)
	if a.Code != 403 || a.Body.String() != b.Body.String() {
		t.Fatalf("scope: %d %s / %d %s", a.Code, a.Body, b.Code, b.Body)
	}
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"x"}`, annSess), 400, 40094)
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"x","can_read":true,"expires_in":"soon"}`, annSess), 400, 40095)
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"","can_read":true}`, annSess), 400, 40093)

	// Admins list others' tokens with ?user=; members may not. Nobody makes
	// a token in someone else's name (SEC3, tokens.md: "each person makes
	// and rotates their own").
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens?user=ann", `{"name":"by-admin","can_read":true}`, admin), 403, 40376)
	if n := len(decodeList(t, hs.api(http.MethodGet, "/api/v1/tokens?user=ann", "", admin).Body.String())); n != 2 {
		t.Fatalf("admin lists ann's: %d", n)
	}
	assertError(t, hs.api(http.MethodGet, "/api/v1/tokens?user=admin", "", annSess), 403, 40301)

	// Deleting: own yes; someone else's is a 404 for a member.
	adminTokens := decodeList(t, hs.api(http.MethodGet, "/api/v1/tokens", "", admin).Body.String())
	adminTokenPath := "/api/v1/tokens/" + strconv.Itoa(int(adminTokens[0]["id"].(float64)))
	assertError(t, hs.api(http.MethodDelete, adminTokenPath, "", annSess), 404, 40490)
	ciPath := "/api/v1/tokens/" + strconv.Itoa(int(created["id"].(float64)))
	if rec := hs.api(http.MethodDelete, ciPath, "", annSess); rec.Code != 204 {
		t.Fatalf("delete own: %d", rec.Code)
	}
	assertError(t, hs.do(http.MethodPost, "/t", "revoked", bearer(secret)), 401, 40101)
	assertError(t, hs.api(http.MethodDelete, "/api/v1/tokens/999", "", admin), 404, 40490)

	// A lifetime as people write it (RC1, the review of PR 31, item 4).
	if rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"week","can_publish":true,"expires_in":"1 week"}`, annSess); rec.Code != 201 ||
		decode(t, rec.Body.Bytes())["expires_at"] != float64(testNow.Unix()+7*86400) {
		t.Fatalf("expires_in 1 week: %d %s", rec.Code, rec.Body)
	}
}

// A user may hold 100 tokens that are neither revoked nor expired.
func TestTokenCapAPI(t *testing.T) {
	hs := newHarness(t)
	ann, _ := hs.member("ann", auth.NewUser{}) // one token already
	for range auth.MaxTokensPerUser - 1 {
		if _, _, err := hs.h.auth.CreateToken(t.Context(), auth.NewToken{UserID: ann.ID, Name: "bulk", Read: true}); err != nil {
			t.Fatal(err)
		}
	}
	annSess := hs.session("ann")
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"101st","can_read":true,"password":"ann-password"}`, annSess), 409, 40992)
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens?user=ann", `{"name":"by admin","can_read":true}`, hs.adminSession()), 403, 40376)
	list := decodeList(t, hs.api(http.MethodGet, "/api/v1/tokens", "", annSess).Body.String())
	path := "/api/v1/tokens/" + strconv.Itoa(int(list[0]["id"].(float64)))
	if rec := hs.api(http.MethodDelete, path, "", annSess); rec.Code != 204 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	if rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"after a revoke","can_read":true,"password":"ann-password"}`, annSess); rec.Code != 201 {
		t.Fatalf("after revoking one: %d %s", rec.Code, rec.Body)
	}
}
