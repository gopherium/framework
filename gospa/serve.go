// SPDX-License-Identifier: Apache-2.0

package gospa

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// noCache lets a browser keep an answer but check it with the server on every load.
const noCache = "no-cache"

// maxLinksToFollow is the most links a name may pass through on its way to a file.
const maxLinksToFollow = 40

// errNoFile is the error of a name that names no regular file a folder may send.
var errNoFile = errors.New("gospa: no regular file")

// folder sends the regular files of one fs.FS, tagging by content each file that carries no date and can seek.
type folder struct {
	fsys fs.FS
}

// fileToSend is a regular file of a folder, open to be sent.
type fileToSend struct {
	name   string
	handle fs.File
	info   fs.FileInfo
}

// open returns the regular file at name, errNoFile when name names none, or the error that kept it from opening.
func (f *folder) open(name string) (fileToSend, error) {
	if !fs.ValidPath(name) {
		return fileToSend{}, errNoFile
	}
	if err := checkRegularFile(f.fsys, name); err != nil {
		return fileToSend{}, err
	}
	handle, err := f.fsys.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return fileToSend{}, errNoFile
	}
	if err != nil {
		return fileToSend{}, err
	}
	info, err := handle.Stat()
	if err != nil {
		_ = handle.Close()
		return fileToSend{}, err
	}
	if !info.Mode().IsRegular() {
		_ = handle.Close()
		return fileToSend{}, errNoFile
	}
	return fileToSend{name: name, handle: handle, info: info}, nil
}

// checkRegularFile returns nil when name may be a regular file of fsys, asking fsys only in ways that open nothing.
func checkRegularFile(fsys fs.FS, name string) error {
	if statFS, ok := fsys.(fs.StatFS); ok {
		info, err := statFS.Stat(name)
		return checkStatResult(info, err)
	}
	if linkFS, ok := fsys.(fs.ReadLinkFS); ok {
		return checkRegularFileThroughLinks(linkFS, name)
	}
	return nil
}

// checkRegularFileThroughLinks returns nil when name is a regular file of linkFS, or links inside linkFS ending at one.
func checkRegularFileThroughLinks(linkFS fs.ReadLinkFS, name string) error {
	info, err := linkFS.Lstat(name)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return checkStatResult(info, err)
	}
	info, err = fileInfoThroughLinks(linkFS, name)
	return checkStatResult(info, err)
}

// linkWalk is a name of linkFS followed one segment at a time, with the part walked so far holding no link.
type linkWalk struct {
	linkFS            fs.ReadLinkFS
	prefix            string
	prefixInfo        fs.FileInfo
	segmentsLeft      []string
	followedLinkCount int
}

// fileInfoThroughLinks returns the details of what name reaches in linkFS when each link along it is followed in turn.
func fileInfoThroughLinks(linkFS fs.ReadLinkFS, name string) (fs.FileInfo, error) {
	walk := &linkWalk{linkFS: linkFS, prefix: ".", segmentsLeft: strings.Split(name, "/")}
	for len(walk.segmentsLeft) > 0 {
		if walk.prefixInfo != nil && !walk.prefixInfo.IsDir() {
			return nil, errNoFile
		}
		if err := walk.followNextSegment(); err != nil {
			return nil, err
		}
	}
	if walk.prefixInfo == nil {
		return nil, errNoFile
	}
	return walk.prefixInfo, nil
}

// followNextSegment moves the walk past its next segment, putting the target of a link in its place.
func (walk *linkWalk) followNextSegment() error {
	segment := walk.segmentsLeft[0]
	walk.segmentsLeft = walk.segmentsLeft[1:]
	switch segment {
	case "", ".":
		return nil
	case "..":
		if walk.prefix == "." {
			return errNoFile
		}
		walk.prefix, walk.prefixInfo = path.Dir(walk.prefix), nil
		return nil
	}
	nextName := path.Join(walk.prefix, segment)
	info, err := walk.linkFS.Lstat(nextName)
	if err != nil {
		return checkStatResult(info, err)
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		walk.prefix, walk.prefixInfo = nextName, info
		return nil
	}
	walk.followedLinkCount++
	if walk.followedLinkCount > maxLinksToFollow {
		return errNoFile
	}
	target, err := linkTarget(walk.linkFS, nextName)
	if err != nil {
		return err
	}
	walk.segmentsLeft = append(strings.Split(target, "/"), walk.segmentsLeft...)
	return nil
}

// linkTarget returns the target of the link name in linkFS in slash form.
func linkTarget(linkFS fs.ReadLinkFS, name string) (string, error) {
	target, err := linkFS.ReadLink(name)
	if err != nil {
		return "", permissionErrorOrNoFile(err)
	}
	slashTarget := filepath.ToSlash(target)
	if slashTarget == "" || path.IsAbs(slashTarget) {
		return "", errNoFile
	}
	return slashTarget, nil
}

// checkStatResult returns nil for the details of a regular file, err when it is a permission error, or else errNoFile.
func checkStatResult(info fs.FileInfo, err error) error {
	if err != nil {
		return permissionErrorOrNoFile(err)
	}
	if !info.Mode().IsRegular() {
		return errNoFile
	}
	return nil
}

// permissionErrorOrNoFile returns err when it is a permission error, or else errNoFile.
func permissionErrorOrNoFile(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return err
	}
	return errNoFile
}

// sendOpenError answers 403 when err says a file may not be opened, and 500 for any other err.
func sendOpenError(w http.ResponseWriter, err error) {
	statusCode := http.StatusInternalServerError
	if errors.Is(err, fs.ErrPermission) {
		statusCode = http.StatusForbidden
	}
	http.Error(w, http.StatusText(statusCode), statusCode)
}

// send writes file with the type of its name and cacheControl as its Cache-Control, answering ranges and checks.
func (f *folder) send(w http.ResponseWriter, r *http.Request, file fileToSend, cacheControl string) {
	defer func() { _ = file.handle.Close() }()
	content, tag, err := contentAndTag(file)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	header := w.Header()
	if tag != "" {
		header.Set("ETag", tag)
	}
	setFileHeaders(header, file.name, cacheControl)
	http.ServeContent(w, requestToServe(r, content), "", file.info.ModTime(), content)
}

// setFileHeaders sets the type of name, cacheControl as the Cache-Control, and nosniff.
func setFileHeaders(header http.Header, name, cacheControl string) {
	header.Set("Content-Type", contentTypeOf(name))
	header.Set("Cache-Control", cacheControl)
	header.Set("X-Content-Type-Options", "nosniff")
}

// contentAndTag returns a seekable reader over file and, when file carries no date and can seek, the tag of its bytes.
func contentAndTag(file fileToSend) (io.ReadSeeker, string, error) {
	seeker, ok := file.handle.(io.ReadSeeker)
	if !ok {
		return &forwardOnlyReader{Reader: file.handle, size: file.info.Size()}, "", nil
	}
	if hasDate(file.info.ModTime()) {
		return seeker, "", nil
	}
	hasher := sha256.New()
	if _, err := io.Copy(hasher, seeker); err != nil {
		return nil, "", err
	}
	return seeker, tagOfSum(hasher.Sum(nil)), nil
}

// hasDate reports whether modTime is a date http.ServeContent sends, as neither the zero time nor the Unix epoch is.
func hasDate(modTime time.Time) bool {
	return !modTime.IsZero() && !modTime.Equal(time.Unix(0, 0))
}

// tagOfSum returns the strong entity tag of a sha256 sum.
func tagOfSum(sum []byte) string {
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// acceptReadMethod reports whether r asks to read, answering 405 when it does not.
func acceptReadMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	w.Header().Set("Allow", "GET, HEAD")
	http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	return false
}

// fileName returns the file name a URL path asks for, or false when one of its segments may not stand in a path.
func fileName(urlPath string) (string, bool) {
	name := strings.TrimPrefix(urlPath, "/")
	segments := strings.Split(name, "/")
	for i, segment := range segments {
		if !isAllowedSegment(segment, i == len(segments)-1) {
			return "", false
		}
	}
	return name, true
}

// isAllowedSegment reports whether segment may stand in a path, isLast saying whether it ends the path.
func isAllowedSegment(segment string, isLast bool) bool {
	switch {
	case segment == "":
		return isLast
	case strings.HasPrefix(segment, "."):
		return segment == ".well-known"
	}
	return !strings.ContainsRune(segment, '~') && strings.TrimRight(segment, ". ") == segment
}

// handlerOrNotFound returns handler, or http.NotFound when handler is nil.
func handlerOrNotFound(handler http.Handler) http.Handler {
	if handler == nil {
		return http.HandlerFunc(http.NotFound)
	}
	return handler
}
