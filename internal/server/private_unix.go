// SPDX-License-Identifier: AGPL-3.0-only

//go:build unix

package server

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// owner is ", owned by uid N" when that is not the user Skirl runs as.
func owner(info fs.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) == os.Geteuid() {
		return ""
	}
	return fmt.Sprintf(", owned by uid %d", st.Uid)
}

// userDesc names the user Skirl runs as.
func userDesc() string { return fmt.Sprintf("uid %d", os.Geteuid()) }
