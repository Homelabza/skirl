// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/homelabza/skirl/internal/store"
)

// Two servers never share a data directory; the lock goes with the first.
func TestSecondServerOnTheSameDataDirIsRefused(t *testing.T) {
	dir := t.TempDir()
	first := newTestServer(t, dir)
	if _, err := New(Config{DataDir: dir, Mode: ModeSelfHosted}, testWeb, discardLogger()); !errors.Is(err, ErrDataDirInUse) {
		t.Fatalf("second server: %v", err)
	}
	if _, err := LockDataDir(dir); !errors.Is(err, ErrDataDirInUse) {
		t.Fatalf("lock while running: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	release, err := LockDataDir(dir)
	if err != nil {
		t.Fatalf("lock after close: %v", err)
	}
	_ = release()
}

// A database a newer release used is refused, naming both versions, and the
// lock is let go.
func TestNewRefusesANewerDatabase(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, dir)
	_ = s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, DatabaseFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (99, 0)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	_, err = New(Config{DataDir: dir, Mode: ModeSelfHosted}, testWeb, discardLogger())
	if !store.IsNewerSchema(err) || !strings.Contains(err.Error(), "99") || !strings.Contains(err.Error(), "newer release") {
		t.Fatalf("err = %v", err)
	}
	release, err := LockDataDir(dir)
	if err != nil {
		t.Fatalf("lock left held: %v", err)
	}
	_ = release()
}
