// SPDX-License-Identifier: AGPL-3.0-only

package lockfile

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The lock is between processes: a second process cannot take it while the
// first holds it, and can once the first lets go.
func TestLockExcludesAnotherProcess(t *testing.T) {
	if os.Getenv("LOCKFILE_CHILD") != "" {
		_, err := Lock(os.Getenv("LOCKFILE_CHILD"))
		if errors.Is(err, ErrLocked) {
			os.Exit(3)
		}
		if err != nil {
			os.Exit(4)
		}
		os.Exit(0)
	}
	path := filepath.Join(t.TempDir(), "skirl.lock")
	release, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	child := func() int {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLockExcludesAnotherProcess$")
		cmd.Env = append(os.Environ(), "LOCKFILE_CHILD="+path)
		err := cmd.Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0
	}
	if code := child(); code != 3 {
		t.Fatalf("while held: child exit %d, want 3 (locked)", code)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if code := child(); code != 0 {
		t.Fatalf("after release: child exit %d, want 0", code)
	}
}
