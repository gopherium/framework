// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package gospa_test

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/gopherium/framework/gospa"
)

func TestFilesAnswersNotFoundForANamedPipeWithoutWaitingOnIt(t *testing.T) {
	t.Parallel()

	for name, folder := range foldersWithANamedPipe(t) {
		for _, target := range []string{"/pipe", "/link"} {
			statusCodes := make(chan int, 1)
			go func() {
				statusCodes <- answerTo(gospa.Files(folder, gospa.FilesOptions{}), http.MethodGet, target).Code
			}()
			select {
			case code := <-statusCodes:
				if code != http.StatusNotFound {
					t.Errorf("GET %s from %s = %d, want 404", target, name, code)
				}
			case <-time.After(5 * time.Second):
				t.Errorf("GET %s from %s still waits on the pipe after 5s, want 404", target, name)
			}
		}
	}
}

// foldersWithANamedPipe returns a folder holding "pipe" and a link to it as os.DirFS, os.OpenRoot and fs.Sub serve it.
func foldersWithANamedPipe(t *testing.T) map[string]fs.FS {
	t.Helper()
	dir := t.TempDir()
	publicDir := filepath.Join(dir, "public")
	if err := os.Mkdir(publicDir, 0o700); err != nil {
		t.Fatalf("Mkdir() = %v", err)
	}
	if err := syscall.Mkfifo(filepath.Join(publicDir, "pipe"), 0o600); err != nil {
		t.Fatalf("Mkfifo() = %v", err)
	}
	if err := os.Symlink("pipe", filepath.Join(publicDir, "link")); err != nil {
		t.Fatalf("Symlink() = %v", err)
	}
	root, err := os.OpenRoot(publicDir)
	if err != nil {
		t.Fatalf("OpenRoot() = %v", err)
	}
	t.Cleanup(func() { _ = root.Close() })
	subFolder, err := fs.Sub(os.DirFS(dir), "public")
	if err != nil {
		t.Fatalf("Sub() = %v", err)
	}
	return map[string]fs.FS{"os.DirFS": os.DirFS(publicDir), "os.OpenRoot": root.FS(), "fs.Sub": subFolder}
}
