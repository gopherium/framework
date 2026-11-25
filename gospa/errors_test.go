// SPDX-License-Identifier: Apache-2.0

package gospa_test

import (
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gopherium/framework/gospa"
)

func TestFilesAnswersAServerErrorForAFileWithNoDateItCannotRead(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(unreadableFS{MapFS: folderWithoutDates("logo.png")}, gospa.FilesOptions{})
	answer := answerTo(handler, http.MethodGet, "/logo.png")
	if answer.Code != http.StatusInternalServerError || strings.Contains(answer.Body.String(), "unreadable") {
		t.Errorf("GET an undated /logo.png that cannot be read = %d %q, want 500 naming no cause", answer.Code, answer.Body)
	}
}

func TestFilesCutsShortTheAnswerForADatedFileItCannotRead(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(unseekableFS{MapFS: folderWithDates("logo.png"), doesReadFail: true}, gospa.FilesOptions{})
	answer := answerTo(handler, http.MethodGet, "/logo.png")
	if answer.Code != http.StatusOK || answer.Body.Len() != 0 {
		t.Errorf("GET a dated /logo.png that cannot be read = %d %q, want 200 with no byte", answer.Code, answer.Body)
	}
	if got, want := answer.Header().Get("Content-Length"), strconv.Itoa(len("content of logo.png")); got != want {
		t.Errorf("GET a dated /logo.png that cannot be read Content-Length = %q, want %s", got, want)
	}
}

func TestFilesAnswersAServerErrorForAFileWithoutDetails(t *testing.T) {
	t.Parallel()

	folder := unseekableFS{MapFS: folderWithDates("logo.png"), doesStatFail: true}
	handler := gospa.Files(folder, gospa.FilesOptions{NotFound: callersNotFound})
	answer := answerTo(handler, http.MethodGet, "/logo.png")
	if answer.Code != http.StatusInternalServerError || strings.Contains(answer.Body.String(), "unreadable") {
		t.Errorf("GET /logo.png without details = %d %q, want 500 naming no cause", answer.Code, answer.Body)
	}
}

func TestFilesAnswersForbiddenForAFileItMayNotOpen(t *testing.T) {
	t.Parallel()

	folder := permissionDeniedFS{MapFS: folderWithDates("logo.png"), isDeniedName: map[string]bool{"logo.png": true}}
	handler := gospa.Files(folder, gospa.FilesOptions{NotFound: callersNotFound})
	answer := answerTo(handler, http.MethodGet, "/logo.png")
	if answer.Code != http.StatusForbidden || answer.Body.String() != "Forbidden\n" {
		t.Errorf("GET /logo.png it may not open = %d %q, want 403 Forbidden", answer.Code, answer.Body)
	}
	if got := answer.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("GET /logo.png it may not open X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestFilesAnswersForbiddenForAFileInAFolderItMayNotLookInto(t *testing.T) {
	t.Parallel()

	folder := lookupDeniedFS{
		folder:       folderWithDates("private/logo.png", "public/private/logo.png"),
		isDeniedName: map[string]bool{"private/logo.png": true, "public/private/logo.png": true},
	}
	subFolder, err := fs.Sub(folder, "public")
	if err != nil {
		t.Fatalf("Sub() = %v", err)
	}
	for name, folderToServe := range map[string]fs.FS{"the folder": folder, "a sub folder": subFolder} {
		handler := gospa.Files(folderToServe, gospa.FilesOptions{NotFound: callersNotFound})
		if answer := answerTo(handler, http.MethodGet, "/private/logo.png"); answer.Code != http.StatusForbidden {
			t.Errorf("GET /private/logo.png from %s = %d %q, want 403", name, answer.Code, answer.Body)
		}
	}
}

func TestFilesAnswersForbiddenForALinkItMayNotFollow(t *testing.T) {
	t.Parallel()

	for name, deniedFolder := range map[string]lookupDeniedFS{
		"a link it may not read":                    {isDeniedLink: map[string]bool{"public/link.png": true}},
		"a link into a folder it may not look into": {isDeniedName: map[string]bool{"public/private/logo.png": true}},
	} {
		deniedFolder.folder = folderWithDates("public/private/logo.png")
		deniedFolder.folder["public/link.png"] = &fstest.MapFile{Data: []byte("private/logo.png"), Mode: fs.ModeSymlink}
		subFolder, err := fs.Sub(deniedFolder, "public")
		if err != nil {
			t.Fatalf("Sub() = %v", err)
		}
		handler := gospa.Files(subFolder, gospa.FilesOptions{NotFound: callersNotFound})
		if answer := answerTo(handler, http.MethodGet, "/link.png"); answer.Code != http.StatusForbidden {
			t.Errorf("GET /link.png, %s, from a sub folder = %d %q, want 403", name, answer.Code, answer.Body)
		}
	}
}
