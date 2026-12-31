// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package sqlite

import (
	"errors"

	"golang.org/x/sys/unix"
)

// checkWritable returns the error of the system when it denies this process a write to the file or folder at path.
func checkWritable(path string) error {
	err := faccessat(unix.AT_FDCWD, path, unix.W_OK, unix.AT_EACCESS)
	if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EROFS) {
		return err
	}
	return nil
}
