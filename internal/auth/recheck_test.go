// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

// racingStore creates the topic as someone else just before the caller's
// own CreateTopic, forcing the race between PublishTarget and CreateTopic.
type racingStore struct {
	store.Store
	before func()
}

func (r *racingStore) CreateTopic(ctx context.Context, t store.Topic, creatorID int64) (store.Topic, bool, error) {
	if r.before != nil {
		r.before()
		r.before = nil
	}
	return r.Store.CreateTopic(ctx, t, creatorID)
}

func TestCreateTopicLosingTheRaceDecidesAgain(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	member := Identity{User: &e.member}
	for name, vis := range map[string]string{"raced-private": store.VisibilityPrivate, "raced-open": store.VisibilityPublicWrite} {
		rs := &racingStore{Store: e.st}
		rs.before = func() {
			tp, created, err := e.st.CreateTopic(ctx, store.Topic{WorkspaceID: e.ws, Name: name, CreatedAt: 1}, e.admin.ID)
			if err != nil || !created {
				t.Fatalf("the other creator: %v %v", created, err)
			}
			if _, err := e.st.UpdateTopic(ctx, e.ws, tp.ID, store.TopicChange{Visibility: &vis}); err != nil {
				t.Fatal(err)
			}
		}
		svc := NewService(Config{Store: rs, WorkspaceID: e.ws, Params: &fastParams, Now: func() time.Time { return e.now }})
		if _, exists, err := svc.PublishTarget(ctx, member, name); err != nil || exists {
			t.Fatalf("%s: before the race the member may create it: %v %v", name, exists, err)
		}
		tp, err := svc.CreateTopic(ctx, member, name)
		switch vis {
		case store.VisibilityPrivate:
			if !errors.Is(err, ErrForbidden) {
				t.Fatalf("lost the race to a private topic: %+v %v, want ErrForbidden", tp, err)
			}
			if _, g, _ := e.st.TopicForUser(ctx, e.ws, name, e.member.ID); g.CanRead || g.CanPublish {
				t.Fatalf("the loser got a grant: %+v", g)
			}
		default:
			if err != nil || tp.Name != name || tp.CreatedBy != e.admin.ID {
				t.Fatalf("lost the race to a public_write topic: %+v %v, want the existing topic", tp, err)
			}
		}
	}
}

func TestTokenCap(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var first store.Token
	for i := range MaxTokensPerUser {
		_, tok, err := e.svc.CreateToken(ctx, NewToken{UserID: e.member.ID, Name: "t", Read: true})
		if err != nil {
			t.Fatalf("token %d: %v", i+1, err)
		}
		if i == 0 {
			first = tok
		}
	}
	if _, _, err := e.svc.CreateToken(ctx, NewToken{UserID: e.member.ID, Name: "one too many", Read: true}); !errors.Is(err, ErrTooManyTokens) {
		t.Fatalf("token 101: %v, want ErrTooManyTokens", err)
	}
	if _, _, err := e.svc.CreateToken(ctx, NewToken{UserID: e.admin.ID, Name: "someone else", Read: true}); err != nil {
		t.Fatalf("another user's cap is separate: %v", err)
	}
	_ = e.st.RevokeToken(ctx, e.ws, first.ID, e.now.Unix())
	if _, _, err := e.svc.CreateToken(ctx, NewToken{UserID: e.member.ID, Name: "short", Read: true, ExpiresIn: time.Minute}); err != nil {
		t.Fatalf("after revoking one: %v", err)
	}
	e.now = e.now.Add(2 * time.Minute) // the short one has expired and no longer counts
	if _, _, err := e.svc.CreateToken(ctx, NewToken{UserID: e.member.ID, Name: "again", Read: true}); err != nil {
		t.Fatalf("after one expired: %v", err)
	}
}

func TestOtherWorkspacesAreRefused(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	db, err := sql.Open("sqlite", e.path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ws2 int64
	if err := db.QueryRow(`INSERT INTO workspaces (name, created_at, plan) VALUES ('other', 1, '') RETURNING id`).Scan(&ws2); err != nil {
		t.Fatal(err)
	}
	svc2 := NewService(Config{Store: e.st, WorkspaceID: ws2, Params: &fastParams, Now: func() time.Time { return e.now }})
	stranger, err := svc2.CreateUser(ctx, NewUser{Username: "stranger", Password: "stranger-password", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := svc2.CreateToken(ctx, NewToken{UserID: stranger.ID, Name: "x", Read: true, Publish: true})
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := svc2.StartSession(ctx, stranger, "", "")

	// Workspace 1's service: the token and the session belong elsewhere.
	if _, err := e.ntfy("Bearer "+tok, ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("token of another workspace: %v", err)
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	if id, _, err := e.svc.Native(ctx, r, sid, addr); err != nil || !id.Anonymous() {
		t.Fatalf("session of another workspace: %+v %v", id, err)
	}
	if _, err := e.ntfy(basic("stranger", "stranger-password"), ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("password of another workspace's user: %v", err)
	}
	// ...and its own service still accepts them.
	if _, err := svc2.Ntfy(ctx, bearerRequest(tok), addr); err != nil {
		t.Fatalf("the token in its own workspace: %v", err)
	}
}

func bearerRequest(tok string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/t/json", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	return r
}

func TestRecheck(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	adminID := Identity{User: &e.admin}
	shared, _ := e.svc.CreateTopic(ctx, adminID, "shared")
	_ = e.st.SetGrant(ctx, shared.ID, e.member.ID, store.Grant{CanRead: true})
	open, _ := e.svc.CreateTopic(ctx, adminID, "open")
	pub := store.VisibilityPublicRead
	_, _ = e.st.UpdateTopic(ctx, e.ws, open.ID, store.TopicChange{Visibility: &pub})

	ok := func(name string, id Identity, topics ...string) Identity {
		t.Helper()
		fresh, err := e.svc.Recheck(ctx, id, topics)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return fresh
	}
	ended := func(name string, id Identity, topics ...string) {
		t.Helper()
		if _, err := e.svc.Recheck(ctx, id, topics); !errors.Is(err, ErrAccessEnded) {
			t.Fatalf("%s: %v, want ErrAccessEnded", name, err)
		}
	}

	// Token revoked, and token expired.
	tokID, _ := e.ntfy("Bearer "+e.token(NewToken{UserID: e.member.ID, Name: "r", Read: true}), "")
	ok("fresh token", tokID, "shared")
	_ = e.st.RevokeToken(ctx, e.ws, tokID.Token.ID, e.now.Unix())
	ended("revoked token", tokID, "shared")
	expID, _ := e.ntfy("Bearer "+e.token(NewToken{UserID: e.member.ID, Name: "e", Read: true, ExpiresIn: time.Minute}), "")
	e.now = e.now.Add(2 * time.Minute)
	ended("expired token", expID, "shared")

	// Grant removed.
	pwID, _ := e.ntfy(basic("ann", "member-password"), "")
	ok("password", pwID, "shared", "open")
	_ = e.st.DeleteGrant(ctx, shared.ID, e.member.ID)
	ended("grant removed", pwID, "shared")
	ok("the public topic is still fine", pwID, "open")

	// Password changed: a stream opened with the old password ends; one
	// opened with a token or a session is not affected by it.
	_ = e.st.SetGrant(ctx, shared.ID, e.member.ID, store.Grant{CanRead: true})
	pwID, _ = e.ntfy(basic("ann", "member-password"), "")
	keepTok, _ := e.ntfy("Bearer "+e.token(NewToken{UserID: e.member.ID, Name: "p", Read: true}), "")
	ok("password before the change", pwID, "shared")
	if err := e.svc.SetPassword(ctx, e.member.ID, "member-password-2", ""); err != nil {
		t.Fatal(err)
	}
	ended("password changed", pwID, "shared")
	ok("a token survives a password change", keepTok, "shared")
	newPw, err := e.ntfy(basic("ann", "member-password-2"), "")
	if err != nil {
		t.Fatal(err)
	}
	ok("the new password", newPw, "shared")

	// Topic made private: anonymous readers lose it.
	ok("anonymous on public_read", Identity{}, "open")
	priv := store.VisibilityPrivate
	_, _ = e.st.UpdateTopic(ctx, e.ws, open.ID, store.TopicChange{Visibility: &priv})
	ended("topic made private", Identity{}, "open")

	// User disabled (password, token and session all end), then deleted.
	pwID = newPw
	tok2, _ := e.ntfy("Bearer "+e.token(NewToken{UserID: e.member.ID, Name: "d", Read: true}), "")
	sid, _ := e.svc.StartSession(ctx, e.member, "", "")
	sessID, _, _ := e.svc.Native(ctx, httptest.NewRequest(http.MethodGet, "/", nil), sid, addr)
	ok("session", sessID, "shared")
	if _, err := e.svc.DisableUser(ctx, e.member.ID); err != nil {
		t.Fatal(err)
	}
	ended("user disabled (password)", pwID, "shared")
	ended("user disabled (token)", tok2, "shared")
	ended("user disabled (session)", sessID, "shared")
	_ = e.svc.DeleteUser(ctx, e.member.ID)
	ended("user deleted", pwID)

	// The identity is refreshed: a demoted admin loses topics that only an
	// admin could read (here, one that does not exist yet).
	fresh := ok("admin waits", adminID, "not-yet")
	if fresh.User.Role != store.RoleAdmin {
		t.Fatal("refresh lost the role")
	}
	spare, _ := e.svc.CreateUser(ctx, NewUser{Username: "spare", Password: "spare-password", Role: store.RoleAdmin})
	_ = spare
	member := store.RoleMember
	if _, err := e.svc.UpdateUser(ctx, e.admin.ID, store.UserChange{Role: &member}); err != nil {
		t.Fatal(err)
	}
	ended("admin demoted", adminID, "not-yet")
}
