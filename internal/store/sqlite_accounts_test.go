// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
)

func newUser(t *testing.T, s *SQLite, ws int64, name, role string) User {
	t.Helper()
	u := User{WorkspaceID: ws, Username: name, PasswordHash: "h-" + name, Role: role, CanCreateTopics: true, CreatedAt: 10}
	if err := s.CreateUser(context.Background(), &u); err != nil {
		t.Fatal(err)
	}
	return u
}

func ptr[T any](v T) *T { return &v }

func TestUsers(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	if n, err := s.CountUsers(ctx, ws.ID); err != nil || n != 0 {
		t.Fatalf("fresh install: %d users, %v", n, err)
	}
	ops := newUser(t, s, ws.ID, "ops", RoleAdmin)
	dup := User{WorkspaceID: ws.ID, Username: "ops", PasswordHash: "x", Role: RoleMember, CreatedAt: 1}
	if err := s.CreateUser(ctx, &dup); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate username: %v", err)
	}
	got, err := s.UserByName(ctx, ws.ID, "OPS")
	if err != nil || got != ops {
		t.Fatalf("UserByName = %+v, %v; want %+v", got, err, ops)
	}
	if _, err := s.UserByID(ctx, ws.ID, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	newUser(t, s, ws.ID, "ann", RoleMember)
	list, _ := s.ListUsers(ctx, ws.ID)
	if len(list) != 2 || list[0].Username != "ann" || list[1].Username != "ops" {
		t.Fatalf("ListUsers = %+v", list)
	}
	u, err := s.UpdateUser(ctx, ws.ID, ops.ID, UserChange{DisplayName: ptr("Ops team"), CanCreateTopics: ptr(false)})
	if err != nil || u.DisplayName != "Ops team" || u.CanCreateTopics || u.Role != RoleAdmin {
		t.Fatalf("UpdateUser = %+v, %v", u, err)
	}
}

func TestFirstAdminOnlyOnce(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			u := User{WorkspaceID: ws.ID, Username: "admin" + string(rune('a'+i)), PasswordHash: "h", CreatedAt: 1}
			errs[i] = s.CreateFirstAdmin(ctx, &u)
		})
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrConflict):
			t.Fatal(err)
		}
	}
	if n, _ := s.CountUsers(ctx, ws.ID); won != 1 || n != 1 {
		t.Fatalf("%d callers won, %d users; want exactly one", won, n)
	}
	list, _ := s.ListUsers(ctx, ws.ID)
	if list[0].Role != RoleAdmin {
		t.Fatalf("first user role %q", list[0].Role)
	}
}

func TestLastAdminIsProtected(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	a := newUser(t, s, ws.ID, "a", RoleAdmin)
	b := newUser(t, s, ws.ID, "b", RoleAdmin)
	m := newUser(t, s, ws.ID, "m", RoleMember)

	if _, err := s.UpdateUser(ctx, ws.ID, b.ID, UserChange{DisabledAt: ptr(int64(5))}); err != nil {
		t.Fatal(err) // a is still an active admin
	}
	// b is disabled, so a is the last active admin.
	if _, err := s.UpdateUser(ctx, ws.ID, a.ID, UserChange{Role: ptr(RoleMember)}); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demote last admin: %v", err)
	}
	if _, err := s.UpdateUser(ctx, ws.ID, a.ID, UserChange{DisabledAt: ptr(int64(5))}); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("disable last admin: %v", err)
	}
	if err := s.DeleteUser(ctx, ws.ID, a.ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("delete last admin: %v", err)
	}
	if err := s.DeleteUser(ctx, ws.ID, b.ID); err != nil {
		t.Fatalf("delete a disabled admin: %v", err)
	}
	if _, err := s.UpdateUser(ctx, ws.ID, m.ID, UserChange{Role: ptr(RoleAdmin)}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, ws.ID, a.ID); err != nil {
		t.Fatalf("delete with another admin left: %v", err)
	}
	if err := s.DeleteUser(ctx, ws.ID, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestSessions(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	u := newUser(t, s, ws.ID, "ops", RoleAdmin)
	other := newUser(t, s, ws.ID, "spare", RoleAdmin)
	for _, h := range []string{"s1", "s2", "s3"} {
		if err := s.CreateSession(ctx, Session{IDHash: h, UserID: u.ID, CreatedAt: 1, LastSeenAt: 1, ExpiresAt: 100, IP: "::1"}); err != nil {
			t.Fatal(err)
		}
	}
	ss, su, err := s.SessionByHash(ctx, "s1")
	if err != nil || ss.UserID != u.ID || su.Username != "ops" || ss.ExpiresAt != 100 || ss.IP != "::1" {
		t.Fatalf("SessionByHash = %+v %+v %v", ss, su, err)
	}
	if err := s.TouchSession(ctx, "s1", 50, 200); err != nil {
		t.Fatal(err)
	}
	if ss, _, _ = s.SessionByHash(ctx, "s1"); ss.LastSeenAt != 50 || ss.ExpiresAt != 200 {
		t.Fatalf("after touch: %+v", ss)
	}
	if err := s.DeleteUserSessions(ctx, u.ID, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionByHash(ctx, "s2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("s2 survived DeleteUserSessions: %v", err)
	}
	if n, err := s.DeleteExpiredSessions(ctx, 200); err != nil || n != 1 {
		t.Fatalf("DeleteExpiredSessions = %d, %v", n, err)
	}
	// Disabling a user ends their sessions.
	_ = s.CreateSession(ctx, Session{IDHash: "s4", UserID: u.ID, ExpiresAt: 1000})
	if _, err := s.UpdateUser(ctx, ws.ID, u.ID, UserChange{DisabledAt: ptr(int64(7))}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionByHash(ctx, "s4"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session of a disabled user: %v", err)
	}
	// Deleting a user takes their sessions with them.
	_ = s.CreateSession(ctx, Session{IDHash: "s5", UserID: other.ID, ExpiresAt: 1000})
	if _, err := s.UpdateUser(ctx, ws.ID, u.ID, UserChange{DisabledAt: ptr(int64(0))}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, ws.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionByHash(ctx, "s5"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session of a deleted user: %v", err)
	}
}

func TestTokens(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	u := newUser(t, s, ws.ID, "ops", RoleAdmin)
	topic, _, _ := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "t", CreatedAt: 1}, u.ID)
	tok := Token{WorkspaceID: ws.ID, UserID: u.ID, Name: "ci", Hash: "abc", DisplayPrefix: "12345678",
		ScopeTopicID: topic.ID, CanPublish: true, ExpiresAt: 500, CreatedAt: 2}
	if err := s.CreateToken(ctx, &tok, 0); err != nil || tok.ID == 0 {
		t.Fatal(tok.ID, err)
	}
	got, owner, err := s.TokenByHash(ctx, "abc")
	if err != nil || owner.ID != u.ID || got.ScopeTopic != "t" || got.Username != "ops" || got.CanRead || !got.CanPublish || got.ExpiresAt != 500 {
		t.Fatalf("TokenByHash = %+v %+v %v", got, owner, err)
	}
	unscoped := Token{WorkspaceID: ws.ID, UserID: u.ID, Name: "all", Hash: "def", DisplayPrefix: "x", CanRead: true, CanPublish: true, CreatedAt: 3}
	if err := s.CreateToken(ctx, &unscoped, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchToken(ctx, unscoped.ID, 99); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeToken(ctx, ws.ID, tok.ID, 40); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeToken(ctx, ws.ID, tok.ID, 50); err != nil {
		t.Fatal(err) // again: no error, first time kept
	}
	if err := s.RevokeToken(ctx, ws.ID, 999, 50); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	list, _ := s.ListTokens(ctx, ws.ID, u.ID)
	if len(list) != 2 || list[0].RevokedAt != 40 || list[1].LastUsedAt != 99 || list[1].ScopeTopicID != 0 {
		t.Fatalf("ListTokens = %+v", list)
	}
	if all, _ := s.ListTokens(ctx, ws.ID, 0); len(all) != 2 {
		t.Fatalf("all tokens: %d", len(all))
	}
	if byID, err := s.TokenByID(ctx, ws.ID, unscoped.ID); err != nil || byID.Name != "all" {
		t.Fatalf("TokenByID = %+v, %v", byID, err)
	}
}

func TestTopicsAndGrants(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	ops := newUser(t, s, ws.ID, "ops", RoleAdmin)
	ann := newUser(t, s, ws.ID, "ann", RoleMember)
	// No visibility given: private. (From M6a the caller may set one: the
	// admin's default for new topics, or POST /api/v1/topics.)
	mine, created, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "Mine", CreatedAt: 1}, ann.ID)
	if err != nil || !created || mine.Visibility != VisibilityPrivate || mine.CreatedBy != ann.ID || mine.CreatedByName != "ann" {
		t.Fatalf("CreateTopic = %+v %v %v; want private, created by ann", mine, created, err)
	}
	if vis, _, _ := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "readable", CreatedAt: 1, Visibility: VisibilityPublicRead}, 0); vis.Visibility != VisibilityPublicRead {
		t.Fatalf("visibility not kept: %+v", vis)
	}
	if err := s.DeleteTopic(ctx, ws.ID, mustID(t, s, ws.ID, "readable")); err != nil {
		t.Fatal(err)
	}
	other, _, _ := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "other", CreatedAt: 1}, ops.ID)
	pub, _, _ := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "pub", CreatedAt: 1}, 0)
	if _, err := s.UpdateTopic(ctx, ws.ID, pub.ID, TopicChange{Visibility: ptr(VisibilityPublicRead), RetentionDays: ptr(7), DisplayName: ptr("Public")}); err != nil {
		t.Fatal(err)
	}

	tp, g, err := s.TopicForUser(ctx, ws.ID, "mine", ann.ID)
	if err != nil || tp.ID != mine.ID || !g.CanRead || !g.CanPublish {
		t.Fatalf("creator's grant: %+v %+v %v", tp, g, err)
	}
	if _, g, _ := s.TopicForUser(ctx, ws.ID, "other", ann.ID); g.CanRead || g.CanPublish {
		t.Fatalf("no grant expected: %+v", g)
	}
	if _, g, _ := s.TopicForUser(ctx, ws.ID, "mine", 0); g.CanRead || g.CanPublish {
		t.Fatalf("anonymous has no grant: %+v", g)
	}
	if _, _, err := s.TopicForUser(ctx, ws.ID, "missing", ann.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing topic: %v", err)
	}

	if err := s.SetGrant(ctx, other.ID, ann.ID, Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGrant(ctx, other.ID, ann.ID, Grant{CanPublish: true}); err != nil {
		t.Fatal(err) // replaces
	}
	if _, g, _ := s.TopicForUser(ctx, ws.ID, "other", ann.ID); g.CanRead || !g.CanPublish {
		t.Fatalf("replaced grant: %+v", g)
	}
	grants, _ := s.ListGrants(ctx, other.ID)
	if len(grants) != 2 || grants[0].Username != "ann" || grants[1].Username != "ops" {
		t.Fatalf("ListGrants = %+v", grants)
	}

	topics, gs, err := s.ListTopicsForUser(ctx, ws.ID, ann.ID)
	if err != nil || len(topics) != 3 || topics[0].Name != "Mine" || topics[1].Name != "other" || topics[2].Name != "pub" ||
		gs[2].CanRead || topics[2].RetentionDays != 7 || topics[2].DisplayName != "Public" {
		t.Fatalf("ListTopicsForUser = %+v %+v %v", topics, gs, err)
	}
	if err := s.DeleteGrant(ctx, other.ID, ann.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteGrant(ctx, other.ID, ann.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if all, _ := s.ListTopics(ctx, ws.ID); len(all) != 3 {
		t.Fatalf("ListTopics: %d", len(all))
	}

	// Deleting the creator keeps the topic.
	if err := s.DeleteUser(ctx, ws.ID, ann.ID); err != nil {
		t.Fatal(err)
	}
	if tp, err := s.TopicByName(ctx, ws.ID, "mine"); err != nil || tp.CreatedBy != 0 {
		t.Fatalf("after deleting the creator: %+v, %v", tp, err)
	}
	if _, err := s.UpdateTopic(ctx, ws.ID, 999, TopicChange{Visibility: ptr(VisibilityPublic)}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing topic: %v", err)
	}
}

func TestSettings(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	if err := s.SetSetting(ctx, ws.ID, "ratelimit.a", "custom"); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureSettings(ctx, ws.ID, map[string]string{"ratelimit.a": "default", "ratelimit.b": "2", "other": "x"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Settings(ctx, ws.ID, "ratelimit.")
	if err != nil || len(got) != 2 || got["ratelimit.a"] != "custom" || got["ratelimit.b"] != "2" {
		t.Fatalf("Settings = %v, %v", got, err)
	}
}

func TestTokenLimitCountsOnlyLiveTokens(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	u := newUser(t, s, ws.ID, "ops", RoleAdmin)
	other := newUser(t, s, ws.ID, "ann", RoleMember)
	mk := func(owner User, hash string, expires int64) (Token, error) {
		tok := Token{WorkspaceID: ws.ID, UserID: owner.ID, Name: hash, Hash: hash, DisplayPrefix: "x", CanRead: true, ExpiresAt: expires, CreatedAt: 100}
		err := s.CreateToken(ctx, &tok, 3)
		return tok, err
	}
	first, _ := mk(u, "a", 0)
	_, _ = mk(u, "b", 0)
	_, _ = mk(u, "expired", 50) // expired at creation time 100: does not count
	if _, err := mk(u, "c", 0); err != nil {
		t.Fatalf("third live token: %v", err)
	}
	if _, err := mk(u, "d", 0); !errors.Is(err, ErrLimit) {
		t.Fatalf("fourth live token: %v, want ErrLimit", err)
	}
	if _, err := mk(other, "e", 0); err != nil {
		t.Fatalf("another user's tokens are counted separately: %v", err)
	}
	if err := s.RevokeToken(ctx, ws.ID, first.ID, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := mk(u, "d", 0); err != nil {
		t.Fatalf("after revoking one: %v", err)
	}
	var wg sync.WaitGroup
	for i := range 8 { // concurrent creations cannot overshoot
		wg.Go(func() { _, _ = mk(other, "c"+strconv.Itoa(i), 0) })
	}
	wg.Wait()
	if live, _ := s.ListTokens(ctx, ws.ID, other.ID); len(live) != 3 {
		t.Fatalf("%d live tokens after concurrent creation, want 3", len(live))
	}
}

func mustID(t *testing.T, s *SQLite, ws int64, name string) int64 {
	t.Helper()
	tp, err := s.TopicByName(context.Background(), ws, name)
	if err != nil {
		t.Fatal(err)
	}
	return tp.ID
}
