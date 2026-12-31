// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package sqlite

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// accessCall is what a check asked faccessat.
type accessCall struct {
	// folder is the folder a relative path starts from.
	folder int
	// path is the path asked about.
	path string
	// mode is the access asked for.
	mode uint32
	// flags are the flags of the call.
	flags int
}

// swapFaccessat puts a faccessat that answers answer in place until the test ends, and returns what it was asked.
func swapFaccessat(t *testing.T, answer error) *[]accessCall {
	t.Helper()
	originalFaccessat := faccessat
	t.Cleanup(func() { faccessat = originalFaccessat })
	calls := &[]accessCall{}
	faccessat = func(folder int, path string, mode uint32, flags int) error {
		*calls = append(*calls, accessCall{folder, path, mode, flags})
		return answer
	}
	return calls
}

func TestCheckWritableAsksForTheEffectiveUser(t *testing.T) {
	calls := swapFaccessat(t, nil)

	err := checkWritable("/srv/site/site.db")

	want := accessCall{unix.AT_FDCWD, "/srv/site/site.db", unix.W_OK, unix.AT_EACCESS}
	if err != nil || len(*calls) != 1 || (*calls)[0] != want {
		t.Errorf("checkWritable() = %v after the calls %v, want nil after %v", err, *calls, want)
	}
}

func TestCheckWritableReturnsOnlyADeniedWrite(t *testing.T) {
	cases := []struct {
		// answer is what the system answers.
		answer error
		// want is what checkWritable returns.
		want error
	}{
		{unix.EACCES, unix.EACCES},
		{unix.EROFS, unix.EROFS},
		{unix.ENOSYS, nil},
		{unix.EPERM, nil},
		{unix.EINVAL, nil},
		{unix.ENOENT, nil},
	}
	for _, tc := range cases {
		swapFaccessat(t, tc.answer)

		if err := checkWritable("/srv/site/site.db"); err != tc.want {
			t.Errorf("checkWritable() = %v after the answer %v, want %v", err, tc.answer, tc.want)
		}
	}
}

func TestOpenAsksTheSystemAndNotTheMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, nil, 0o444); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}
	swapFaccessat(t, nil)

	db, err := Open("sqlite:"+path, internalOptions())

	if err != nil {
		t.Fatalf("Open() error = %v, want nil when the system grants the write", err)
	}
	if err := db.Close(); err != nil {
		t.Errorf("Close() error = %v, want nil", err)
	}
}

func TestOpenRejectsAFileOnAReadOnlyFileSystem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}
	swapFaccessat(t, unix.EROFS)

	db, err := Open("sqlite:"+path, internalOptions())

	want := "dbkit: this process cannot write the database file " + path + ": read-only file system"
	if err == nil || err.Error() != want || db != nil {
		t.Errorf("Open() = %v, %v, want nil and %q", db, err, want)
	}
}
