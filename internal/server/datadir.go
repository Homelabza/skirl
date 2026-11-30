// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// prepareDataDir creates dir if needed, checks that it is writable, and
// returns its absolute path. Failing here gives a clear message for the usual
// Docker mistake (a bind mount the container user cannot write to).
func prepareDataDir(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("data dir: empty path")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("data dir %s: %w", dir, err)
	}
	// 0700: the directory holds the database and, later, generated secrets.
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return "", fmt.Errorf("create data dir: %w", err)
	}
	f, err := os.CreateTemp(abs, ".write-check-*")
	if err != nil {
		return "", fmt.Errorf("data dir %s is not writable: %w", abs, err)
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("data dir %s: %w", abs, err)
	}
	if err := os.Remove(name); err != nil {
		return "", fmt.Errorf("data dir %s: %w", abs, err)
	}
	return abs, nil
}
