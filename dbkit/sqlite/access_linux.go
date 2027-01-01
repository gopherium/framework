// SPDX-License-Identifier: Apache-2.0

package sqlite

import (
	"errors"

	"golang.org/x/sys/unix"
)

var (
	// faccessat2 asks the system about an access, with flags, from Linux 5.8 on.
	faccessat2 = unix.Faccessat2
	// faccessat asks the system about an access of the real user, and judges the mode itself for the effective user.
	faccessat = unix.Faccessat
)

// writeAccess returns what the system answers to a write of this process to path, or nil when no call works on path.
func writeAccess(path string) error {
	switch {
	case faccessat2(unix.AT_FDCWD, path, unix.F_OK, unix.AT_EACCESS) == nil:
		return faccessat2(unix.AT_FDCWD, path, unix.W_OK, unix.AT_EACCESS)
	case faccessat(unix.AT_FDCWD, path, unix.F_OK, 0) == nil:
		return writeAccessOnOldKernel(path)
	}
	return nil
}

// writeAccessOnOldKernel returns the error of a write to path without faccessat2, judging a denial again by the mode.
func writeAccessOnOldKernel(path string) error {
	err := faccessat(unix.AT_FDCWD, path, unix.W_OK, 0)
	if errors.Is(err, unix.EACCES) {
		return faccessat(unix.AT_FDCWD, path, unix.W_OK, unix.AT_EACCESS)
	}
	return err
}
