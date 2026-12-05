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

// maxWaitOnPipe is how long a test lets GoSPA take before it counts as waiting on a named pipe.
const maxWaitOnPipe = 5 * time.Second

func TestFilesAnswersNotFoundForANamedPipeWithoutWaitingOnIt(t *testing.T) {
	t.Parallel()

	for name, folder := range foldersWithANamedPipe(t) {
		for _, target := range []string{"/pipe", "/link"} {
			statusCode, isAnswered := resultWithin(func() int {
				return answerTo(gospa.Files(folder, gospa.FilesOptions{}), http.MethodGet, target).Code
			})
			switch {
			case !isAnswered:
				t.Errorf("GET %s from %s still waits on the pipe after %v, want 404", target, name, maxWaitOnPipe)
			case statusCode != http.StatusNotFound:
				t.Errorf("GET %s from %s = %d, want 404", target, name, statusCode)
			}
		}
	}
}

func TestFilesAnswersNotFoundForALinkThroughALinkedFolderToANamedPipeWithoutWaitingOnIt(t *testing.T) {
	t.Parallel()

	publicDir, folders := publicFolders(t)
	if err := os.WriteFile(filepath.Join(publicDir, "pipe"), []byte("content of pipe"), 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	makeLinkThroughALinkedFolder(t, publicDir, "link", "pipe")
	makeNamedPipe(t, filepath.Join(publicDir, "sub", "pipe"))
	if err := os.Symlink("../pipe", filepath.Join(publicDir, "sub", "deep", "up")); err != nil {
		t.Fatalf("Symlink() = %v", err)
	}
	for name, folder := range folders {
		for _, target := range []string{"/link", "/redirect/up"} {
			statusCode, isAnswered := resultWithin(func() int {
				return answerTo(gospa.Files(folder, gospa.FilesOptions{}), http.MethodGet, target).Code
			})
			switch {
			case !isAnswered:
				t.Errorf("GET %s from %s still waits on the pipe after %v, want 404", target, name, maxWaitOnPipe)
			case statusCode != http.StatusNotFound:
				t.Errorf("GET %s from %s = %d, want 404", target, name, statusCode)
			}
		}
	}
}

func TestFilesSendsTheFileALinkReachesThroughALinkedFolder(t *testing.T) {
	t.Parallel()

	publicDir, folders := publicFolders(t)
	makeLinkThroughALinkedFolder(t, publicDir, "link.png", "logo.png")
	logoPath := filepath.Join(publicDir, "sub", "logo.png")
	if err := os.WriteFile(logoPath, []byte("content of sub/logo.png"), 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	for name, folder := range folders {
		answer := answerTo(gospa.Files(folder, gospa.FilesOptions{}), http.MethodGet, "/link.png")
		if answer.Code != http.StatusOK || answer.Body.String() != "content of sub/logo.png" {
			t.Errorf("GET /link.png from %s = %d %q, want 200 with sub/logo.png", name, answer.Code, answer.Body)
		}
	}
}

func TestAppIsNotSetUpWithoutWaitingWhenItsPageIsANamedPipe(t *testing.T) {
	t.Parallel()

	publicDir, folders := publicFolders(t)
	makeNamedPipe(t, filepath.Join(publicDir, "index.html"))
	for name, folder := range folders {
		err, isReturned := resultWithin(func() error {
			_, err := gospa.App(folder, gospa.AppOptions{})
			return err
		})
		switch {
		case !isReturned:
			t.Errorf("App() of %s still waits on its page pipe after %v, want an error", name, maxWaitOnPipe)
		case err == nil:
			t.Errorf("App() of %s with a page pipe = nil, want an error", name)
		}
	}
}

func TestAppAnswersAServerErrorWithoutWaitingWhenItsPageTurnsIntoANamedPipe(t *testing.T) {
	t.Parallel()

	publicDir, folders := publicFolders(t)
	pagePath := filepath.Join(publicDir, "index.html")
	if err := os.WriteFile(pagePath, []byte(`<!doctype html><title>App</title>`), 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	handlers := map[string]http.Handler{}
	for name, folder := range folders {
		handlers[name] = newApp(t, folder, gospa.AppOptions{})
	}
	if err := os.Remove(pagePath); err != nil {
		t.Fatalf("Remove() = %v", err)
	}
	makeNamedPipe(t, pagePath)
	for name, handler := range handlers {
		statusCode, isAnswered := resultWithin(func() int {
			return answerTo(handler, http.MethodGet, "/posts/42").Code
		})
		switch {
		case !isAnswered:
			t.Errorf("GET /posts/42 from %s still waits on its page pipe after %v, want 500", name, maxWaitOnPipe)
		case statusCode != http.StatusInternalServerError:
			t.Errorf("GET /posts/42 from %s with a page pipe = %d, want 500", name, statusCode)
		}
	}
}

// resultWithin returns what run returns, or false when run takes longer than maxWaitOnPipe.
func resultWithin[T any](run func() T) (T, bool) {
	results := make(chan T, 1)
	go func() { results <- run() }()
	select {
	case result := <-results:
		return result, true
	case <-time.After(maxWaitOnPipe):
		var zero T
		return zero, false
	}
}

// foldersWithANamedPipe returns a folder holding "pipe" and a link to it as os.DirFS, os.OpenRoot and fs.Sub serve it.
func foldersWithANamedPipe(t *testing.T) map[string]fs.FS {
	t.Helper()
	publicDir, folders := publicFolders(t)
	makeNamedPipe(t, filepath.Join(publicDir, "pipe"))
	if err := os.Symlink("pipe", filepath.Join(publicDir, "link")); err != nil {
		t.Fatalf("Symlink() = %v", err)
	}
	return folders
}

// publicFolders returns a new empty folder named public, and that folder as os.DirFS, os.OpenRoot and fs.Sub serve it.
func publicFolders(t *testing.T) (string, map[string]fs.FS) {
	t.Helper()
	dir := t.TempDir()
	publicDir := filepath.Join(dir, "public")
	if err := os.Mkdir(publicDir, 0o700); err != nil {
		t.Fatalf("Mkdir() = %v", err)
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
	return publicDir, map[string]fs.FS{"os.DirFS": os.DirFS(publicDir), "os.OpenRoot": root.FS(), "fs.Sub": subFolder}
}

// makeLinkThroughALinkedFolder makes linkName in publicDir link to redirect/../targetName and redirect to sub/deep.
func makeLinkThroughALinkedFolder(t *testing.T, publicDir, linkName, targetName string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(publicDir, "sub", "deep"), 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	if err := os.Symlink("sub/deep", filepath.Join(publicDir, "redirect")); err != nil {
		t.Fatalf("Symlink() = %v", err)
	}
	if err := os.Symlink("redirect/../"+targetName, filepath.Join(publicDir, linkName)); err != nil {
		t.Fatalf("Symlink() = %v", err)
	}
}

// makeNamedPipe makes a named pipe at pipePath.
func makeNamedPipe(t *testing.T, pipePath string) {
	t.Helper()
	if err := syscall.Mkfifo(pipePath, 0o600); err != nil {
		t.Fatalf("Mkfifo() = %v", err)
	}
}
