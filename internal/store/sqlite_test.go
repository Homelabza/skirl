// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

func openTest(t *testing.T) (*SQLite, string) {
	t.Helper()
	return openTestTB(t)
}

func openTestTB(t testing.TB) (*SQLite, string) {
	t.Helper()
	// A space in the path checks the DSN escaping.
	path := filepath.Join(t.TempDir(), "data dir", "skirl.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := OpenSQLite(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func TestOpenCreatesSchemaAndDefaultWorkspace(t *testing.T) {
	s, path := openTest(t)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file not at %s: %v", path, err)
	}
	ws, err := s.DefaultWorkspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ws.Name != "default" || ws.ID == 0 || ws.Plan != "selfhosted" || ws.CreatedAt == 0 {
		t.Fatalf("default workspace = %+v", ws)
	}
	var mode string
	if err := s.writer.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("journal_mode = %q, %v; want wal", mode, err)
	}
	var fk int
	if err := s.reader.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Errorf("reader foreign_keys = %d, %v", fk, err)
	}
}

func TestMigrationsAreIdempotent(t *testing.T) {
	s, path := openTest(t)
	ctx := context.Background()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	sub, _ := fs.Sub(migrationFiles, "migrations")
	all, err := loadMigrations(sub)
	if err != nil || len(all) < 2 {
		t.Fatalf("embedded migrations: %d, %v", len(all), err)
	}
	for i := 0; i < 2; i++ {
		s2, err := OpenSQLite(ctx, path)
		if err != nil {
			t.Fatalf("reopen %d: %v", i, err)
		}
		var n, workspaces int
		_ = s2.reader.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&n)
		_ = s2.reader.QueryRow(`SELECT count(*) FROM workspaces`).Scan(&workspaces)
		if n != len(all) || workspaces != 1 {
			t.Errorf("after reopen %d: %d migrations, %d workspaces; want %d and 1", i, n, workspaces, len(all))
		}
		_ = s2.Close()
	}
}

func TestMigrateRefusesNewerDatabase(t *testing.T) {
	s, path := openTest(t)
	if _, err := s.writer.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (9999, 0)`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	_, err := OpenSQLite(context.Background(), path)
	if !IsNewerSchema(err) || !strings.Contains(err.Error(), "newer release of skirl") {
		t.Fatalf("err = %v", err)
	}
}

func TestMigrateAppliesInOrderInOneTransaction(t *testing.T) {
	db, err := sql.Open("sqlite", sqliteDSN(filepath.Join(t.TempDir(), "m.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &SQLite{writer: db}
	fsys := fstest.MapFS{
		"0002_b.sql": {Data: []byte(`CREATE TABLE b (x INTEGER); INSERT INTO b SELECT count(*) FROM a;`)},
		"0001_a.sql": {Data: []byte(`CREATE TABLE a (x INTEGER); INSERT INTO a VALUES (1);`)},
		"0003_c.sql": {Data: []byte(`CREATE TABLE c (x INTEGER); THIS IS NOT SQL;`)},
	}
	if err := migrate(context.Background(), s.writer, fsys, 1); err == nil {
		t.Fatal("expected the broken migration to fail")
	}
	// Nothing from the failed batch may remain.
	var n int
	if err := s.writer.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('a','b','c')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d tables left behind after a failed batch (%v)", n, err)
	}
	delete(fsys, "0003_c.sql")
	if err := migrate(context.Background(), s.writer, fsys, 1); err != nil {
		t.Fatal(err)
	}
	var b int
	if err := s.writer.QueryRow(`SELECT x FROM b`).Scan(&b); err != nil || b != 1 {
		t.Fatalf("0002 did not run after 0001: b = %d, %v", b, err)
	}
}

func TestLoadMigrationsRejectsBadNames(t *testing.T) {
	for name, fsys := range map[string]fstest.MapFS{
		"bad name":  {"init.sql": {Data: []byte("")}},
		"duplicate": {"0001_a.sql": {Data: []byte("")}, "0001_b.sql": {Data: []byte("")}},
	} {
		if _, err := loadMigrations(fsys); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCreateTopicIsCaseInsensitive(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	a, created, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "Alerts-Uptime", CreatedAt: 100}, 0)
	if err != nil || !created {
		t.Fatal(created, err)
	}
	b, created, err := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "alerts-uptime", CreatedAt: 200}, 0)
	if err != nil || created {
		t.Fatal(created, err)
	}
	if a.ID != b.ID || b.Name != "Alerts-Uptime" || b.CreatedAt != 100 {
		t.Fatalf("a=%+v b=%+v: want the same topic, first spelling kept", a, b)
	}
	if a.Visibility != "private" || a.RetentionDays != 30 || a.CreatedBy != 0 {
		t.Errorf("defaults: %+v", a)
	}
	if got, err := s.TopicByName(ctx, ws.ID, "ALERTS-UPTIME"); err != nil || got.ID != a.ID {
		t.Errorf("TopicByName = %+v, %v", got, err)
	}
}

type fixture struct {
	s      *SQLite
	ws     int64
	t1, t2 Topic
}

func newFixture(t *testing.T) fixture {
	s, _ := openTest(t)
	ctx := context.Background()
	ws, _ := s.DefaultWorkspace(ctx)
	t1, _, _ := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "one", CreatedAt: 1}, 0)
	t2, _, _ := s.CreateTopic(ctx, Topic{WorkspaceID: ws.ID, Name: "two", CreatedAt: 1}, 0)
	return fixture{s: s, ws: ws.ID, t1: t1, t2: t2}
}

func (f fixture) insert(t *testing.T, id string, topic Topic, tm, expires int64) *Message {
	t.Helper()
	m := &Message{
		ID: id, WorkspaceID: f.ws, TopicID: topic.ID, Time: tm, Expires: expires,
		Body: "body " + id, Priority: 3,
	}
	if err := f.s.InsertMessage(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func ids(ms []*Message) string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return strings.Join(out, ",")
}

func TestMessagesSince(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Inserted out of time order on purpose; "c" and "d" share a second.
	f.insert(t, "b", f.t1, 20, 1000)
	f.insert(t, "a", f.t1, 10, 1000)
	f.insert(t, "c", f.t2, 30, 1000)
	f.insert(t, "d", f.t1, 30, 1000)
	f.insert(t, "x", f.t1, 40, 50) // expired at now=100

	both := []int64{f.t1.ID, f.t2.ID}
	tests := []struct {
		name  string
		since Since
		ids   []int64
		want  string
	}{
		{"none", Since{Kind: SinceNone}, both, ""},
		{"all, by time then insertion", Since{Kind: SinceAll}, both, "a,b,c,d"},
		{"one topic", Since{Kind: SinceAll}, []int64{f.t2.ID}, "c"},
		{"time is inclusive", Since{Kind: SinceTime, Time: 20}, both, "b,c,d"},
		{"after id", Since{Kind: SinceID, ID: "b"}, both, "a,c,d"},
		{"unknown id replays all", Since{Kind: SinceID, ID: "nope"}, both, "a,b,c,d"},
		{"latest per topic", Since{Kind: SinceLatest}, both, "c,d"},
		{"no topics", Since{Kind: SinceAll}, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.s.messages(ctx, MessageQuery{TopicIDs: tt.ids, Since: tt.since, Now: 100})
			if err != nil {
				t.Fatal(err)
			}
			if ids(got) != tt.want {
				t.Fatalf("got %q, want %q", ids(got), tt.want)
			}
		})
	}
}

func TestMessageRoundTrip(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	in := &Message{
		ID: "wze9zgqK41Ab", WorkspaceID: f.ws, TopicID: f.t1.ID, Time: 10, Expires: 1000,
		SequenceID: "seq-1", Title: "Alert", Body: "Disk full", Priority: 4,
		Tags: []string{"warning", "skull"}, Click: "https://example.com", Icon: "https://example.com/i.png",
		Actions:  json.RawMessage(`[{"id":"a","action":"view","label":"L","clear":false,"url":"https://u"}]`),
		Markdown: true, SenderIP: "192.0.2.1", Size: 123,
	}
	if err := f.s.InsertMessage(ctx, in); err != nil {
		t.Fatal(err)
	}
	if in.Seq == 0 {
		t.Error("Seq not set")
	}
	got, err := f.s.messages(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID}, Since: Since{Kind: SinceAll}, Now: 0})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d messages, %v", len(got), err)
	}
	out := got[0]
	in.Topic = "one"
	if fmt.Sprintf("%+v", *out) != fmt.Sprintf("%+v", *in) {
		t.Fatalf("round trip changed the message:\n in  %+v\n out %+v", *in, *out)
	}

	plain := &Message{ID: "plain", WorkspaceID: f.ws, TopicID: f.t1.ID, Time: 11, Expires: 1000, Body: "x"}
	if err := f.s.InsertMessage(ctx, plain); err != nil {
		t.Fatal(err)
	}
	got, _ = f.s.messages(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID}, Since: Since{Kind: SinceID, ID: in.ID}, Now: 0})
	if len(got) != 1 || got[0].ID != plain.ID || got[0].Tags != nil || got[0].Actions != nil || got[0].Priority != 0 {
		t.Fatalf("empty tags/actions and an unset priority should read back as nil/0: %+v", got)
	}
	var stored sql.NullInt64
	_ = f.s.reader.QueryRow(`SELECT priority FROM messages WHERE id = 'plain'`).Scan(&stored)
	if stored.Valid {
		t.Errorf("unset priority stored as %d, want NULL", stored.Int64)
	}
}

// messages runs PlanReplay and Replay and collects the result (tests only).
func (s *SQLite) messages(ctx context.Context, q MessageQuery) ([]*Message, error) {
	ms, _, err := s.replayAll(ctx, q)
	return ms, err
}

func (s *SQLite) replayAll(ctx context.Context, q MessageQuery) ([]*Message, *ReplayPlan, error) {
	p, err := s.PlanReplay(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	var out []*Message
	err = s.Replay(ctx, p, func(m *Message) error {
		out = append(out, m)
		return nil
	})
	return out, p, err
}

func (f fixture) insertSized(t *testing.T, id string, topic Topic, tm, size int64) {
	t.Helper()
	m := &Message{ID: id, WorkspaceID: f.ws, TopicID: topic.ID, Time: tm, Expires: 1000, Body: id, Size: size}
	if err := f.s.InsertMessage(context.Background(), m); err != nil {
		t.Fatal(err)
	}
}

func TestReplayKeepsTheNewestThatFit(t *testing.T) {
	f := newFixture(t)
	f.s.replayLimit = 100
	ctx := context.Background()
	for i, id := range []string{"a", "b", "c", "d", "e"} {
		f.insertSized(t, id, f.t1, int64(10+i), 30) // 150 bytes in all
	}
	f.insertSized(t, "small", f.t2, 12, 10)

	got, plan, err := f.s.replayAll(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID, f.t2.ID}, Since: Since{Kind: SinceAll}, Now: 0})
	if err != nil {
		t.Fatal(err)
	}
	// t1: 30+30+30 fit in 100, a fourth does not; t2 is untouched. c and small share
	// second 12, so insertion order puts c first.
	if ids(got) != "c,small,d,e" || !plan.Truncated {
		t.Fatalf("got %q truncated=%v", ids(got), plan.Truncated)
	}

	// Exactly at the limit is not truncated.
	f.s.replayLimit = 150
	got, plan, _ = f.s.replayAll(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID}, Since: Since{Kind: SinceAll}, Now: 0})
	if ids(got) != "a,b,c,d,e" || plan.Truncated {
		t.Fatalf("at the limit: got %q truncated=%v", ids(got), plan.Truncated)
	}

	// One oversized message still comes back (ntfy: never an empty reply).
	f.s.replayLimit = 5
	got, plan, _ = f.s.replayAll(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID}, Since: Since{Kind: SinceTime, Time: 14}, Now: 0})
	if ids(got) != "e" || plan.Truncated {
		t.Fatalf("oversized: got %q truncated=%v", ids(got), plan.Truncated)
	}
	got, plan, _ = f.s.replayAll(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID}, Since: Since{Kind: SinceAll}, Now: 0})
	if ids(got) != "e" || !plan.Truncated {
		t.Fatalf("oversized with older ones: got %q truncated=%v", ids(got), plan.Truncated)
	}
}

func TestReplayPagesAndHighWater(t *testing.T) {
	f := newFixture(t)
	f.s.pageSize = 2
	ctx := context.Background()
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		f.insertSized(t, id, f.t1, 10, 1) // same second: insertion order decides
	}
	plan, err := f.s.PlanReplay(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID}, Since: Since{Kind: SinceAll}, Now: 0})
	if err != nil {
		t.Fatal(err)
	}
	f.insertSized(t, "late", f.t1, 9, 1) // stored after the plan: arrives live, not replayed
	var got []*Message
	pages := 0
	err = f.s.Replay(ctx, plan, func(m *Message) error {
		if len(got)%2 == 0 {
			pages++
		}
		got = append(got, m)
		return nil
	})
	if err != nil || ids(got) != "a,b,c,d,e" {
		t.Fatalf("got %q, %v", ids(got), err)
	}
	if pages != 3 || plan.HighWater != got[4].Seq {
		t.Errorf("pages %d, high water %d (last replayed seq %d)", pages, plan.HighWater, got[4].Seq)
	}
}

func TestDeleteExpired(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.insert(t, "old", f.t1, 1, 100)
	f.insert(t, "edge", f.t1, 1, 200)
	f.insert(t, "new", f.t1, 1, 300)
	n, err := f.s.DeleteExpired(ctx, 200)
	if err != nil || n != 2 {
		t.Fatalf("deleted %d, %v; want 2", n, err)
	}
	got, _ := f.s.messages(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID}, Since: Since{Kind: SinceAll}, Now: 0})
	if ids(got) != "new" {
		t.Fatalf("left %q", ids(got))
	}
}

func TestPing(t *testing.T) {
	s, path := openTest(t)
	ctx := context.Background()
	if err := s.Ping(ctx); err != nil {
		t.Fatalf("healthy store: %v", err)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission bits are not enforced here")
	}
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	if err := s.Ping(ctx); err == nil {
		t.Fatal("Ping succeeded on an unreadable database file")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatalf("Ping did not recover: %v", err)
	}
}

func TestPingNoticesMissingFile(t *testing.T) {
	s, path := openTest(t)
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := s.Ping(context.Background()); err == nil {
		t.Fatal("Ping succeeded with the database file gone")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("Ping created a new empty database")
	}
}

func TestConcurrentReadersAndWriter(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(2)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				m := &Message{ID: fmt.Sprintf("w%di%d", w, i), WorkspaceID: f.ws, TopicID: f.t1.ID, Time: 1, Expires: 9, Body: "x", Priority: 3}
				if err := f.s.InsertMessage(ctx, m); err != nil {
					t.Error(err)
					return
				}
			}
		}(w)
		go func() {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				if _, err := f.s.messages(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID}, Since: Since{Kind: SinceAll}}); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	got, _ := f.s.messages(ctx, MessageQuery{TopicIDs: []int64{f.t1.ID}, Since: Since{Kind: SinceAll}})
	if len(got) != 100 {
		t.Fatalf("%d messages, want 100", len(got))
	}
}
