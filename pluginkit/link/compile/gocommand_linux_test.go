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

// fakeGoScript takes the place of the go command, whose compiler runs for a minute with a pipe open.
const fakeGoScript = `#!/bin/sh
test "$1" = env && exit
/bin/mkdir "${GOTMPDIR:-$TMPDIR}/go-build1"
/bin/sleep 60 > "$COMPILER_PIPE" 2>&1 &
wait
`

func TestAStoppedStoreLeavesNothingOfTheGoCommand(t *testing.T) {
	source := newStoreSource(t)
	scriptFolder, temporaryFolder, compilerPipe := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "compiler")
	err := errors.Join(
		os.WriteFile(filepath.Join(scriptFolder, "go"), []byte(fakeGoScript), 0o755),
		syscall.Mkfifo(compilerPipe, 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", scriptFolder)
	t.Setenv("TMPDIR", temporaryFolder)
	t.Setenv("COMPILER_PIPE", compilerPipe)
	errStop := errors.New("the release was called off")
	ctx, cancel := context.WithCancelCause(t.Context())
	compilerEnd := make(chan error, 1)
	go func() {
		pipe, err := os.Open(compilerPipe)
		cancel(errStop)
		if err == nil {
			_, err = io.Copy(io.Discard, pipe)
		}
		compilerEnd <- err
	}()

	err = compile.WriteStore(ctx, source, filepath.Join(t.TempDir(), "store"))

	if !errors.Is(err, errStop) {
		t.Errorf("WriteStore() = %v, want %v", err, errStop)
	}
	if entries, err := os.ReadDir(temporaryFolder); err != nil || len(entries) != 0 {
		t.Errorf("the temporary folder holds %v, %v, want nothing", entries, err)
	}
	select {
	case err := <-compilerEnd:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the compiler of the go command still runs")
	}
}
