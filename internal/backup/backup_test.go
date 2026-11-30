// SPDX-License-Identifier: AGPL-3.0-only

package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/homelabza/skirl/internal/server"
	"github.com/homelabza/skirl/internal/store"
)

var testWeb = fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>skirl</title>")}}

type running struct {
	base string
	stop func()
}

// start runs a real server on dir, on a loopback port.
// setupToken is the servers' SKIRL_SETUP_TOKEN, which the first admin needs.
const setupToken = "backup-test-setup-token-0123456789"

func start(t *testing.T, dir string) *running {
	t.Helper()
	s, err := server.New(server.Config{DataDir: dir, Mode: server.ModeSelfHosted, NoRateLimit: true, SetupToken: setupToken}, testWeb, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = s.Serve(ctx, ln); close(done) }()
	var once sync.Once
	r := &running{base: "http://" + ln.Addr().String(), stop: func() {
		once.Do(func() { cancel(); <-done; _ = s.Close() })
	}}
	t.Cleanup(r.stop)
	return r
}

func secret(t *testing.T) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (r *running) do(t *testing.T, method, path, user, pass, body string, h map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, r.base+path, strings.NewReader(body))
	if user != "" {
		req.SetBasicAuth(user, pass)
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// Back up under write load with the attachments, restore into a fresh
// directory, start a server there: the messages are a whole prefix of
// what was published, the sign-in works and the file downloads
// (docs/specs/R1.md, section 2).
func TestBackupUnderLoadRestoresToAWorkingServer(t *testing.T) {
	dir := t.TempDir()
	srv := start(t, dir)
	pass := secret(t)
	if code, body := srv.do(t, http.MethodPost, "/api/v1/setup/admin", "", "", fmt.Sprintf(`{"username":"ann","password":%q}`, pass), map[string]string{"Content-Type": "application/json", "X-Setup-Token": setupToken}); code != 201 {
		t.Fatalf("admin: %d %s", code, body)
	}
	code, body := srv.do(t, http.MethodPut, "/load", "ann", pass, "the attached report", map[string]string{"Filename": "report.txt"})
	if code != 200 {
		t.Fatalf("attachment: %d %s", code, body)
	}
	var withFile struct {
		Attachment struct{ URL string } `json:"attachment"`
	}
	_ = json.Unmarshal([]byte(body), &withFile)

	// Publish as fast as one client can while the backup is taken.
	var published atomic.Int64
	stopLoad := make(chan struct{})
	loadDone := make(chan struct{})
	go func() {
		defer close(loadDone)
		for i := 1; ; i++ {
			select {
			case <-stopLoad:
				return
			default:
			}
			if code, _ := srv.do(t, http.MethodPost, "/load", "ann", pass, fmt.Sprintf("message %d", i), nil); code == 200 {
				published.Store(int64(i))
			}
		}
	}()
	for published.Load() < 100 {
		_, _ = srv.do(t, http.MethodGet, "/v1/health", "", "", "", nil)
	}
	before := published.Load()
	dest := filepath.Join(t.TempDir(), "skirl-backup.tar.gz")
	sum, err := Create(context.Background(), dir, dest, "test", true)
	if err != nil {
		t.Fatal(err)
	}
	after := published.Load() + 1 // one may be in flight
	close(stopLoad)
	<-loadDone
	srv.stop()
	if !sum.Archive || sum.Attachments != 1 || sum.Schema != store.SchemaVersion() {
		t.Errorf("summary: %+v", sum)
	}

	fresh := filepath.Join(t.TempDir(), "data")
	if _, err := Restore(context.Background(), dest, fresh, false); err != nil {
		t.Fatal(err)
	}
	again := start(t, fresh)
	code, body = again.do(t, http.MethodGet, "/load/json?poll=1", "ann", pass, "", nil)
	if code != 200 {
		t.Fatalf("poll: %d %s", code, body)
	}
	var got []string
	for line := range strings.SplitSeq(strings.TrimSpace(body), "\n") {
		var m struct{ Message string }
		_ = json.Unmarshal([]byte(line), &m)
		if strings.HasPrefix(m.Message, "message ") {
			got = append(got, m.Message)
		}
	}
	n := int64(len(got))
	t.Logf("%d messages restored: %d published before the backup began, at most %d by its end", n, before, after)
	if n < before || n > after {
		t.Fatalf("%d messages restored; %d were published before the backup began and at most %d by its end", n, before, after)
	}
	for i, m := range got {
		if m != fmt.Sprintf("message %d", i+1) {
			t.Fatalf("restored message %d is %q: not a whole prefix", i+1, m)
		}
	}
	if code, _ := again.do(t, http.MethodPost, "/api/v1/auth/login", "", "", fmt.Sprintf(`{"username":"ann","password":%q}`, pass), map[string]string{"Content-Type": "application/json"}); code != 200 {
		t.Errorf("sign-in after restore: %d", code)
	}
	u := withFile.Attachment.URL
	if i := strings.Index(u, "/file/"); i >= 0 {
		u = u[i:]
	}
	if code, body := again.do(t, http.MethodGet, u, "ann", pass, "", nil); code != 200 || body != "the attached report" {
		t.Errorf("attachment after restore: %d %q", code, body)
	}
}

// Restoring refuses while a server runs on the data dir, and over data
// without --force.
func TestRestoreRefusesARunningServerAndExistingData(t *testing.T) {
	dir := t.TempDir()
	srv := start(t, dir)
	dest := filepath.Join(t.TempDir(), "skirl.db")
	if _, err := Create(context.Background(), dir, dest, "test", false); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(context.Background(), dest, dir, true); !errors.Is(err, server.ErrDataDirInUse) {
		t.Fatalf("while running: %v", err)
	}
	srv.stop()
	if _, err := Restore(context.Background(), dest, dir, false); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("over data: %v", err)
	}
	if _, err := Restore(context.Background(), dest, dir, true); err != nil {
		t.Fatalf("with force: %v", err)
	}
	start(t, dir) // and it starts
}

func archive(t *testing.T, entries map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "evil.tar.gz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, body := range entries {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
	return p
}

// An archive cannot write outside the data directory or add other files.
func TestRestoreRefusesPathsOutsideTheBackup(t *testing.T) {
	for _, name := range []string{"../escape", "/abs/path", "attachments/../../escape", "skirl.lock", "attachments\\x"} {
		dir := filepath.Join(t.TempDir(), "data")
		_, err := Restore(context.Background(), archive(t, map[string]string{name: "x"}), dir, false)
		if err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("%q: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape")); err == nil {
			t.Errorf("%q escaped", name)
		}
	}
}

// A backup from a newer release, or not a database at all, is refused.
func TestRestoreRefusesNewerAndBrokenBackups(t *testing.T) {
	dir := t.TempDir()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(dir, server.DatabaseFile))
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	dest := filepath.Join(t.TempDir(), "skirl.db")
	if _, err := Create(context.Background(), dir, dest, "test", false); err != nil {
		t.Fatal(err)
	}
	if err := markNewer(dest); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(context.Background(), dest, filepath.Join(t.TempDir(), "d"), false); !store.IsNewerSchema(err) {
		t.Errorf("newer: %v", err)
	}
	junk := filepath.Join(t.TempDir(), "junk.db")
	_ = os.WriteFile(junk, []byte("not a database"), 0o600)
	if _, err := Restore(context.Background(), junk, filepath.Join(t.TempDir(), "d"), false); err == nil {
		t.Error("junk restored")
	}
}

// markNewer records a migration this binary does not have.
func markNewer(path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	_, err = db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (9999, 0)`)
	return err
}

// The copy a server takes before migrating restores, and a server starts
// on it (docs/specs/R1.md, acceptance). The older database is a real one,
// test.11's (internal/store/testdata/test11.db, schema 17). Before SEC3 it
// was made by forgetting the newest migration of a new database, which
// leaves what that migration made in a database that says it is one older:
// restore now refuses such a database (SEC1 DATA5), as no Skirl makes one.
func TestPreMigrationCopyRestores(t *testing.T) {
	const pw = "fixture-password-not-real-1" // test11-fill.mjs's
	dir := t.TempDir()
	for _, s := range []string{"", "-wal", "-shm"} {
		if b, err := os.ReadFile("../store/testdata/test11.db" + s); err == nil {
			if err := os.WriteFile(filepath.Join(dir, server.DatabaseFile+s), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The fixture's push keys are not keys: this server makes a pair.
	db, err := sql.Open("sqlite", filepath.Join(dir, server.DatabaseFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM settings WHERE key LIKE 'push.vapid_%'`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	// Its messages are as live as on the day it was made (madeToday).
	madeToday(t, filepath.Join(dir, server.DatabaseFile), time.Now())

	start(t, dir).stop() // the upgrade: a copy, then the migrations
	copies, _ := filepath.Glob(filepath.Join(dir, server.BackupsDir, "skirl-before-*.db"))
	if len(copies) != 1 {
		t.Fatalf("copies: %v", copies)
	}
	fresh := filepath.Join(t.TempDir(), "data")
	sum, err := Restore(context.Background(), copies[0], fresh, false)
	if err != nil || sum.Schema != 17 {
		t.Fatalf("restore: %+v %v; want schema 17", sum, err)
	}
	again := start(t, fresh)
	if code, body := again.do(t, http.MethodGet, "/alerts/json?poll=1", "owner", pw, "", nil); code != 200 || !strings.Contains(body, "Volume 2 is at 98%.") {
		t.Errorf("after restoring the copy: %d %s", code, body)
	}
}
