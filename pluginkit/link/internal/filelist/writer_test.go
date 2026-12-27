// SPDX-License-Identifier: Apache-2.0

package filelist_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
)

func TestAWriterTakesOnlyANewFolder(t *testing.T) {
	folder := t.TempDir()
	olderFile := filepath.Join(folder, "older")
	if err := os.WriteFile(olderFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := filelist.NewWriter(folder); !errors.Is(err, fs.ErrExist) {
		t.Errorf("NewWriter() = %v, want %v", err, fs.ErrExist)
	}
	if _, err := os.Stat(olderFile); err != nil {
		t.Errorf("the file of the older folder is gone: %v", err)
	}
}

func TestAWriterThatFailedLeavesNoFolder(t *testing.T) {
	errDiskFull := errors.New("the disk is full")
	tests := map[string]struct {
		writeFiles func(writer *filelist.Writer)
		wantErr    error
	}{
		"the file fails": {
			writeFiles: func(writer *filelist.Writer) {
				writer.WriteFile("packages/fmt.a", func(string) error { return errDiskFull })
			},
			wantErr: errDiskFull,
		},
		"the file was never written": {
			writeFiles: func(writer *filelist.Writer) {
				writer.WriteFile("packages/fmt.a", func(string) error { return nil })
			},
			wantErr: fs.ErrNotExist,
		},
		"the copied file is missing": {
			writeFiles: func(writer *filelist.Writer) {
				writer.Copy("packages/fmt.a", filepath.Join(t.TempDir(), "missing"), 0o644)
			},
			wantErr: fs.ErrNotExist,
		},
		"a file stands where its folder should": {
			writeFiles: func(writer *filelist.Writer) {
				writer.WriteFile("packages", textWriter("a file"))
				writer.WriteFile("packages/fmt.a", textWriter("the package fmt"))
			},
			wantErr: syscall.ENOTDIR,
		},
		"a failure before it": {
			writeFiles: func(writer *filelist.Writer) {
				writer.WriteFile("packages/fmt.a", func(string) error { return errDiskFull })
				writer.WriteFile("packages/io.a", textWriter("the package io"))
			},
			wantErr: errDiskFull,
		},
		"the list has no room": {
			writeFiles: func(writer *filelist.Writer) { writer.WriteFile("store.json/x", textWriter("a file")) },
			wantErr:    syscall.EISDIR,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			writer, folder := newWriter(t, nil)
			tc.writeFiles(writer)

			err := writer.FinishStore(storeWithoutFiles())

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("FinishStore() = %v, want %v", err, tc.wantErr)
			}
			if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the folder is still there: %v", err)
			}
		})
	}
}

// checkFile reports a failure when file holds another text than text or has another mode than mode.
func checkFile(t *testing.T, file, text string, mode fs.FileMode) {
	t.Helper()
	data, readErr := os.ReadFile(file)
	info, statErr := os.Stat(file)
	if err := errors.Join(readErr, statErr); err != nil {
		t.Fatal(err)
	}
	if string(data) != text || info.Mode().Perm() != mode {
		t.Errorf("%s holds %q with the mode %v, want %q with the mode %v", file, data, info.Mode(), text, mode)
	}
}

func TestAWriterCopiesAFileWithTheAskedMode(t *testing.T) {
	sourceFile := filepath.Join(t.TempDir(), "compile")
	if err := os.WriteFile(sourceFile, []byte("the compiler"), 0o444); err != nil {
		t.Fatal(err)
	}
	modes := map[string]fs.FileMode{"tools/compile": 0o700, "tools/link": 0o600}
	store := storeWithoutFiles()
	store.Main = filelist.MainPackage{}
	writer, folder := newWriter(t, nil)
	for path, mode := range modes {
		writer.Copy(path, sourceFile, mode)
	}

	err := writer.FinishStore(store)

	if err := errors.Join(err, checkStore(folder)); err != nil {
		t.Errorf("the store with the copies is rejected: %v", err)
	}
	for path, mode := range modes {
		checkFile(t, filepath.Join(folder, filepath.FromSlash(path)), "the compiler", mode)
	}
}

// runProcesses runs one process after the other until ctx ends.
func runProcesses(ctx context.Context) {
	for ctx.Err() == nil {
		_ = exec.Command("true").Run()
	}
}

func TestACopiedToolRunsWhileOtherProcessesStart(t *testing.T) {
	sourceFile := filepath.Join(t.TempDir(), "tool")
	if err := textWriter("#!/bin/sh\nexit 0\n" + strings.Repeat("\n", 1<<18))(sourceFile); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		go runProcesses(t.Context())
	}
	writer, folder := newWriter(t, nil)

	for i := range 50 {
		path := "tools/" + strconv.Itoa(i)
		writer.Copy(path, sourceFile, 0o755)
		if err := exec.Command(filepath.Join(folder, path)).Run(); err != nil {
			t.Fatalf("the copy %s does not run: %v", path, err)
		}
	}
}
