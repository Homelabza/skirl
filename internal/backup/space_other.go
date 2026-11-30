// SPDX-License-Identifier: AGPL-3.0-only

//go:build !linux && !darwin && !freebsd

package backup

// freeSpace cannot be known here (Windows): restore then relies on the
// other bounds alone (each file the size the database records).
func freeSpace(string) (uint64, bool) { return 0, false }
