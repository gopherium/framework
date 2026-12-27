// SPDX-License-Identifier: Apache-2.0

package gotool_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gopherium/framework/pluginkit/link/internal/gotool"
)

func TestAToolRunsInASessionOfItsOwn(t *testing.T) {
	folder := t.TempDir()
	tools := gotool.Tools{Folder: folder, WorkFolder: t.TempDir(), MaxProcs: 1}
	writeFakeLinker(t, folder, "/usr/bin/cut -d ' ' -f 1,6 /proc/$$/stat >&2\nexit 1\n")

	err := tools.Link(t.Context(), gotool.ProgramSource{}, filepath.Join(t.TempDir(), "linked"))

	var toolErr *gotool.Error
	if !errors.As(err, &toolErr) {
		t.Fatalf("Link() = %v, want a *gotool.Error", err)
	}
	pid, sid, _ := strings.Cut(strings.TrimSpace(toolErr.Output), " ")
	if pid == "" || pid != sid {
		t.Errorf("the tool %q ran in the session %q, want one of its own", pid, sid)
	}
}

// errStop is why the tests stop a link.
var errStop = errors.New("the administrator stopped it")

// stoppedLinkError returns the error of a link that is stopped once script, its linker in folder, writes into pipe.
func stoppedLinkError(t *testing.T, folder, script string) error {
	t.Helper()
	pipeFile := filepath.Join(folder, "pipe")
	if err := syscall.Mkfifo(pipeFile, 0o600); err != nil {
		t.Fatal(err)
	}
	pipe, err := os.OpenFile(pipeFile, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pipe.Close() }()
	writeFakeLinker(t, folder, "cd \"${0%/*}\"\n"+script)
	tools := gotool.Tools{Folder: folder, WorkFolder: t.TempDir(), MaxProcs: 1}
	ctx, cancel := context.WithCancelCause(t.Context())
	go func() {
		_, _ = pipe.Read(make([]byte, 1))
		cancel(errStop)
	}()
	return tools.Link(ctx, gotool.ProgramSource{}, filepath.Join(t.TempDir(), "linked"))
}

func TestAStoppedToolAnswersTheReasonOfTheStop(t *testing.T) {
	for name, script := range map[string]string{
		"it ends when it is asked to": "echo > pipe\nexec /bin/sleep 60\n",
		"it has to be killed":         "trap '' TERM\necho > pipe\nexec /bin/sleep 60\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()

			err := stoppedLinkError(t, t.TempDir(), script)

			if duration := time.Since(start); !errors.Is(err, errStop) || duration > 30*time.Second {
				t.Errorf("Link() = %v after %v, want %v long before the tool ends by itself", err, duration, errStop)
			}
		})
	}
}

func TestAStoppedToolHasTimeToRemoveItsLockFile(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()

	err := stoppedLinkError(t, folder, "trap '/bin/rm lock; exit 1' TERM\n: > lock\necho > pipe\nwhile :; do :; done\n")

	if _, statErr := os.Stat(filepath.Join(folder, "lock")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("the lock file answers %v after %v, want %v", statErr, err, fs.ErrNotExist)
	}
}
