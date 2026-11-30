// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// Sequence owners (migration 0018; SEC2, AUTHZ2).

func TestClaimSequenceFirstSenderOwnsIt(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	tp, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "ops", Visibility: VisibilityPrivate, RetentionDays: 30, CreatedAt: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	a := SequenceOwner{Kind: OwnerToken, UserID: 2, TokenID: 5}
	b := SequenceOwner{Kind: OwnerUser, UserID: 3}
	got, err := s.ClaimSequence(ctx, tp.ID, "job", a, 1000, 10)
	if err != nil || got.Kind != OwnerToken || got.TokenID != 5 || len(got.Salt) != 16 {
		t.Fatalf("first claim: %+v %v", got, err)
	}
	salt := got.Salt
	// The second sender gets the first back, salt and all, kept as long as
	// what it stores beside it.
	if got, err := s.ClaimSequence(ctx, tp.ID, "job", b, 1500, 20); err != nil || got.Kind != OwnerToken || got.TokenID != 5 || got.Salt != salt {
		t.Fatalf("second claim: %+v %v", got, err)
	}
	if o, ok, err := s.SequenceOwner(ctx, tp.ID, "job", 1499); err != nil || !ok || o.TokenID != 5 {
		t.Fatalf("owner before it expires: %+v %v %v", o, ok, err)
	}
	if _, ok, _ := s.SequenceOwner(ctx, tp.ID, "job", 1500); ok {
		t.Fatal("the owner outlived every claim")
	}
	// A later claim makes it last longer, never shorter; an expired row is
	// free for the next sender.
	if _, err := s.ClaimSequence(ctx, tp.ID, "job", b, 2000, 30); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimSequence(ctx, tp.ID, "job", b, 100, 40); err != nil {
		t.Fatal(err)
	}
	if o, ok, _ := s.SequenceOwner(ctx, tp.ID, "job", 1999); !ok || o.TokenID != 5 {
		t.Fatal("a later claim did not keep it")
	}
	if got, err := s.ClaimSequence(ctx, tp.ID, "job", b, 9000, 2000); err != nil || got.Kind != OwnerUser || got.UserID != 3 || got.Salt == salt {
		t.Fatalf("claim after it expired: %+v %v", got, err)
	}
	// DeleteExpired takes rows that expired.
	if _, err := s.ClaimSequence(ctx, tp.ID, "old", a, 100, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteExpired(ctx, 100); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.reader.QueryRow(`SELECT count(*) FROM sequence_owners WHERE sequence_id = 'old'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("expired owner rows left: %d %v", n, err)
	}
	// They go with their topic.
	if err := s.DeleteTopic(ctx, ws.ID, tp.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.reader.QueryRow(`SELECT count(*) FROM sequence_owners`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("owner rows of a deleted topic: %d %v", n, err)
	}
}

// A rotated token is the same sender: it keeps the old one's sequences.
func TestRotatedTokenKeepsItsSequences(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	u := &User{WorkspaceID: ws.ID, Username: "ann", PasswordHash: "x", Role: RoleMember, CreatedAt: 1}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	tp, _, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "ops", Visibility: VisibilityPrivate, RetentionDays: 30, CreatedAt: 1}, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	old := &Token{WorkspaceID: ws.ID, UserID: u.ID, Name: "script", Hash: "h1", DisplayPrefix: "p", CanPublish: true, CreatedAt: 1}
	if err := s.CreateToken(ctx, old, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimSequence(ctx, tp.ID, "nightly", SequenceOwner{Kind: OwnerToken, UserID: u.ID, TokenID: old.ID}, 1<<40, 1); err != nil {
		t.Fatal(err)
	}
	repl := &Token{WorkspaceID: ws.ID, UserID: u.ID, Name: "script", Hash: "h2", DisplayPrefix: "p", CanPublish: true, CreatedAt: 2}
	if err := s.RotateToken(ctx, ws.ID, old.ID, repl); err != nil {
		t.Fatal(err)
	}
	if o, ok, err := s.SequenceOwner(ctx, tp.ID, "nightly", 2); err != nil || !ok || o.TokenID != repl.ID || o.UserID != u.ID {
		t.Fatalf("after rotation: %+v %v %v (new token %d)", o, ok, err, repl.ID)
	}
}

// Upgrading: every sequence with a message already stored belongs to no
// one, a plain message's (its id) too; nothing else changes.
func TestUpgradeGivesStoredSequencesNoOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skirl.db")
	d := buildAtSchema(t, path, 17)
	s, err := OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for _, sid := range []string{"upgrademsg01", "upgrademsg05", "deploy-1"} {
		o, ok, err := s.SequenceOwner(context.Background(), d.alerts, sid, d.now)
		if err != nil || !ok || o.Kind != OwnerUnknown || o.UserID != 0 || o.TokenID != 0 || len(o.Salt) != 16 {
			t.Errorf("%s after the upgrade: %+v %v %v", sid, o, ok, err)
		}
	}
	var n, want int
	if err := s.reader.QueryRow(`SELECT count(*) FROM sequence_owners`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if err := s.reader.QueryRow(`SELECT count(DISTINCT topic_id || ' ' || CASE WHEN sequence_id = '' THEN id ELSE sequence_id END)
		FROM messages WHERE event = 'message'`).Scan(&want); err != nil {
		t.Fatal(err)
	}
	if n != want || n == 0 {
		t.Errorf("%d owner rows for %d sequences", n, want)
	}
}

// fillSequenceOwners (migration 18): a sequence a token sent.
func fillSequenceOwners(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db,
		msgSQL(d, "upgrademsg18", "Owned", "by a token", ", sequence_id", ", 'owned-18'", 3),
		fmt.Sprintf(`INSERT INTO sequence_owners (topic_id, sequence_id, kind, user_id, token_id, salt, expires)
			VALUES (%d, 'owned-18', 'token', %d, 7, '0011223344556677', %d)`, d.alerts, d.ann, d.exp))
}

func checkSequenceOwners(t *testing.T, s *SQLite, d *upgradeData) {
	o, ok, err := s.SequenceOwner(context.Background(), d.alerts, "owned-18", d.now)
	if err != nil || !ok || o != (SequenceOwner{Kind: OwnerToken, UserID: d.ann, TokenID: 7, Salt: "0011223344556677"}) {
		t.Errorf("owned-18: %+v %v %v", o, ok, err)
	}
}
