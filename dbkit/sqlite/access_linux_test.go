// SPDX-License-Identifier: Apache-2.0

package sqlite

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// processIDs are the users and groups of a process.
type processIDs struct {
	// uid and euid are the real and the effective user.
	uid, euid int
	// gid and egid are the real and the effective group.
	gid, egid int
}

// accessAnswers is what the system answers about one path and about this process.
type accessAnswers struct {
	// findErr answers whether the real user finds the path.
	findErr error
	// writeErr answers whether the real user may write.
	writeErr error
	// ids are the users and groups of this process.
	ids processIDs
	// capabilities are the effective capabilities of this process.
	capabilities uint32
	// capgetErr answers whether this process may read its capabilities.
	capgetErr error
}

const (
	// capDacOverride is the set that holds only the capability to write any file.
	capDacOverride = 1 << unix.CAP_DAC_OVERRIDE
	// allCapabilities is the set that holds every capability.
	allCapabilities = math.MaxUint32
)

var (
	// rootIDs are the users and groups of a process of root.
	rootIDs = processIDs{}
	// nonRootIDs are the users and groups of a process of a user that is not root.
	nonRootIDs = processIDs{uid: 1000, euid: 1000, gid: 1000, egid: 1000}
)

// swapAccessCalls puts system calls that return answers in place until the test ends.
func swapAccessCalls(t *testing.T, answers accessAnswers) {
	t.Helper()
	originalFaccessat, originalCapget := faccessat, capget
	originalGetuid, originalGeteuid, originalGetgid, originalGetegid := getuid, geteuid, getgid, getegid
	t.Cleanup(func() {
		faccessat, capget = originalFaccessat, originalCapget
		getuid, geteuid, getgid, getegid = originalGetuid, originalGeteuid, originalGetgid, originalGetegid
	})
	faccessat = func(_ int, _ string, mode uint32, flags int) error {
		if flags != 0 {
			t.Errorf("faccessat() flags = %#x, want none, since flags make it ask faccessat2", flags)
		}
		if mode == unix.F_OK {
			return answers.findErr
		}
		return answers.writeErr
	}
	capget = func(_ *unix.CapUserHeader, data *unix.CapUserData) error {
		data.Effective = answers.capabilities
		return answers.capgetErr
	}
	getuid, geteuid = func() int { return answers.ids.uid }, func() int { return answers.ids.euid }
	getgid, getegid = func() int { return answers.ids.gid }, func() int { return answers.ids.egid }
}

func TestCheckWritableReturnsOnlyADeniedWrite(t *testing.T) {
	cases := []struct {
		// name names the case.
		name string
		// answers is what the system answers.
		answers accessAnswers
		// want is what checkWritable returns.
		want error
	}{
		{"a granted write", accessAnswers{ids: nonRootIDs}, nil},
		{"a denied write", accessAnswers{ids: nonRootIDs, writeErr: unix.EACCES}, unix.EACCES},
		{"a denied write of root",
			accessAnswers{ids: rootIDs, capabilities: allCapabilities, writeErr: unix.EACCES}, unix.EACCES},
		{"a denied write and other capabilities",
			accessAnswers{ids: nonRootIDs, capabilities: allCapabilities &^ capDacOverride, writeErr: unix.EACCES}, unix.EACCES},
		{"a denied real user and the capability to write any file",
			accessAnswers{ids: nonRootIDs, capabilities: capDacOverride, writeErr: unix.EACCES}, nil},
		{"a denied real user and unreadable capabilities",
			accessAnswers{ids: nonRootIDs, capgetErr: unix.EPERM, writeErr: unix.EACCES}, nil},
		{"a denied real user and another effective user",
			accessAnswers{ids: processIDs{uid: 1000, euid: 1001, gid: 1000, egid: 1000}, writeErr: unix.EACCES}, nil},
		{"a denied real user and another effective group",
			accessAnswers{ids: processIDs{uid: 1000, euid: 1000, gid: 1000, egid: 1001}, writeErr: unix.EACCES}, nil},
		{"a read-only file system", accessAnswers{ids: nonRootIDs, writeErr: unix.EROFS}, unix.EROFS},
		{"a read-only file system and the capability to write any file",
			accessAnswers{ids: nonRootIDs, capabilities: capDacOverride, writeErr: unix.EROFS}, unix.EROFS},
		{"an immutable file", accessAnswers{ids: nonRootIDs, writeErr: unix.EPERM}, unix.EPERM},
		{"a file removed after the first question", accessAnswers{ids: nonRootIDs, writeErr: unix.ENOENT}, nil},
		{"a path the real user does not find",
			accessAnswers{ids: nonRootIDs, findErr: unix.EACCES, writeErr: unix.EACCES}, nil},
		{"a sandbox without the call", accessAnswers{ids: nonRootIDs, findErr: unix.EPERM, writeErr: unix.EPERM}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			swapAccessCalls(t, tc.answers)

			if err := checkWritable("/srv/site/site.db"); err != tc.want {
				t.Errorf("checkWritable() = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestOpenAsksTheSystemAndNotTheMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "site.db")
	if err := os.WriteFile(path, nil, 0o444); err != nil {
		t.Fatalf("WriteFile() error = %v, want nil", err)
	}
	swapAccessCalls(t, accessAnswers{ids: nonRootIDs})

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
	swapAccessCalls(t, accessAnswers{ids: nonRootIDs, writeErr: unix.EROFS})

	db, err := Open("sqlite:"+path, internalOptions())

	want := "dbkit: this process cannot write the database file " + path + ": read-only file system"
	if err == nil || err.Error() != want {
		t.Errorf("Open() error = %v, want %q", err, want)
	}
	if db != nil {
		t.Errorf("Open() db = %v, want nil", db)
	}
}
