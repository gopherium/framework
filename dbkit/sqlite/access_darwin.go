// SPDX-License-Identifier: Apache-2.0

package sqlite

import "golang.org/x/sys/unix"

// writeAccess returns what the system answers to a write of this process to the file or folder at path.
func writeAccess(path string) error {
	return unix.Faccessat(unix.AT_FDCWD, path, unix.W_OK, unix.AT_EACCESS)
}
