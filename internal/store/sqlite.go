// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the pure-Go "sqlite" driver
)

const (
	readerPoolSize = 4
	// replayPageSize bounds what a replay holds in memory at once. Even with
	// every field at its limit, 256 messages stay under the replay limit.
	replayPageSize = 256
)

// SQLite is the Store implementation for self-hosted installs. It keeps one
// writer connection (SQLite allows one writer at a time anyway) and a small
// pool of read-only connections, which WAL mode lets run alongside writes.
type SQLite struct {
	path        string
	writer      *sql.DB
	reader      *sql.DB
	replayLimit int64 // ReplayLimit; smaller in tests
	pageSize    int
	onClose     []func() error
	// fileLink finds a stored file's link by its key (SetFileLinks).
	fileLink func(key string) (string, bool)
	// watch is DataVersion's own connection (sqlite_access.go).
	watch accessWatch
}

// SetFileLinks gives the store where to find a file's link by its key (the
// attachments directory: attach.Service.Link), so the messages it reads
// carry their file's link (Attachment.Link). Set it before serving.
func (s *SQLite) SetFileLinks(link func(key string) (string, bool)) { s.fileLink = link }

// linkFile fills in m's file link, if the server has the file.
func (s *SQLite) linkFile(m *Message) {
	if a := m.Attachment; a != nil && a.FileID != "" && s.fileLink != nil {
		if link, ok := s.fileLink(a.FileID); ok {
			a.Link = link
		}
	}
}

// OnClose adds f to what Close does after closing the database.
func (s *SQLite) OnClose(f func() error) {
	s.onClose = append(s.onClose, f)
}

var _ Store = (*SQLite)(nil)

// OpenSQLite opens (creating if needed) the database at path and applies
// pending migrations, without a copy first (OpenSQLiteWith takes one).
func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	return OpenSQLiteWith(ctx, path, OpenOptions{})
}

// openMigrated applies pending migrations through writer and opens the
// reader pool.
func openMigrated(ctx context.Context, path string, writer *sql.DB) (*SQLite, error) {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		_ = writer.Close()
		return nil, err
	}
	if err := migrate(ctx, writer, sub, time.Now().Unix()); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	reader, err := sql.Open("sqlite", sqliteDSN(path,
		"busy_timeout(5000)", "foreign_keys(1)", "query_only(1)"))
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	reader.SetMaxOpenConns(readerPoolSize)
	return &SQLite{path: path, writer: writer, reader: reader, replayLimit: ReplayLimit, pageSize: replayPageSize}, nil
}

// sqliteDSN builds a modernc.org/sqlite DSN. _txlock=immediate makes every
// transaction take the write lock up front, so two writers queue on
// busy_timeout instead of failing halfway through.
func sqliteDSN(path string, pragmas ...string) string {
	q := url.Values{}
	for _, p := range pragmas {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate")
	return "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + q.Encode()
}

// Close closes both connection pools.
func (s *SQLite) Close() error {
	errs := []error{s.watch.close(), s.reader.Close(), s.writer.Close()}
	for _, f := range s.onClose {
		errs = append(errs, f())
	}
	s.onClose = nil
	return errors.Join(errs...)
}

// Ping checks the database file through the OS and then runs a real query.
//
// The file check matters: open connections keep working after the file is
// deleted or made unreadable, and SQLite even reuses an already-open file
// descriptor for new connections in the same process, so a query alone would
// report a broken install as healthy.
func (s *SQLite) Ping(ctx context.Context) error {
	f, err := os.Open(filepath.Clean(s.path))
	if err != nil {
		return fmt.Errorf("ping: %w", err)
	}
	header := make([]byte, len(sqliteHeader))
	_, err = io.ReadFull(f, header)
	_ = f.Close()
	if err != nil || string(header) != sqliteHeader {
		return fmt.Errorf("ping: %s is not a readable SQLite database", s.path)
	}
	var n int
	if err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
		return fmt.Errorf("ping %s: %w", s.path, err)
	}
	if n == 0 {
		return fmt.Errorf("ping %s: no migrations recorded", s.path)
	}
	return nil
}

const sqliteHeader = "SQLite format 3\x00"

// DefaultWorkspace returns the workspace named "default".
func (s *SQLite) DefaultWorkspace(ctx context.Context) (Workspace, error) {
	var w Workspace
	err := s.reader.QueryRowContext(ctx,
		`SELECT id, name, created_at, plan FROM workspaces WHERE name = $1`, "default").
		Scan(&w.ID, &w.Name, &w.CreatedAt, &w.Plan)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	return w, err
}

// InsertMessage stores m and sets m.Seq, and puts it in its repeats group
// (sets m.Group) in the same transaction.
func (s *SQLite) InsertMessage(ctx context.Context, m *Message) error {
	tags, err := json.Marshal(nonNil(m.Tags))
	if err != nil {
		return err
	}
	actions := []byte(m.Actions)
	if len(actions) == 0 {
		actions = []byte("[]")
	}
	var priority any // NULL when the publisher did not set one
	if m.Priority != 0 {
		priority = m.Priority
	}
	attachment, err := encodeAttachment(m.Attachment)
	if err != nil {
		return err
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertMessage(ctx, tx, m, priority, string(tags), string(actions), attachment); err != nil {
		return err
	}
	return tx.Commit()
}

// insertMessage stores m through q, a transaction, and groups it there.
func insertMessage(ctx context.Context, q queryer, m *Message, priority any, tags, actions, attachment string) error {
	if err := q.QueryRowContext(ctx, `
		INSERT INTO messages (id, workspace_id, topic_id, time, expires, sequence_id, title, body,
		                      priority, tags, click, icon, actions, markdown, sender_ip, size, attachment, scheduled, event)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
		RETURNING seq`,
		m.ID, m.WorkspaceID, m.TopicID, m.Time, m.Expires, m.SequenceID, m.Title, m.Body,
		priority, tags, m.Click, m.Icon, actions, m.Markdown, m.SenderIP, m.Size, attachment, m.Scheduled, m.EventName(),
	).Scan(&m.Seq); err != nil {
		return err
	}
	return groupMessage(ctx, q, m)
}

func encodeAttachment(a *Attachment) (string, error) {
	if a == nil {
		return "", nil
	}
	b, err := json.Marshal(a)
	return string(b), err
}

// delivered is the condition for a row that has been delivered: not one
// waiting for its time (M6b). ntfy's replays see these, events included.
const delivered = `m.scheduled = 0`

// visible is a delivered message, not a clear or delete event: what
// Skirl's own readers see.
const visible = delivered + ` AND m.event = 'message'`

// newest is a message no later version of its sequence replaces: the
// inbox shows one row per sequence. A message's sequence is its
// sequence_id, or its id when it has none; a later version always names it.
const newest = `NOT EXISTS (SELECT 1 FROM messages n WHERE n.topic_id = m.topic_id
	AND n.sequence_id = (CASE WHEN m.sequence_id = '' THEN m.id ELSE m.sequence_id END)
	AND n.seq > m.seq AND n.event = 'message' AND n.scheduled = 0)`

// args collects numbered query parameters ($1, $2, ...), which both SQLite
// and PostgreSQL accept.
type args []any

func (a *args) add(v any) string {
	*a = append(*a, v)
	return "$" + strconv.Itoa(len(*a))
}

// replayWhere is the condition every replay query shares: unexpired, not
// deleted, stored before the plan, and within the since window, all as
// the plan fixed them. Nothing in it is looked up again while the replay
// runs: a message deleted after the stream said "open" must not move
// where the replay starts.
func replayWhere(p *ReplayPlan, a *args) string {
	q := p.Query
	w := `m.expires > ` + a.add(q.Now) + ` AND m.deleted_at IS NULL AND m.seq <= ` + a.add(p.HighWater)
	if !q.Scheduled {
		w += ` AND ` + delivered
	}
	switch q.Since.Kind {
	case SinceTime:
		w += ` AND m.time >= ` + a.add(q.Since.Time)
	case SinceID:
		w += ` AND m.seq > ` + a.add(p.sinceSeq)
	}
	return w
}

// sinceSeq is where since=<id> starts: the message's seq, or where a
// deleted one was. An ID never seen, or of a message that expired,
// replays everything, as ntfy does.
const sinceSeq = `COALESCE((SELECT seq FROM messages WHERE id = $1), (SELECT seq FROM deleted_messages WHERE id = $1), 0)`

// PlanReplay works out, per topic, where a replay starts: the oldest of the
// newest messages whose sizes fit in the replay limit. It reads only time,
// seq and size, newest first, and stops as soon as the budget is spent, as
// ntfy does (always keeping at least one message).
func (s *SQLite) PlanReplay(ctx context.Context, q MessageQuery) (*ReplayPlan, error) {
	p := &ReplayPlan{Query: q, from: make(map[int64]position)}
	if q.Since.Kind == SinceNone || len(q.TopicIDs) == 0 {
		return p, nil
	}
	// The newest seq and where since=<id> starts, in one statement: one
	// snapshot of the database.
	if err := s.reader.QueryRowContext(ctx, `SELECT COALESCE((SELECT MAX(seq) FROM messages), 0), `+sinceSeq,
		q.Since.ID).Scan(&p.HighWater, &p.sinceSeq); err != nil {
		return nil, err
	}
	if q.Since.Kind == SinceLatest {
		// One message per topic always fits; which one is chosen now.
		latest, err := s.latestSeqs(ctx, p)
		if err != nil {
			return nil, err
		}
		p.latest = latest
		return p, nil
	}
	for _, topicID := range q.TopicIDs {
		from, truncated, err := s.cutoff(ctx, topicID, p)
		if err != nil {
			return nil, err
		}
		if truncated {
			p.Truncated = true
			p.from[topicID] = from
		}
	}
	return p, nil
}

func (s *SQLite) cutoff(ctx context.Context, topicID int64, p *ReplayPlan) (position, bool, error) {
	var a args
	//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated; every value is bound
	query := `SELECT m.time, m.seq, m.size FROM messages m
		WHERE m.topic_id = ` + a.add(topicID) + ` AND ` + replayWhere(p, &a) + `
		ORDER BY m.time DESC, m.seq DESC`
	rows, err := s.reader.QueryContext(ctx, query, a...)
	if err != nil {
		return position{}, false, err
	}
	defer rows.Close()
	var total int64
	var oldest position
	kept := 0
	for rows.Next() {
		var p position
		var size int64
		if err := rows.Scan(&p.time, &p.seq, &size); err != nil {
			return position{}, false, err
		}
		if kept > 0 && total+size > s.replayLimit {
			return oldest, true, nil
		}
		total += size
		oldest = p
		kept++
	}
	return position{}, false, rows.Err()
}

const messageColumns = `m.seq, m.id, m.workspace_id, m.topic_id, t.name, m.time, m.expires, m.sequence_id,
	m.title, m.body, m.priority, m.tags, m.click, m.icon, m.actions, m.markdown, m.sender_ip, m.size, m.attachment, m.scheduled, m.event`

// Replay streams the planned messages to fn, oldest first, one page at a
// time. No page is held while fn runs on the next one.
func (s *SQLite) Replay(ctx context.Context, p *ReplayPlan, fn func(*Message) error) error {
	q := p.Query
	if q.Since.Kind == SinceNone || len(q.TopicIDs) == 0 {
		return nil
	}
	if q.Since.Kind == SinceLatest {
		page, err := s.latest(ctx, p)
		if err != nil {
			return err
		}
		return each(page, fn)
	}
	var after *position
	for {
		page, err := s.page(ctx, p, after)
		if err != nil {
			return err
		}
		if err := each(page, fn); err != nil {
			return err
		}
		if len(page) < s.pageSize {
			return nil
		}
		last := page[len(page)-1]
		after = &position{time: last.Time, seq: last.Seq}
	}
}

func each(ms []*Message, fn func(*Message) error) error {
	for _, m := range ms {
		if err := fn(m); err != nil {
			return err
		}
	}
	return nil
}

func topicList(ids []int64, a *args) string {
	ph := make([]string, len(ids))
	for i, id := range ids {
		ph[i] = a.add(id)
	}
	return strings.Join(ph, ", ")
}

func (s *SQLite) page(ctx context.Context, p *ReplayPlan, after *position) ([]*Message, error) {
	var a args
	where := `m.topic_id IN (` + topicList(p.Query.TopicIDs, &a) + `) AND ` + replayWhere(p, &a)
	for topicID, from := range p.from {
		where += ` AND (m.topic_id <> ` + a.add(topicID) + ` OR m.time > ` + a.add(from.time) +
			` OR (m.time = ` + a.add(from.time) + ` AND m.seq >= ` + a.add(from.seq) + `))`
	}
	if after != nil {
		where += ` AND (m.time > ` + a.add(after.time) + ` OR (m.time = ` + a.add(after.time) +
			` AND m.seq > ` + a.add(after.seq) + `))`
	}
	query := `SELECT ` + messageColumns + ` FROM messages m JOIN topics t ON t.id = m.topic_id
		WHERE ` + where + ` ORDER BY m.time, m.seq LIMIT ` + a.add(s.pageSize)
	return s.query(ctx, query, a)
}

// latestSeqs picks, when the plan is made, each topic's newest message.
func (s *SQLite) latestSeqs(ctx context.Context, p *ReplayPlan) ([]int64, error) {
	var a args
	where := `m.topic_id IN (` + topicList(p.Query.TopicIDs, &a) + `) AND ` + replayWhere(p, &a)
	//nolint:gosec // G202: only fixed SQL and $N placeholders are concatenated; every value is bound
	rows, err := s.reader.QueryContext(ctx, `SELECT seq FROM (SELECT m.seq,
			ROW_NUMBER() OVER (PARTITION BY m.topic_id ORDER BY m.time DESC, m.seq DESC) AS rn
		FROM messages m WHERE `+where+`) WHERE rn = 1`, a...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			return nil, err
		}
		out = append(out, seq)
	}
	return out, rows.Err()
}

// latest reads the messages the plan picked; one deleted since is left
// out (its delete arrives live).
func (s *SQLite) latest(ctx context.Context, p *ReplayPlan) ([]*Message, error) {
	if len(p.latest) == 0 {
		return nil, nil
	}
	var a args
	where := `m.seq IN (` + topicList(p.latest, &a) + `) AND ` + replayWhere(p, &a)
	return s.query(ctx, `SELECT `+messageColumns+` FROM messages m JOIN topics t ON t.id = m.topic_id
		WHERE `+where+` ORDER BY m.time, m.seq`, a)
}

func (s *SQLite) query(ctx context.Context, query string, a args) ([]*Message, error) {
	rows, err := s.reader.QueryContext(ctx, query, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err == nil {
			s.linkFile(m)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// scanMessage reads one row of messageColumns, then extra.
func scanMessage(rows *sql.Rows, extra ...any) (*Message, error) {
	m := &Message{}
	var tags, actions, attachment string
	var priority sql.NullInt64
	dest := append([]any{&m.Seq, &m.ID, &m.WorkspaceID, &m.TopicID, &m.Topic, &m.Time, &m.Expires,
		&m.SequenceID, &m.Title, &m.Body, &priority, &tags, &m.Click, &m.Icon, &actions,
		&m.Markdown, &m.SenderIP, &m.Size, &attachment, &m.Scheduled, &m.Event}, extra...)
	if err := rows.Scan(dest...); err != nil {
		return nil, err
	}
	if attachment != "" {
		m.Attachment = &Attachment{}
		if err := json.Unmarshal([]byte(attachment), m.Attachment); err != nil {
			return nil, fmt.Errorf("message %s: attachment: %w", m.ID, err)
		}
	}
	m.Priority = int(priority.Int64)
	if m.Event == EventMessage {
		m.Event = "" // a message; EventName says so
	}
	if err := json.Unmarshal([]byte(tags), &m.Tags); err != nil {
		return nil, fmt.Errorf("message %s: tags: %w", m.ID, err)
	}
	if len(m.Tags) == 0 {
		m.Tags = nil
	}
	if actions != "[]" && actions != "" {
		m.Actions = json.RawMessage(actions)
	}
	return m, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
