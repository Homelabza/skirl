// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// Migration 0032 (SEC3): who runs a topic (AUTHZ5, AUTHZ6) and which
// topic a file is of (AUTHZ7).

func fillTopicRunners(t *testing.T, db *sql.DB, d *upgradeData) {
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO topics (workspace_id, name, visibility, retention_days, created_at, created_by) VALUES (%d, 'taken-32', 'private', 30, %d, %d)`,
			d.ws, d.now, d.ann),
		fmt.Sprintf(`INSERT INTO topics_taken_over (topic_id, taken_at, taken_by) SELECT id, %d, %d FROM topics WHERE name = 'taken-32'`, d.now, d.ann),
		// Bob's file (fill 13) is a message of alerts; its row here says news.
		fmt.Sprintf(`INSERT INTO attachment_topics (file_id, topic_id) VALUES ('%s', %d)`, FileKey("upgradefile2"), d.news))
}

func checkTopicRunners(t *testing.T, s *SQLite, d *upgradeData) {
	ctx := context.Background()
	if tp, err := s.TopicByName(ctx, d.ws, "taken-32"); err != nil || tp.CreatedBy != d.ann || tp.RunBy != 0 || tp.RunByAdmin {
		t.Errorf("a topic taken from its creator: %+v %v (made by ann, run by admins only)", tp, err)
	}
	if tp, err := s.TopicByName(ctx, d.ws, "alerts"); err != nil || tp.RunBy != d.ann || !tp.RunByAdmin {
		t.Errorf("alerts, made by ann (an admin): %+v %v", tp, err)
	}
	if tp, err := s.FileTopic(ctx, d.ws, FileKey("upgradefile2")); err != nil || tp.ID != d.news {
		t.Errorf("bob's file's topic: %+v %v, want news (its row)", tp, err)
	}
}

// AUTHZ6, upgrade: an admin whose scripts already sent to a topic a member
// runs (a sequence test.12 recorded) gets Send there, so they keep
// sending; one who never sent there, and a topic an admin made, get none.
func TestUpgradeKeepsAdminsSendingToMembersTopics(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "skirl.db")
	all, err := embeddedMigrations()
	if err != nil {
		t.Fatal(err)
	}
	prev := 0
	for _, m := range all {
		if m.version < 32 && m.version > prev {
			prev = m.version
		}
	}
	d := buildAtSchema(t, path, prev)
	db := rawOpen(t, path)
	execAll(t, db,
		fmt.Sprintf(`INSERT INTO users (workspace_id, username, display_name, password_hash, role, can_create_topics, created_at) VALUES
			(%d, 'cy', '', 'x', 'member', 1, %d), (%d, 'dee', '', 'x', 'admin', 1, %d)`, d.ws, d.now, d.ws, d.now),
		fmt.Sprintf(`INSERT INTO topics (workspace_id, name, visibility, retention_days, created_at, created_by)
			SELECT %d, 'docker', 'private', 30, %d, id FROM users WHERE username = 'cy'`, d.ws, d.now),
		// ann's token sent to cy's docker; ann also sends to alerts, which she made.
		fmt.Sprintf(`INSERT INTO sequence_owners (topic_id, sequence_id, kind, user_id, token_id, salt, expires)
			SELECT t.id, 'docker-1', 'token', %d, 7, '00', %d FROM topics t WHERE t.name = 'docker'`, d.ann, d.exp),
		fmt.Sprintf(`INSERT INTO sequence_owners (topic_id, sequence_id, kind, user_id, token_id, salt, expires)
			SELECT t.id, 'docker-2', 'user', u.id, 0, '00', %d FROM topics t, users u WHERE t.name = 'docker' AND u.username = 'cy'`, d.exp))
	_ = db.Close()
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	docker, err := s.TopicByName(ctx, d.ws, "docker")
	if err != nil || docker.RunBy == 0 || docker.RunByAdmin {
		t.Fatalf("docker: %+v %v", docker, err)
	}
	grants, err := s.ListGrants(ctx, docker.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Grant{}
	for _, g := range grants {
		got[g.Username] = g.Grant
	}
	if g, ok := got["ann"]; !ok || !g.CanPublish || g.CanRead {
		t.Errorf("ann, an admin whose token sent to cy's topic: %+v %v, want Send only", g, ok)
	}
	if _, ok := got["dee"]; ok {
		t.Errorf("dee, an admin who never sent to it, was given access: %+v", got)
	}
	if _, ok := got["cy"]; ok {
		t.Errorf("cy, who runs it and had no grant, was given one: %+v", got)
	}
	alerts, err := s.ListGrants(ctx, d.alerts)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range alerts {
		if g.UserID == d.ann {
			t.Errorf("ann was given access to alerts, which she made: %+v", g)
		}
	}
}
