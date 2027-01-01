// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package sqlite

import (
	"errors"
	"io/fs"

	"golang.org/x/sys/unix"
)

// checkWritable returns the error of the system when it denies this process a write to the file or folder at path.
func checkWritable(path string) error {
	err := writeAccess(path)
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, unix.EROFS) {
		return err
	}
	return nil
}
