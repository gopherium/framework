// SPDX-License-Identifier: Apache-2.0

package sqlite

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

var (
	// faccessat asks the system about an access of the real user.
	faccessat = unix.Faccessat
	// capget reads the capabilities of the process.
	capget = unix.Capget
	// getuid returns the real user id of the process.
	getuid = os.Getuid
	// getgid returns the real group id of the process.
	getgid = os.Getgid
	// getegid returns the effective group id of the process.
	getegid = os.Getegid
)

// writeAccess returns the error of a write of the real user to path, or nil when it may not hold for this process.
func writeAccess(path string) error {
	if faccessat(unix.AT_FDCWD, path, unix.F_OK, 0) != nil {
		return nil
	}
	err := faccessat(unix.AT_FDCWD, path, unix.W_OK, 0)
	if errors.Is(err, unix.EACCES) && hasMoreRightsThanRealUser() {
		return nil
	}
	return err
}

// hasMoreRightsThanRealUser reports whether this process may write where the system denies it to its real user.
func hasMoreRightsThanRealUser() bool {
	if getuid() != geteuid() || getgid() != getegid() {
		return true
	}
	return getuid() != 0 && isCapDacOverrideSet()
}

// isCapDacOverrideSet reports whether this process has the capability to write any file, or true when it cannot tell.
func isCapDacOverrideSet() bool {
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var data [2]unix.CapUserData
	err := capget(&hdr, &data[0])
	return err != nil || data[0].Effective&(1<<unix.CAP_DAC_OVERRIDE) != 0
}
