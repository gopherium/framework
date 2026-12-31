// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package sqlite_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/gopherium/framework/dbkit/sqlite"
)

func TestOpenRejectsAPathThatIsNotARegularFile(t *testing.T) {
	t.Parallel()

	pipe := filepath.Join(t.TempDir(), "site.db")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatalf("Mkfifo() error = %v, want nil", err)
	}
	for _, path := range []string{pipe, os.DevNull} {
		db, err := sqlite.Open("sqlite:"+path, testOptions())

		want := "dbkit: the database path " + path + " is not a regular file"
		if err == nil || err.Error() != want || db != nil {
			t.Errorf("Open() = %v, %v, want nil and %q", db, err, want)
		}
	}
}
