// SPDX-License-Identifier: Apache-2.0

package gospa_test

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing/fstest"
	"time"
)

// strongTagPattern matches the strong entity tag GoSPA gives, 32 hex digits in quotes.
var strongTagPattern = regexp.MustCompile(`^"[0-9a-f]{32}"$`)

// buildTime is the date the test files with dates were last changed.
var buildTime = time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)

// answerTo returns the answer handler gives to one request for target with the given header pairs.
func answerTo(handler http.Handler, method, target string, headerPairs ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(headerPairs); i += 2 {
		request.Header.Set(headerPairs[i], headerPairs[i+1])
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

// folderWithDates returns a folder holding each name with its own name as content, every file changed at buildTime.
func folderWithDates(names ...string) fstest.MapFS {
	folder := fstest.MapFS{}
	for _, name := range names {
		folder[name] = &fstest.MapFile{Data: []byte("content of " + name), ModTime: buildTime}
	}
	return folder
}

// folderWithoutDates returns a folder holding each name with its own name as content, as embedded files carry no date.
func folderWithoutDates(names ...string) fstest.MapFS {
	folder := fstest.MapFS{}
	for _, name := range names {
		folder[name] = &fstest.MapFile{Data: []byte("content of " + name)}
	}
	return folder
}

// foldersWithAndWithoutDates returns the folder of names both with dates and without, keyed by which.
func foldersWithAndWithoutDates(names ...string) map[string]fstest.MapFS {
	return map[string]fstest.MapFS{"dated": folderWithDates(names...), "undated": folderWithoutDates(names...)}
}

// callersNotFound is a caller's own answer for a path that names no file.
var callersNotFound = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusTeapot)
	_, _ = w.Write([]byte("the caller's own answer"))
})

// errUnreadable is the error a test file returns when its reads or details fail.
var errUnreadable = errors.New("unreadable")

// hasNoValue reports whether header carries no value at all under key.
func hasNoValue(header http.Header, key string) bool {
	return len(header.Values(key)) == 0
}

// unseekableFS wraps a folder whose files cannot seek, and whose reads or details fail when it says so.
type unseekableFS struct {
	fstest.MapFS
	doesReadFail, doesStatFail bool
	bytesRead                  *atomic.Int64
}

// Open opens name in the wrapped folder as a file that cannot seek.
func (u unseekableFS) Open(name string) (fs.File, error) {
	file, err := u.MapFS.Open(name)
	if err != nil {
		return nil, err
	}
	return unseekableFile{
		file:         file,
		doesReadFail: u.doesReadFail,
		doesStatFail: u.doesStatFail,
		bytesRead:    u.bytesRead,
	}, nil
}

// unseekableFile is a file that cannot seek, and whose reads or details fail when it says so.
type unseekableFile struct {
	file                       fs.File
	doesReadFail, doesStatFail bool
	bytesRead                  *atomic.Int64
}

// Stat returns the details of the file, or errUnreadable when its details fail.
func (u unseekableFile) Stat() (fs.FileInfo, error) {
	if u.doesStatFail {
		return nil, errUnreadable
	}
	return u.file.Stat()
}

// Read reads the file and counts the bytes read, or fails with errUnreadable when its reads fail.
func (u unseekableFile) Read(p []byte) (int, error) {
	if u.doesReadFail {
		return 0, errUnreadable
	}
	n, err := u.file.Read(p)
	if u.bytesRead != nil {
		u.bytesRead.Add(int64(n))
	}
	return n, err
}

// Close closes the file.
func (u unseekableFile) Close() error {
	return u.file.Close()
}

// unreadableFS wraps a folder whose files can seek but fail every read.
type unreadableFS struct {
	fstest.MapFS
}

// Open opens name in the wrapped folder as a file that can seek but fails every read.
func (u unreadableFS) Open(name string) (fs.File, error) {
	file, err := u.MapFS.Open(name)
	if err != nil {
		return nil, err
	}
	return unreadableFile{File: file}, nil
}

// unreadableFile is a file that can seek but fails every read with errUnreadable.
type unreadableFile struct {
	fs.File
}

// Read fails with errUnreadable.
func (unreadableFile) Read([]byte) (int, error) {
	return 0, errUnreadable
}

// Seek seeks the wrapped file.
func (u unreadableFile) Seek(offset int64, whence int) (int64, error) {
	return u.File.(io.Seeker).Seek(offset, whence)
}

// openOnlyFS wraps a folder that opens names and tells no file's details by name, as embed.FS does.
type openOnlyFS struct {
	folder fs.FS
}

// Open opens name in the wrapped folder.
func (o openOnlyFS) Open(name string) (fs.File, error) {
	return o.folder.Open(name)
}

// permissionDeniedFS wraps a folder that tells the details of every file but fails to open a denied name.
type permissionDeniedFS struct {
	fstest.MapFS
	isDeniedName map[string]bool
}

// Open opens name in the wrapped folder, or fails with fs.ErrPermission when name is denied.
func (p permissionDeniedFS) Open(name string) (fs.File, error) {
	if err := checkNameAllowed(p.isDeniedName, "open", name); err != nil {
		return nil, err
	}
	return p.MapFS.Open(name)
}

// lookupDeniedFS wraps a folder that fails with fs.ErrPermission to tell a denied name's details or read a denied link.
type lookupDeniedFS struct {
	folder       fstest.MapFS
	isDeniedName map[string]bool
	isDeniedLink map[string]bool
}

// Open opens name in the wrapped folder.
func (l lookupDeniedFS) Open(name string) (fs.File, error) {
	return l.folder.Open(name)
}

// Stat returns the details of name, or fails with fs.ErrPermission when name is denied.
func (l lookupDeniedFS) Stat(name string) (fs.FileInfo, error) {
	if err := checkNameAllowed(l.isDeniedName, "stat", name); err != nil {
		return nil, err
	}
	return l.folder.Stat(name)
}

// Lstat returns the details of name without following a link, or fails with fs.ErrPermission when name is denied.
func (l lookupDeniedFS) Lstat(name string) (fs.FileInfo, error) {
	if err := checkNameAllowed(l.isDeniedName, "lstat", name); err != nil {
		return nil, err
	}
	return l.folder.Lstat(name)
}

// ReadLink returns the target of the link name, or fails with fs.ErrPermission when name is a denied link.
func (l lookupDeniedFS) ReadLink(name string) (string, error) {
	if err := checkNameAllowed(l.isDeniedLink, "readlink", name); err != nil {
		return "", err
	}
	return l.folder.ReadLink(name)
}

// checkNameAllowed returns an fs.ErrPermission error for op when isDeniedName holds name.
func checkNameAllowed(isDeniedName map[string]bool, op, name string) error {
	if isDeniedName[name] {
		return &fs.PathError{Op: op, Path: name, Err: fs.ErrPermission}
	}
	return nil
}

// trailingSlashFS wraps a folder that opens a name with a trailing slash as the name without it.
type trailingSlashFS struct {
	fstest.MapFS
}

// Open opens name without its trailing slash.
func (s trailingSlashFS) Open(name string) (fs.File, error) {
	return s.MapFS.Open(strings.TrimSuffix(name, "/"))
}
