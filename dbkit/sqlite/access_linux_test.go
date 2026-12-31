// SPDX-License-Identifier: Apache-2.0

package sqlite

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// accessQuestion is one question a check asks the system about a path.
type accessQuestion struct {
	// call names the system call.
	call string
	// mode is the access asked for.
	mode uint32
	// flags are the flags of the call.
	flags int
}

// accessAnswers maps a question to the error the system answers it with.
type accessAnswers map[accessQuestion]error

var (
	// effectiveExists asks faccessat2 whether the effective user finds the path.
	effectiveExists = accessQuestion{"faccessat2", unix.F_OK, unix.AT_EACCESS}
	// effectiveWrite asks faccessat2 whether the effective user may write.
	effectiveWrite = accessQuestion{"faccessat2", unix.W_OK, unix.AT_EACCESS}
	// realExists asks faccessat whether the real user finds the path.
	realExists = accessQuestion{"faccessat", unix.F_OK, 0}
	// realWrite asks faccessat whether the real user may write.
	realWrite = accessQuestion{"faccessat", unix.W_OK, 0}
	// modeWrite asks faccessat whether the mode lets the effective user write.
	modeWrite = accessQuestion{"faccessat", unix.W_OK, unix.AT_EACCESS}
)

// swapAccessCalls puts system calls that answer answers, and nil to any other question, in place until the test ends.
func swapAccessCalls(t *testing.T, answers accessAnswers) {
	t.Helper()
	originalFaccessat, originalFaccessat2 := faccessat, faccessat2
	t.Cleanup(func() { faccessat, faccessat2 = originalFaccessat, originalFaccessat2 })
	answering := func(call string) func(int, string, uint32, int) error {
		return func(_ int, _ string, mode uint32, flags int) error {
			return answers[accessQuestion{call, mode, flags}]
		}
	}
	faccessat, faccessat2 = answering("faccessat"), answering("faccessat2")
}

// withoutFaccessat2 returns answers of a system where faccessat2 answers blocked to every question.
func withoutFaccessat2(blocked error, answers accessAnswers) accessAnswers {
	answers[effectiveExists] = blocked
	answers[effectiveWrite] = blocked
	return answers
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
		{"a granted write", accessAnswers{}, nil},
		{"a denied write", accessAnswers{effectiveWrite: unix.EACCES}, unix.EACCES},
		{"a read-only file system", accessAnswers{effectiveWrite: unix.EROFS}, unix.EROFS},
		{"an immutable file", accessAnswers{effectiveWrite: unix.EPERM}, unix.EPERM},
		{"a file removed after the first question", accessAnswers{effectiveWrite: unix.ENOENT}, nil},
		{"an old kernel and a granted write", withoutFaccessat2(unix.ENOSYS, accessAnswers{}), nil},
		{"an old kernel and a denied write",
			withoutFaccessat2(unix.ENOSYS, accessAnswers{realWrite: unix.EACCES, modeWrite: unix.EACCES}), unix.EACCES},
		{"an old kernel and an effective user with more rights",
			withoutFaccessat2(unix.ENOSYS, accessAnswers{realWrite: unix.EACCES}), nil},
		{"an old kernel and an access list with more rights",
			withoutFaccessat2(unix.ENOSYS, accessAnswers{modeWrite: unix.EACCES}), nil},
		{"an old kernel and a read-only file system",
			withoutFaccessat2(unix.ENOSYS, accessAnswers{realWrite: unix.EROFS}), unix.EROFS},
		{"an old kernel and an immutable file",
			withoutFaccessat2(unix.ENOSYS, accessAnswers{realWrite: unix.EPERM}), unix.EPERM},
		{"a sandbox without faccessat2 and a denied write",
			withoutFaccessat2(unix.EPERM, accessAnswers{realWrite: unix.EACCES, modeWrite: unix.EACCES}), unix.EACCES},
		{"a sandbox without both calls", withoutFaccessat2(unix.EPERM,
			accessAnswers{realExists: unix.EPERM, realWrite: unix.EPERM, modeWrite: unix.EPERM}), nil},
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
	swapAccessCalls(t, accessAnswers{})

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
	swapAccessCalls(t, accessAnswers{effectiveWrite: unix.EROFS})

	db, err := Open("sqlite:"+path, internalOptions())

	want := "dbkit: this process cannot write the database file " + path + ": read-only file system"
	if err == nil || err.Error() != want {
		t.Errorf("Open() error = %v, want %q", err, want)
	}
	if db != nil {
		t.Errorf("Open() db = %v, want nil", db)
	}
}
