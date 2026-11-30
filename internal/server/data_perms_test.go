// SPDX-License-Identifier: AGPL-3.0-only

//go:build unix

package server

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/homelabza/skirl/internal/diagnostics"
)

// SEC1 DATA3. Attacker 8 (another local user on the host). The data
// directory was made 0700 only when Skirl created it; a directory that
// already existed (a bind mount, `mkdir data` first, the image's /data,
// which was 0755) kept its mode, and SQLite created skirl.db, -wal and
// -shm 0644 under the usual umask. The database holds the push private
// key, password hashes, every message and every attachment id. Passing
// means the data directory and the database files are readable by their
// owner only, whatever the umask and the directory's mode.
func TestSEC1_DATA3_DatabaseFilesWorldReadable(t *testing.T) {
	old := syscall.Umask(0o022) // the common default
	t.Cleanup(func() { syscall.Umask(old) })
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o755); err != nil { // an existing directory, as a bind mount gives
		t.Fatal(err)
	}
	s, err := New(Config{DataDir: dir, Mode: ModeSelfHosted}, testWeb, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for _, name := range []string{".", DatabaseFile, DatabaseFile + "-wal", DatabaseFile + "-shm", LockFile} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("%s is %v: readable by group/others (the directory was %v)", name, perm, os.FileMode(0o755))
		}
	}
}

// An install from before SEC2: the directory, the database, the
// attachments and the pre-migration copies readable by everyone. The start
// makes them private, says so, follows no link out of the directory, and
// Diagnostics then finds nothing to warn about.
func TestStartMakesAnOldDataDirPrivate(t *testing.T) {
	old := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(old) })
	dir := filepath.Join(t.TempDir(), "data")
	s, err := New(Config{DataDir: dir, Mode: ModeSelfHosted}, testWeb, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	outside := filepath.Join(t.TempDir(), "elsewhere.txt")
	if err := os.WriteFile(outside, []byte("not Skirl's"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".", AttachmentsDir, BackupsDir} {
		if err := os.MkdirAll(filepath.Join(dir, p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{DatabaseFile, filepath.Join(AttachmentsDir, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"), filepath.Join(BackupsDir, "skirl-before-x.db")} {
		if _, err := os.Stat(filepath.Join(dir, p)); os.IsNotExist(err) {
			if err := os.WriteFile(filepath.Join(dir, p), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chmod(filepath.Join(dir, p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(dir, AttachmentsDir, "link")); err != nil {
		t.Fatal(err)
	}
	if PrivacyProblem(dir) == "" {
		t.Fatal("Diagnostics sees nothing wrong with a 0755 data directory")
	}
	var logged bytes.Buffer
	s, err = New(Config{DataDir: dir, Mode: ModeSelfHosted}, testWeb, slog.New(slog.NewTextHandler(&logged, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.Type()&os.ModeSymlink != 0 {
			return err
		}
		if info, err := d.Info(); err == nil && info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is still %v", p, info.Mode())
		}
		return nil
	})
	if info, _ := os.Stat(outside); info.Mode().Perm() != 0o644 {
		t.Errorf("a file outside the data directory, linked from it, was changed to %v", info.Mode())
	}
	if !strings.Contains(logged.String(), "made it and its files readable by Skirl's user only") || !strings.Contains(logged.String(), "changed=6") {
		t.Errorf("the start did not say what it changed: %s", logged.String())
	}
	if p := PrivacyProblem(dir); p != "" {
		t.Errorf("after the start, Diagnostics still finds: %s", p)
	}
	// The database check warns when it does find something.
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	// Unattended, as the schedule runs it: with no device, it tries no push
	// service, so the test opens no connection to Google, Mozilla or Apple
	// (RC1, 1.3: it did, asked as an admin would).
	run, err := s.diag.Run(context.Background(), diagnostics.Unattended)
	if err != nil {
		t.Fatal(err)
	}
	if c := run.Checks[0]; c.ID != "database" || c.Status != "warn" || !strings.Contains(c.Found, "readable by other users") || c.Fix == "" {
		t.Errorf("database check with a 0750 directory: %+v", c)
	}
	for _, c := range run.Checks {
		for _, svc := range c.Services {
			if !svc.NotChecked {
				t.Errorf("the run tried %s", svc.Host)
			}
		}
	}
}

// The commands that open the data directory (skirl user, token, topic,
// template) make a new one private too.
func TestCommandsMakeTheDataDirPrivate(t *testing.T) {
	old := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(old) })
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, _, err := OpenDataDir(context.Background(), dir, "test", discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if p := PrivacyProblem(dir); p != "" {
		t.Errorf("after a command opened it: %s", p)
	}
}
