// SPDX-License-Identifier: AGPL-3.0-only

//go:build windows

package lockfile

import (
	"errors"
	"syscall"
)

// ERROR_SHARING_VIOLATION: another process has the file open without sharing.
const errSharingViolation syscall.Errno = 32

// lock opens the file without sharing: no other process can open it until
// this handle closes, which Windows does when the process exits.
func lock(path string) (func() error, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if errors.Is(err, errSharingViolation) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return func() error { return syscall.CloseHandle(h) }, nil
}
