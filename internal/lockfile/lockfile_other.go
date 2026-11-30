// SPDX-License-Identifier: AGPL-3.0-only

//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly || windows)

package lockfile

// lock is a no-op where neither flock nor Windows sharing modes exist.
func lock(string) (func() error, error) {
	return func() error { return nil }, nil
}
