// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
	"testing"
)

func TestDeleteTopicTakesEverythingWithIt(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	m := f.add(t, f.t1, "m1", "", "x", 0)
	if err := f.s.SetGrant(ctx, f.t1.ID, f.u.ID, Grant{CanRead: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Subscribe(ctx, f.u.ID, f.t1.ID, true, 1); err != nil {
		t.Fatal(err)
	}
	d := f.device(t, f.u, "https://fcm.googleapis.com/x")
	del := &Delivery{MessageSeq: m.Seq, DeviceID: d.ID, Status: DeliveryQueued, ReceiptHash: "h", CreatedAt: 1}
	_ = f.s.CreateDeliveries(ctx, []*Delivery{del})
	scoped := Token{WorkspaceID: f.ws, UserID: f.u.ID, Name: "s", Hash: "hash-s", DisplayPrefix: "p", ScopeTopicID: f.t1.ID, CanRead: true, CreatedAt: 1}
	if err := f.s.CreateToken(ctx, &scoped, 0); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.s.CountMessages(ctx, f.t1.ID); n != 1 {
		t.Fatalf("messages %d", n)
	}

	if err := f.s.DeleteTopic(ctx, f.ws, f.t1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.TopicByName(ctx, f.ws, f.t1.Name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("topic: %v", err)
	}
	for what, q := range map[string]string{
		"messages": `SELECT count(*) FROM messages WHERE topic_id = $1`,
		"grants":   `SELECT count(*) FROM topic_access WHERE topic_id = $1`,
		"subs":     `SELECT count(*) FROM subscriptions WHERE topic_id = $1`,
		"tokens":   `SELECT count(*) FROM tokens WHERE scope_topic_id = $1`,
	} {
		var n int
		if err := f.s.reader.QueryRow(q, f.t1.ID).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s left: %d %v", what, n, err)
		}
	}
	if _, err := f.s.DeliveryByID(ctx, del.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delivery left: %v", err)
	}
	if err := f.s.DeleteTopic(ctx, f.ws, f.t1.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting again: %v", err)
	}
}

func TestConsoleCounts(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	now := int64(1_000_000)
	for i, id := range []string{"a", "b", "c"} {
		m := &Message{ID: id, WorkspaceID: f.ws, TopicID: f.t1.ID, Time: now - int64(i)*3*86400, Expires: later, Body: "x"}
		if err := f.s.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = f.s.Subscribe(ctx, f.u.ID, f.t1.ID, true, 1)
	d := f.device(t, f.u, "https://fcm.googleapis.com/y")
	_ = f.s.SetDeviceState(ctx, d.ID, DeviceReceiving, "")
	live := Token{WorkspaceID: f.ws, UserID: f.u.ID, Name: "live", Hash: "h1", DisplayPrefix: "p", CanRead: true, CreatedAt: 1}
	gone := Token{WorkspaceID: f.ws, UserID: f.u.ID, Name: "gone", Hash: "h2", DisplayPrefix: "p", CanRead: true, CreatedAt: 1, ExpiresAt: now - 1}
	_ = f.s.CreateToken(ctx, &live, 0)
	_ = f.s.CreateToken(ctx, &gone, 0)

	topics, err := f.s.AdminTopics(ctx, f.ws)
	if err != nil || len(topics) != 2 {
		t.Fatalf("topics %+v %v", topics, err)
	}
	one := topics[0]
	if one.Name != "one" || one.Messages != 3 || one.Subscribers != 1 || one.LastMessageTime != now {
		t.Fatalf("one %+v", one)
	}
	counts, err := f.s.CountsPerUser(ctx, f.ws, now)
	if err != nil || counts[f.u.ID].DevicesByState[DeviceReceiving] != 1 || counts[f.u.ID].Tokens != 1 {
		t.Fatalf("counts %+v %v", counts, err)
	}
	o, err := f.s.Overview(ctx, f.ws, now)
	if err != nil || o.Users != 1 || o.Topics != 2 || o.Messages24h != 1 || o.Messages7d != 3 || o.DevicesByState[DeviceReceiving] != 1 ||
		len(o.Busiest) != 1 || o.Busiest[0] != (BusyTopic{Name: "one", Messages: 3}) {
		t.Fatalf("overview %+v %v", o, err)
	}
}

func TestDeliveryLog(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	bob := newUser(t, f.s, f.ws, "bob", RoleMember)
	annDev := f.device(t, f.u, "https://fcm.googleapis.com/ann")
	bobDev := f.device(t, bob, "https://fcm.googleapis.com/bob")
	m1 := f.add(t, f.t1, "m1", "Disk full", "body", 0)
	m2 := f.add(t, f.t2, "m2", "", "two", 0)
	ds := []*Delivery{
		{MessageSeq: m1.Seq, DeviceID: annDev.ID, Status: DeliverySkipped, Reason: "muted", CreatedAt: 1},
		{MessageSeq: m1.Seq, DeviceID: bobDev.ID, Status: DeliveryQueued, ReceiptHash: "r1", CreatedAt: 1},
		{MessageSeq: m2.Seq, DeviceID: annDev.ID, Status: DeliveryQueued, ReceiptHash: "r2", CreatedAt: 2},
		// A test notification: listed too, with no message or topic (docs/specs/T4.md, item 5).
		{DeviceID: annDev.ID, Status: DeliveryQueued, ReceiptHash: "test", CreatedAt: 3},
	}
	_ = f.s.CreateDeliveries(ctx, ds)
	all, err := f.s.DeliveryLog(ctx, f.ws, DeliveryFilter{})
	if err != nil || len(all) != 4 || all[1].MessageID != "m2" || all[3].MessageTitle != "Disk full" || all[3].Username != "ann" || all[3].Reason != "muted" {
		t.Fatalf("all %+v %v", all, err)
	}
	if test := all[0]; test.MessageSeq != 0 || test.MessageID != "" || test.Topic != "" || test.Username != "ann" || test.DeviceID != annDev.ID {
		t.Fatalf("test notification %+v", test)
	}
	for name, c := range map[string]struct {
		f    DeliveryFilter
		want int
	}{
		"status":   {DeliveryFilter{Status: DeliverySkipped}, 1},
		"queued":   {DeliveryFilter{Status: DeliveryQueued}, 3},
		"user":     {DeliveryFilter{UserID: bob.ID}, 1},
		"topic":    {DeliveryFilter{TopicID: f.t1.ID}, 2},
		"device":   {DeliveryFilter{DeviceID: annDev.ID}, 3},
		"cursor":   {DeliveryFilter{Before: all[0].ID}, 3},
		"limit":    {DeliveryFilter{Limit: 1}, 1},
		"combined": {DeliveryFilter{TopicID: f.t1.ID, UserID: f.u.ID}, 1},
	} {
		got, err := f.s.DeliveryLog(ctx, f.ws, c.f)
		if err != nil || len(got) != c.want {
			t.Errorf("%s: %d rows %v", name, len(got), err)
		}
	}
}

func TestLastLoginAndTokenChanges(t *testing.T) {
	f := newInboxFixture(t)
	ctx := context.Background()
	if err := f.s.CreateSession(ctx, Session{IDHash: "s1", UserID: f.u.ID, CreatedAt: 500, LastSeenAt: 500, ExpiresAt: 900}); err != nil {
		t.Fatal(err)
	}
	if u, _ := f.s.UserByID(ctx, f.ws, f.u.ID); u.LastLoginAt != 500 {
		t.Fatalf("last login %d", u.LastLoginAt)
	}

	old := Token{WorkspaceID: f.ws, UserID: f.u.ID, Name: "ci", Hash: "old", DisplayPrefix: "p", CanPublish: true, CreatedAt: 1}
	_ = f.s.CreateToken(ctx, &old, 0)
	name, exp := "renamed", int64(9999)
	got, err := f.s.UpdateToken(ctx, f.ws, old.ID, TokenChange{Name: &name, ExpiresAt: &exp})
	if err != nil || got.Name != "renamed" || got.ExpiresAt != 9999 {
		t.Fatalf("update %+v %v", got, err)
	}
	never := int64(0)
	if got, _ := f.s.UpdateToken(ctx, f.ws, old.ID, TokenChange{ExpiresAt: &never}); got.ExpiresAt != 0 || got.Name != "renamed" {
		t.Fatalf("never %+v", got)
	}
	if _, err := f.s.UpdateToken(ctx, f.ws, 999, TokenChange{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}

	repl := Token{WorkspaceID: f.ws, UserID: f.u.ID, Name: "renamed", Hash: "new", DisplayPrefix: "q", CanPublish: true, CreatedAt: 50}
	if err := f.s.RotateToken(ctx, f.ws, old.ID, &repl); err != nil || repl.ID == 0 {
		t.Fatal(err)
	}
	if o, _ := f.s.TokenByID(ctx, f.ws, old.ID); o.RevokedAt != 50 {
		t.Fatalf("old not revoked: %+v", o)
	}
	// The old one again: nothing changes, nothing is added.
	again := Token{WorkspaceID: f.ws, UserID: f.u.ID, Name: "x", Hash: "newer", DisplayPrefix: "r", CanPublish: true, CreatedAt: 60}
	if err := f.s.RotateToken(ctx, f.ws, old.ID, &again); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rotating a revoked token: %v", err)
	}
	if _, _, err := f.s.TokenByHash(ctx, "newer"); !errors.Is(err, ErrNotFound) {
		t.Fatal("a replacement was stored for a revoked token")
	}
	// A clash on the new hash rolls the revocation back.
	clash := Token{WorkspaceID: f.ws, UserID: f.u.ID, Name: "x", Hash: "new", DisplayPrefix: "r", CanPublish: true, CreatedAt: 70}
	if err := f.s.RotateToken(ctx, f.ws, repl.ID, &clash); err == nil {
		t.Fatal("duplicate hash accepted")
	}
	if r, _ := f.s.TokenByID(ctx, f.ws, repl.ID); r.RevokedAt != 0 {
		t.Fatal("a failed rotation revoked the token")
	}
}
