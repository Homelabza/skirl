// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/homelabza/skirl/internal/auth"
)

// AUTH7. Attacker 8 / 5 (someone who got hold of a member's session cookie
// for a moment: a shared computer, a plain-HTTP cookie, a browser
// profile). With the session alone, no password asked, they made a
// full-rights token that never expires (POST /api/v1/tokens, no
// expires_in). The owner then did what the help says ends a hijack:
// changed the password ("Your other sessions are signed out") and an admin
// used Sign out everywhere. The token kept working: read and publish on
// every topic the owner can use, through the ntfy API, indefinitely.
//
// SEC3 fixed it two ways, and this checks both (the original passed on
// either): a token that can read needs the current password, made or
// rotated, so the session alone gets none; and a password change answers
// with every token made before it that still works, saying which a
// session made, so the owner can revoke what the session left (a
// send-only token, which needs no password) and it stops at once.
func TestSEC1_AUTH7_StolenSessionMintsLastingToken(t *testing.T) {
	hs := newHarness(t)
	u, _ := hs.member("alice", auth.NewUser{})
	stolen := hs.session("alice")

	// The session alone makes no token that reads: without the password,
	// with a wrong one, and by rotating one that exists.
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"backup","can_read":true,"can_publish":true}`, stolen), 403, 40372)
	assertError(t, hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"backup","can_read":true,"password":"a-guess-at-it"}`, stolen), 401, 40101)
	var list []tokenJSON
	if err := json.Unmarshal(hs.api(http.MethodGet, "/api/v1/tokens", "", stolen).Body.Bytes(), &list); err != nil || len(list) != 1 || !list[0].CanRead {
		t.Fatalf("alice's token: %v %v", list, err)
	}
	assertError(t, hs.api(http.MethodPost, fmt.Sprintf("/api/v1/tokens/%d/rotate", list[0].ID), "", stolen), 403, 40372)

	// What it can make: a token that only sends.
	rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"backup","can_publish":true}`, stolen)
	if rec.Code != http.StatusCreated {
		t.Fatalf("a send-only token: %d %s", rec.Code, rec.Body)
	}
	var made tokenJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil || made.Token == "" || made.MadeBy != "session" {
		t.Fatalf("made %s", rec.Body)
	}

	// The owner changes the password from their own browser: the answer
	// lists the tokens made before, the stolen session's marked as such.
	own := hs.session("alice")
	rec = hs.api(http.MethodPost, "/api/v1/auth/password", `{"current":"alice-password","new":"a-brand-new-password"}`, own)
	if rec.Code != http.StatusOK {
		t.Fatalf("password change: %d %s", rec.Code, rec.Body)
	}
	var changed passwordChangedJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &changed); err != nil {
		t.Fatal(err)
	}
	var listed *tokenJSON
	for i, tk := range changed.TokensBefore {
		if tk.ID == made.ID {
			listed = &changed.TokensBefore[i]
		}
		if tk.Token != "" {
			t.Fatalf("a secret in the list: %s", rec.Body)
		}
	}
	if len(changed.TokensBefore) != 2 || listed == nil || listed.MadeBy != "session" || listed.Prefix == "" || listed.CreatedAt == 0 || listed.Name != "backup" {
		t.Fatalf("tokens before the change: %s", rec.Body)
	}
	if rec := hs.api(http.MethodGet, "/api/v1/auth/me", "", stolen); rec.Code != http.StatusUnauthorized {
		t.Fatalf("stolen session still works: %d", rec.Code)
	}
	// It answers until the owner revokes it, then never again.
	if rec := hs.do(http.MethodPost, "/alice-topic", "still here", bearer(made.Token)); rec.Code != http.StatusOK {
		t.Fatalf("before the revoke: %d %s", rec.Code, rec.Body)
	}
	for _, tk := range changed.TokensBefore {
		if rec := hs.api(http.MethodDelete, fmt.Sprintf("/api/v1/tokens/%d", tk.ID), "", own); rec.Code != http.StatusNoContent {
			t.Fatalf("revoke %d: %d %s", tk.ID, rec.Code, rec.Body)
		}
	}
	// And an admin's Sign out everywhere leaves nothing behind either.
	if rec := hs.api(http.MethodPost, fmt.Sprintf("/api/v1/users/%d/sessions/revoke", u.ID), "", hs.adminSession()); rec.Code != http.StatusNoContent {
		t.Fatalf("sign out everywhere: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.do(http.MethodPost, "/alice-topic", "after", bearer(made.Token)); rec.Code == http.StatusOK {
		t.Fatalf("token minted by the stolen session still works after the owner revoked the tokens the password change listed: %s", rec.Body)
	}
}

// AUTH7, the owner's side: with the current password a token that reads
// is made and rotated as before, recorded as made in a session; a token
// made on the command line or before 1.0.0-test.13 says so (or nothing).
func TestTokensThatReadNeedThePassword(t *testing.T) {
	hs := newHarness(t)
	hs.member("bob", auth.NewUser{})
	bob := hs.session("bob")
	rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"listener","can_read":true,"password":"bob-password"}`, bob)
	if rec.Code != http.StatusCreated {
		t.Fatalf("with the password: %d %s", rec.Code, rec.Body)
	}
	var made tokenJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil || made.MadeBy != "session" {
		t.Fatalf("made %s", rec.Body)
	}
	path := fmt.Sprintf("/api/v1/tokens/%d/rotate", made.ID)
	assertError(t, hs.api(http.MethodPost, path, `{"password":""}`, bob), 403, 40372)
	assertError(t, hs.api(http.MethodPost, path, `{"password":"not-it-at-all"}`, bob), 401, 40101)
	if rec := hs.api(http.MethodPost, path, `{"password":"bob-password"}`, bob); rec.Code != http.StatusCreated {
		t.Fatalf("rotate with the password: %d %s", rec.Code, rec.Body)
	}
	// A wrong password counts as a failed sign-in (rate-limits.md).
	var tokens []tokenJSON
	if err := json.Unmarshal(hs.api(http.MethodGet, "/api/v1/tokens", "", bob).Body.Bytes(), &tokens); err != nil {
		t.Fatal(err)
	}
	for _, tk := range tokens {
		if tk.RevokedAt == 0 && tk.Name == "listener" && tk.MadeBy != "session" {
			t.Errorf("the rotated token: made_by %q", tk.MadeBy)
		}
		if tk.Name == "t" && tk.MadeBy != "" {
			t.Errorf("a token made before origins were kept: made_by %q", tk.MadeBy)
		}
	}
	// Sending only: no password, as Connect a system makes them.
	if rec := hs.api(http.MethodPost, "/api/v1/tokens", `{"name":"sender","can_publish":true}`, bob); rec.Code != http.StatusCreated {
		t.Fatalf("a send-only token: %d %s", rec.Code, rec.Body)
	}
}
