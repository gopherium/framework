// SPDX-License-Identifier: Apache-2.0

package compile_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/gopherium/framework/pluginkit/link/compile"
)

// fakeGoScript takes the place of the go command, whose compiler writes a line and runs for a minute with a pipe open.
const fakeGoScript = `#!/bin/sh
test "$1" = env && exit
/bin/mkdir "${GOTMPDIR:-$TMPDIR}/go-build1"
{ echo; exec /bin/sleep 60; } > "$COMPILER_PIPE" 2>&1 &
wait
`

// newPipe creates a pipe called file and opens both its ends.
func newPipe(t *testing.T, file string) (readEnd, writeEnd *os.File) {
	t.Helper()
	if err := syscall.Mkfifo(file, 0o600); err != nil {
		t.Fatal(err)
	}
	writeEnd, writeErr := os.OpenFile(file, os.O_RDWR, 0)
	readEnd, readErr := os.Open(file)
	if err := errors.Join(writeErr, readErr); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = readEnd.Close(), writeEnd.Close() })
	return readEnd, writeEnd
}

func TestAStoppedStoreLeavesNothingOfTheGoCommand(t *testing.T) {
	source := newStoreSource(t)
	scriptFolder, temporaryFolder, compilerPipe := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "compiler")
	if err := os.WriteFile(filepath.Join(scriptFolder, "go"), []byte(fakeGoScript), 0o755); err != nil {
		t.Fatal(err)
	}
	readEnd, writeEnd := newPipe(t, compilerPipe)
	t.Setenv("PATH", scriptFolder)
	t.Setenv("TMPDIR", temporaryFolder)
	t.Setenv("COMPILER_PIPE", compilerPipe)
	errStop := errors.New("the release was called off")
	ctx, cancel := context.WithCancelCause(t.Context())
	go func() {
		_, _ = readEnd.Read(make([]byte, 1))
		cancel(errStop)
	}()

	err := compile.WriteStore(ctx, source, filepath.Join(t.TempDir(), "store"))

	if !errors.Is(err, errStop) {
		t.Errorf("WriteStore() = %v, want %v", err, errStop)
	}
	if entries, err := os.ReadDir(temporaryFolder); err != nil || len(entries) != 0 {
		t.Errorf("the temporary folder holds %v, %v, want nothing", entries, err)
	}
	if err := errors.Join(writeEnd.Close(), readEnd.SetReadDeadline(time.Now().Add(10*time.Second))); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, readEnd); err != nil {
		t.Errorf("the compiler of the go command still runs: %v", err)
	}
}
