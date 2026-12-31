// SPDX-License-Identifier: Apache-2.0

package sqlite_test

import (
	"io"
	"os"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/gopherium/framework/dbkit/sqlite"
)

// openForLock returns a second handle on the file at path and closes it when the test ends.
func openForLock(t *testing.T, path string) *os.File {
	t.Helper()
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("OpenFile() error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func TestOpenKeepsTheRecordLocksOfTheProcess(t *testing.T) {
	t.Parallel()

	path := createDatabase(t, t.TempDir())
	firstByte := unix.Flock_t{Type: unix.F_WRLCK, Whence: io.SeekStart, Len: 1}
	if err := unix.FcntlFlock(openForLock(t, path).Fd(), unix.F_SETLK, &firstByte); err != nil {
		t.Fatalf("FcntlFlock(F_SETLK) error = %v, want nil", err)
	}

	db, err := sqlite.Open("sqlite:"+path, testOptions())

	if err != nil {
		t.Fatalf("Open() error = %v, want nil", err)
	}
	if err := unix.FcntlFlock(openForLock(t, path).Fd(), unix.F_OFD_GETLK, &firstByte); err != nil {
		t.Fatalf("FcntlFlock(F_OFD_GETLK) error = %v, want nil", err)
	}
	if firstByte.Type != unix.F_WRLCK {
		t.Errorf("lock type after Open() = %d, want %d, the lock taken before", firstByte.Type, unix.F_WRLCK)
	}
	if err := db.Close(); err != nil {
		t.Errorf("Close() error = %v, want nil", err)
	}
}
