// SPDX-License-Identifier: AGPL-3.0-only

package compat

import (
	"net/http"
	"regexp"
	"testing"
)

// The part of ntfy's account API that integrations call (Home Assistant's
// aiontfy signs in with GET /v1/account and makes a token with POST
// /v1/account/token), and GET /<topic>/auth, which the Android app and
// aiontfy call before subscribing. Checked against ntfy v2.38.2 with auth
// on (docs/ntfy-compat.md, "Account API (M6a)").

var tokenFormat = regexp.MustCompile(`^tk_[a-z0-9]{29}$`)

func TestAuthTokenFormat(t *testing.T) {
	needAuth(t)
	for name, tok := range map[string]string{"admin": fx.adminToken, "member": fx.memberToken} {
		if !tokenFormat.MatchString(tok) {
			t.Errorf("%s token is not tk_ and 29 of [a-z0-9] (%d characters)", name, len(tok))
		}
	}
}

func TestAuthAccount(t *testing.T) {
	needAuth(t)
	t.Parallel()
	shape := func(what string, m map[string]any) {
		t.Helper()
		limits, _ := m["limits"].(map[string]any)
		stats, _ := m["stats"].(map[string]any)
		for _, k := range []string{"messages", "messages_expiry_duration", "emails", "calls", "reservations",
			"attachment_total_size", "attachment_file_size", "attachment_expiry_duration", "attachment_bandwidth"} {
			if _, ok := limits[k].(float64); !ok {
				t.Errorf("%s: limits.%s missing", what, k)
			}
		}
		for _, k := range []string{"messages", "messages_remaining", "emails", "emails_remaining", "calls", "calls_remaining",
			"reservations", "reservations_remaining", "attachment_total_size", "attachment_total_size_remaining", "reset_at"} {
			if _, ok := stats[k].(float64); !ok {
				t.Errorf("%s: stats.%s missing", what, k)
			}
		}
	}
	r := do(t, http.MethodGet, "/v1/account", "", anon)
	m := r.json(t)
	if r.status != 200 || m["username"] != "*" || m["role"] != "anonymous" {
		t.Fatalf("anonymous: %d %v", r.status, m)
	}
	shape("anonymous", m)

	r = do(t, http.MethodGet, "/v1/account", "", basic(fx.memberUser, fx.memberPassword))
	m = r.json(t)
	if r.status != 200 || m["username"] != fx.memberUser || m["role"] != "user" {
		t.Fatalf("member: %d %v", r.status, m)
	}
	shape("member", m)
	if m := do(t, http.MethodGet, "/v1/account", "", bearer(fx.adminToken)).json(t); m["username"] != fx.adminUser || m["role"] != "admin" {
		t.Fatalf("admin by token: %v", m)
	}
}

// What Home Assistant does: sign in with a password, make a token that
// never expires, publish with it; then the token calls that finish with it.
// Making and changing tokens is done with the password, as Home Assistant
// does; a token may revoke itself.
func TestAuthAccountToken(t *testing.T) {
	needAuth(t)
	t.Parallel()
	member := basic(fx.memberUser, fx.memberPassword)
	r := do(t, http.MethodPost, "/v1/account/token", `{"label":"compat suite","expires":0}`, member)
	m := r.json(t)
	tok, _ := m["token"].(string)
	if r.status != 200 || !tokenFormat.MatchString(tok) || m["label"] != "compat suite" || m["expires"] != nil {
		t.Fatalf("create: %d, label %v, expires %v, format ok %v", r.status, m["label"], m["expires"], tokenFormat.MatchString(tok))
	}
	if _, ok := m["last_access"].(float64); !ok {
		t.Errorf("no last_access")
	}
	publish(t, topicMemberRW, unique(t, "via an account token"), bearer(tok))

	r = do(t, http.MethodPatch, "/v1/account/token", `{"token":"`+tok+`","label":"renamed"}`, member)
	if r.status != 200 || r.json(t)["label"] != "renamed" {
		t.Fatalf("patch: %d %v", r.status, r.json(t)["label"])
	}
	r = do(t, http.MethodDelete, "/v1/account/token", "", map[string]string{"Authorization": member["Authorization"], "X-Token": tok})
	if r.status != 200 || r.json(t)["success"] != true {
		t.Fatalf("delete: %d %s", r.status, r.body)
	}
	wantError(t, do(t, http.MethodPost, "/"+topicMemberRW, "after delete", bearer(tok)), 401, 40101)

	wantError(t, do(t, http.MethodPost, "/v1/account/token", "{}", anon), 401, 40101)
	wantError(t, do(t, http.MethodPatch, "/v1/account/token", `{"label":"x"}`, member), 400, 40023)

	// A token may revoke itself (DELETE with no X-Token), on both servers.
	self := do(t, http.MethodPost, "/v1/account/token", `{"label":"revokes itself"}`, member).json(t)["token"].(string)
	if r := do(t, http.MethodDelete, "/v1/account/token", "", bearer(self)); r.status != 200 || r.json(t)["success"] != true {
		t.Fatalf("delete with the token itself: %d %s", r.status, r.body)
	}
	wantError(t, do(t, http.MethodPost, "/"+topicMemberRW, "after self-delete", bearer(self)), 401, 40101)
}

// skirl-differs: making or changing a token needs the user name and
// password. ntfy lets any token of the user do both (POST and PATCH
// /v1/account/token answer 200); Skirl refuses every token, full rights or
// not, with 403 40301 (the M2 rule: a token never creates or extends
// tokens). Home Assistant signs in with a password, so it is not affected.
func TestAuthAccountTokenNeedsPassword(t *testing.T) {
	needAuth(t)
	skirlDiffers(t, "a token cannot create or extend tokens; only a user name and password can")
	t.Parallel()
	for _, h := range []map[string]string{bearer(fx.memberToken), basic("", fx.memberToken)} {
		wantError(t, do(t, http.MethodPost, "/v1/account/token", `{"label":"minted by a token"}`, h), 403, 40301)
		wantError(t, do(t, http.MethodPost, "/v1/account/token", "", h), 403, 40301)
		wantError(t, do(t, http.MethodPatch, "/v1/account/token", "", h), 403, 40301)
		wantError(t, do(t, http.MethodPatch, "/v1/account/token", `{"token":"`+fx.memberToken+`","expires":0}`, h), 403, 40301)
	}
	// The account itself still answers to a token.
	if r := do(t, http.MethodGet, "/v1/account", "", bearer(fx.memberToken)); r.status != 200 {
		t.Fatalf("GET /v1/account with a token: %d", r.status)
	}
}

func TestAuthTopicAuth(t *testing.T) {
	needAuth(t)
	t.Parallel()
	member := basic(fx.memberUser, fx.memberPassword)
	for _, path := range []string{"/" + topicMemberRO + "/auth", "/" + topicMemberRW + "," + topicMemberRO + "/auth"} {
		r := do(t, http.MethodGet, path, "", member)
		if r.status != 200 || r.json(t)["success"] != true {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	for _, path := range []string{"/" + topicMemberWO + "/auth", "/" + topicPrivate + "/auth", "/" + topicMemberRO + "," + topicPrivate + "/auth"} {
		wantError(t, do(t, http.MethodGet, path, "", member), 403, 40301)
	}
	if r := do(t, http.MethodGet, "/"+topicPublicRead+"/auth", "", anon); r.status != 200 {
		t.Errorf("anonymous on a public topic: %d", r.status)
	}
	wantError(t, do(t, http.MethodGet, "/"+topicPrivate+"/auth", "", anon), 403, 40301)
}

// Home Assistant asks for /v1/version every few hours; ntfy (2.17 and
// later) answers admins only. Its setup stops on anything but the build or
// a 401 (or a 404 from an older server).
func TestAuthVersion(t *testing.T) {
	needAuth(t)
	t.Parallel()
	m := do(t, http.MethodGet, "/v1/version", "", bearer(fx.adminToken)).json(t)
	for _, k := range []string{"version", "commit", "date"} {
		if _, ok := m[k].(string); !ok {
			t.Errorf("admin: %s missing in %v", k, m)
		}
	}
	wantError(t, do(t, http.MethodGet, "/v1/version", "", basic(fx.memberUser, fx.memberPassword)), 401, 40101)
	wantError(t, do(t, http.MethodGet, "/v1/version", "", anon), 401, 40101)
	wantError(t, do(t, http.MethodGet, "/v1/no-such-call", "", anon), 404, 40401)
}
