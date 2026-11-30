// SPDX-License-Identifier: AGPL-3.0-only

// Package lockfile holds an exclusive, advisory lock on a file for as long
// as a process runs: the operating system drops it when the process ends,
// however it ends, so a crash never leaves a stale lock. Skirl's server holds
// one on its data directory, so that two servers never share one and
// skirl restore can tell that a server is running.
package lockfile

import "errors"

// ErrLocked: another process holds the lock.
var ErrLocked = errors.New("locked by another process")

// Lock takes the lock on path, creating the file if needed. It does not
// wait: if another process holds it, it returns ErrLocked. Release lets go.
func Lock(path string) (release func() error, err error) {
	return lock(path)
}
