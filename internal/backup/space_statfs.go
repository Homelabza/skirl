// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux || darwin || freebsd

package backup

import "syscall"

// freeSpace is the space an ordinary user may still write on dir's file
// system; false when it cannot be known.
func freeSpace(dir string) (uint64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return whole(st.Bavail) * whole(st.Bsize), true
}

// whole is n as a uint64: the fields' types differ between systems.
func whole[T int32 | int64 | uint32 | uint64](n T) uint64 {
	if n < 0 {
		return 0
	}
	return uint64(n)
}
