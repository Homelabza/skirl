// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skirl backup and skirl restore, as typed: a database alone and an
// archive, flags before or after the file, and the refusals.
func TestBackupAndRestoreCommands(t *testing.T) {
	dir := t.TempDir()
	if code := run([]string{"user", "add", "--data-dir", dir, "--admin", "ann", "--password-stdin"}, strings.NewReader("a-long-password-1\n"), io.Discard, io.Discard, env(nil)); code != 0 {
		t.Fatalf("user add: exit %d", code)
	}
	out := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"backup", filepath.Join(out, "db.sqlite"), "--data-dir", dir}, nil, &stdout, &stderr, env(nil)); code != 0 {
		t.Fatalf("backup: exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "password hashes") || !strings.Contains(stdout.String(), "--with-attachments") {
		t.Errorf("backup said: %s", stdout.String())
	}
	if code := run([]string{"backup", "--with-attachments", filepath.Join(out, "all.tar.gz")}, nil, io.Discard, &stderr, env(map[string]string{"SKIRL_DATA_DIR": dir})); code != 0 {
		t.Fatalf("backup archive: exit %d: %s", code, stderr.String())
	}
	if code := run([]string{"backup", filepath.Join(out, "db.sqlite"), "--data-dir", dir}, nil, io.Discard, io.Discard, env(nil)); code != 1 {
		t.Errorf("backup over an existing file: exit %d", code)
	}
	for _, f := range []string{"db.sqlite", "all.tar.gz"} {
		fresh := filepath.Join(t.TempDir(), "data")
		stdout.Reset()
		if code := run([]string{"restore", "--data-dir", fresh, filepath.Join(out, f)}, nil, &stdout, &stderr, env(nil)); code != 0 {
			t.Fatalf("restore %s: exit %d: %s", f, code, stderr.String())
		}
		stdout.Reset()
		if code := run([]string{"user", "list", "--data-dir", fresh}, nil, &stdout, io.Discard, env(nil)); code != 0 || !strings.Contains(stdout.String(), "ann") {
			t.Errorf("%s restored: exit %d, users %q", f, code, stdout.String())
		}
		stderr.Reset()
		if code := run([]string{"restore", "--data-dir", fresh, filepath.Join(out, f)}, nil, io.Discard, &stderr, env(nil)); code != 1 || !strings.Contains(stderr.String(), "--force") {
			t.Errorf("restore over data: exit %d: %s", code, stderr.String())
		}
		if code := run([]string{"restore", "--force", "--data-dir", fresh, filepath.Join(out, f)}, nil, io.Discard, &stderr, env(nil)); code != 0 {
			t.Errorf("restore --force: exit %d: %s", code, stderr.String())
		}
	}
	if code := run([]string{"backup"}, nil, io.Discard, io.Discard, env(nil)); code != 2 {
		t.Errorf("backup without a file: exit %d", code)
	}
	if info, err := os.Stat(filepath.Join(out, "db.sqlite")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("backup file mode: %v %v", info.Mode(), err)
	}
}

// skirl health: 0 for a 200 from /v1/health on the listen address (a
// wildcard host meaning this machine), 1 otherwise.
func TestHealthCommand(t *testing.T) {
	healthy := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/health" || !healthy {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"healthy":true}`))
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if code := run([]string{"health", "--listen", ":" + port}, nil, io.Discard, io.Discard, env(nil)); code != 0 {
		t.Errorf("healthy: exit %d", code)
	}
	if code := run([]string{"health"}, nil, io.Discard, io.Discard, env(map[string]string{"SKIRL_LISTEN": "0.0.0.0:" + port})); code != 0 {
		t.Errorf("healthy via SKIRL_LISTEN: exit %d", code)
	}
	healthy = false
	if code := run([]string{"health", "--listen", "127.0.0.1:" + port}, nil, io.Discard, io.Discard, env(nil)); code != 1 {
		t.Errorf("unhealthy: exit %d", code)
	}
	srv.Close()
	if code := run([]string{"health", "--listen", "127.0.0.1:" + port, "--timeout", "1s"}, nil, io.Discard, io.Discard, env(nil)); code != 1 {
		t.Errorf("nothing listening: exit %d", code)
	}
}
