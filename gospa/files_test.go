// SPDX-License-Identifier: Apache-2.0

package gospa_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gopherium/framework/gospa"
)

func TestFilesSendsAFileWithItsTypeCheckedOnEveryLoad(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithDates("images/logo.png"), gospa.FilesOptions{})
	answer := answerTo(handler, http.MethodGet, "/images/logo.png")

	want := map[string]string{
		"Content-Type":           "image/png",
		"Cache-Control":          "no-cache",
		"X-Content-Type-Options": "nosniff",
		"Last-Modified":          "Sun, 01 Nov 2026 10:00:00 GMT",
	}
	if answer.Code != http.StatusOK || answer.Body.String() != "content of images/logo.png" {
		t.Errorf("GET /images/logo.png = %d %q, want 200 with the file", answer.Code, answer.Body)
	}
	for key, value := range want {
		if got := answer.Header().Get(key); got != value {
			t.Errorf("GET /images/logo.png %s = %q, want %q", key, got, value)
		}
	}
	if !hasNoValue(answer.Header(), "Etag") {
		t.Errorf("GET /images/logo.png Etag = %q, want none", answer.Header().Values("Etag"))
	}
}

func TestFilesSendsOnlyRegularFiles(t *testing.T) {
	t.Parallel()

	folder := fstest.MapFS{
		"link.png": {Data: []byte("logo.png"), Mode: fs.ModeSymlink, ModTime: buildTime},
		"device":   {Mode: fs.ModeDevice, ModTime: buildTime},
		"pipe":     {Mode: fs.ModeNamedPipe, ModTime: buildTime},
		"socket":   {Mode: fs.ModeSocket, ModTime: buildTime},
	}
	handler := gospa.Files(folder, gospa.FilesOptions{})
	for _, target := range []string{"/link.png", "/device", "/pipe", "/socket"} {
		if answer := answerTo(handler, http.MethodGet, target); answer.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %q, want 404", target, answer.Code, answer.Body)
		}
	}
}

func TestFilesSendsOnlyRegularFilesOfAFolderThatOnlyOpensNames(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(openOnlyFS{folder: folderWithDates("logo.png", "docs/guide.pdf")}, gospa.FilesOptions{})
	if answer := answerTo(handler, http.MethodGet, "/logo.png"); answer.Code != http.StatusOK {
		t.Errorf("GET /logo.png = %d %q, want 200 with the file", answer.Code, answer.Body)
	}
	for _, target := range []string{"/docs", "/missing.png"} {
		if answer := answerTo(handler, http.MethodGet, target); answer.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %q, want 404", target, answer.Code, answer.Body)
		}
	}
}

func TestFilesSendsTheFilesAndLinksOfASubFolderAndNothingElse(t *testing.T) {
	t.Parallel()

	folder := folderWithDates("public/logo.png", "public/docs/guide.pdf")
	folder["public/link.png"] = &fstest.MapFile{Data: []byte("logo.png"), Mode: fs.ModeSymlink, ModTime: buildTime}
	subFolder, err := fs.Sub(folder, "public")
	if err != nil {
		t.Fatalf("Sub() = %v", err)
	}
	handler := gospa.Files(subFolder, gospa.FilesOptions{})
	for _, target := range []string{"/logo.png", "/link.png"} {
		if answer := answerTo(handler, http.MethodGet, target); answer.Code != http.StatusOK {
			t.Errorf("GET %s = %d %q, want 200 with the file", target, answer.Code, answer.Body)
		}
	}
	for _, target := range []string{"/docs", "/missing.png"} {
		if answer := answerTo(handler, http.MethodGet, target); answer.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %q, want 404", target, answer.Code, answer.Body)
		}
	}
}

func TestFilesAnswersNotFoundForANameAFolderCouldNotHold(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(trailingSlashFS{MapFS: folderWithDates("logo.png")}, gospa.FilesOptions{})
	if answer := answerTo(handler, http.MethodGet, "/logo.png/"); answer.Code != http.StatusNotFound {
		t.Errorf("GET /logo.png/ from a folder that drops a trailing slash = %d %q, want 404", answer.Code, answer.Body)
	}
}

func TestFilesAnswersNotFoundForAPathThatNamesNoFile(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithDates("logo.png", "docs/index.html"), gospa.FilesOptions{})
	for _, target := range []string{"/missing.png", "/", "/docs", "/docs/", "/logo.png/", "/index.html"} {
		answer := answerTo(handler, http.MethodGet, target)
		if answer.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %q, want 404", target, answer.Code, answer.Body)
		}
		if got := answer.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("GET %s X-Content-Type-Options = %q, want nosniff", target, got)
		}
	}
}

func TestFilesAnswersNotFoundForAnEmptyPath(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithDates("logo.png"), gospa.FilesOptions{})
	answer := answerTo(http.StripPrefix("/media", handler), http.MethodGet, "/media")
	if answer.Code != http.StatusNotFound {
		t.Errorf("GET /media under /media = %d, want 404", answer.Code)
	}
}

func TestFilesNeverSendsAHiddenFile(t *testing.T) {
	t.Parallel()

	folder := folderWithDates(
		".env", ".git/config", "docs/.draft.md", ".well-known/.key", "..well-known/x", "docs/guide.pdf",
		".well-known.bak/key", ".well-known-old/key",
	)
	handler := gospa.Files(folder, gospa.FilesOptions{})
	for _, target := range []string{
		"/.env", "/.git/config", "/.git/", "/docs/.draft.md", "/docs/../.env", "/../go.mod",
		"/%2e%2e/go.mod", "/docs/%2e%2e/.env", "/.", "/./docs/guide.pdf", "/..", "/.well-known/.key", "/..well-known/x",
		"/.well-known.bak/key", "/.well-known-old/key",
	} {
		answer := answerTo(handler, http.MethodGet, target)
		if answer.Code != http.StatusNotFound || strings.Contains(answer.Body.String(), "content of") {
			t.Errorf("GET %s = %d %q, want 404", target, answer.Code, answer.Body)
		}
	}
}

func TestFilesAnswersNotFoundForANameWindowsReadsAsAnother(t *testing.T) {
	t.Parallel()

	folder := folderWithDates(
		"GIT~1/config", "ENV~1", "env~1", "docs~/guide.pdf", "docs/guide.pdf.", "docs/guide.pdf ", "docs. /x",
	)
	handler := gospa.Files(folder, gospa.FilesOptions{})
	for _, target := range []string{
		"/GIT~1/config", "/ENV~1", "/env~1", "/docs~/guide.pdf", "/docs/guide.pdf.", "/docs/guide.pdf%20", "/docs.%20/x",
	} {
		answer := answerTo(handler, http.MethodGet, target)
		if answer.Code != http.StatusNotFound || strings.Contains(answer.Body.String(), "content of") {
			t.Errorf("GET %s = %d %q, want 404", target, answer.Code, answer.Body)
		}
	}
}

func TestFilesSendsAFileUnderWellKnown(t *testing.T) {
	t.Parallel()

	folder := folderWithDates(".well-known/security.txt", "site/.well-known/assetlinks.json")
	handler := gospa.Files(folder, gospa.FilesOptions{})
	for target, contentType := range map[string]string{
		"/.well-known/security.txt":         "text/plain; charset=utf-8",
		"/site/.well-known/assetlinks.json": "application/json",
	} {
		answer := answerTo(handler, http.MethodGet, target)
		if answer.Code != http.StatusOK || answer.Header().Get("Content-Type") != contentType {
			t.Errorf("GET %s = %d %q, want 200 as %s", target, answer.Code, answer.Header().Get("Content-Type"), contentType)
		}
	}
}

func TestFilesAnswersNotFoundForAnEmptySegment(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithDates("logo.png", "docs/guide.pdf"), gospa.FilesOptions{})
	for _, target := range []string{"//logo.png", "/docs//guide.pdf", "//"} {
		if answer := answerTo(handler, http.MethodGet, target); answer.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %q, want 404", target, answer.Code, answer.Body)
		}
	}
}

func TestFilesAnswersOnlyGetAndHead(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithDates("logo.png"), gospa.FilesOptions{NotFound: callersNotFound})
	for _, method := range []string{
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodTrace,
	} {
		for _, target := range []string{"/logo.png", "/missing.png", "/.env"} {
			answer := answerTo(handler, method, target)
			if answer.Code != http.StatusMethodNotAllowed || answer.Header().Get("Allow") != "GET, HEAD" {
				t.Errorf("%s %s = %d allowing %q, want 405 allowing GET, HEAD",
					method, target, answer.Code, answer.Header().Get("Allow"))
			}
		}
	}
}

func TestFilesAnswersHeadWithTheHeadersAlone(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithDates("logo.png"), gospa.FilesOptions{})
	answer := answerTo(handler, http.MethodHead, "/logo.png")
	if answer.Code != http.StatusOK || answer.Body.Len() != 0 {
		t.Errorf("HEAD /logo.png = %d with %d bytes, want 200 with none", answer.Code, answer.Body.Len())
	}
	if got, want := answer.Header().Get("Content-Length"), strconv.Itoa(len("content of logo.png")); got != want {
		t.Errorf("HEAD /logo.png Content-Length = %q, want %s", got, want)
	}
}

func TestFilesSendsTheTypeOfEachNameFromItsOwnTable(t *testing.T) {
	t.Parallel()

	contentTypes := map[string]string{
		"page.html":        "text/html; charset=utf-8",
		"page.htm":         "text/html; charset=utf-8",
		"style.css":        "text/css; charset=utf-8",
		"app.js":           "text/javascript; charset=utf-8",
		"app.mjs":          "text/javascript; charset=utf-8",
		"data.json":        "application/json",
		"app.js.map":       "application/json",
		"site.webmanifest": "application/manifest+json",
		"robots.txt":       "text/plain; charset=utf-8",
		"feed.xml":         "text/xml; charset=utf-8",
		"logo.svg":         "image/svg+xml",
		"logo.png":         "image/png",
		"photo.jpg":        "image/jpeg",
		"photo.jpeg":       "image/jpeg",
		"anim.gif":         "image/gif",
		"photo.webp":       "image/webp",
		"photo.avif":       "image/avif",
		"favicon.ico":      "image/vnd.microsoft.icon",
		"font.woff":        "font/woff",
		"font.woff2":       "font/woff2",
		"font.ttf":         "font/ttf",
		"font.otf":         "font/otf",
		"module.wasm":      "application/wasm",
		"guide.pdf":        "application/pdf",
		"bundle.zip":       "application/zip",
		"song.mp3":         "audio/mpeg",
		"song.m4a":         "audio/mp4",
		"song.wav":         "audio/wav",
		"song.ogg":         "audio/ogg",
		"song.flac":        "audio/flac",
		"clip.mp4":         "video/mp4",
		"clip.webm":        "video/webm",
		"LOGO.PNG":         "image/png",
		"notes":            "application/octet-stream",
		"report.xyz":       "application/octet-stream",
		"archive.tar.gz":   "application/octet-stream",
	}
	folder := fstest.MapFS{}
	for name := range contentTypes {
		folder[name] = &fstest.MapFile{
			Data:    []byte("<!doctype html><script>window.loaded = true</script>"),
			ModTime: buildTime,
		}
	}
	handler := gospa.Files(folder, gospa.FilesOptions{})
	for name, contentType := range contentTypes {
		if got := answerTo(handler, http.MethodGet, "/"+name).Header().Get("Content-Type"); got != contentType {
			t.Errorf("GET /%s Content-Type = %q, want %q", name, got, contentType)
		}
	}
}

func TestFilesChecksADatedFileByItsDate(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithDates("logo.png"), gospa.FilesOptions{})
	answer := answerTo(handler, http.MethodGet, "/logo.png", "If-Modified-Since", "Sun, 01 Nov 2026 10:00:00 GMT")
	if answer.Code != http.StatusNotModified || answer.Body.Len() != 0 {
		t.Errorf("GET /logo.png since its date = %d %q, want 304 with no body", answer.Code, answer.Body)
	}
}

func TestFilesChecksAFileWithNoDateByATagOfItsContent(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithoutDates("logo.png"), gospa.FilesOptions{})
	tag := contentTag(t, answerTo(handler, http.MethodGet, "/logo.png"))
	tagCheckAnswer := answerTo(handler, http.MethodGet, "/logo.png", "If-None-Match", tag)
	if tagCheckAnswer.Code != http.StatusNotModified || tagCheckAnswer.Body.Len() != 0 {
		t.Errorf("GET /logo.png with its tag = %d %q, want 304 with no body", tagCheckAnswer.Code, tagCheckAnswer.Body)
	}
}

func TestFilesTagsAFileWithNoDateTheSameEachTimeAndApartFromOtherContent(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithoutDates("logo.png", "icon.png"), gospa.FilesOptions{})
	tag := contentTag(t, answerTo(handler, http.MethodGet, "/logo.png"))
	if secondTag := contentTag(t, answerTo(handler, http.MethodGet, "/logo.png")); secondTag != tag {
		t.Errorf("GET /logo.png again tagged %q, want %q", secondTag, tag)
	}
	if otherFileTag := contentTag(t, answerTo(handler, http.MethodGet, "/icon.png")); otherFileTag == tag {
		t.Errorf("GET /icon.png tagged %q, the same as another content", otherFileTag)
	}
}

// contentTag returns the tag of an answer that sent a file with no date, failing the test when it has another shape.
func contentTag(t *testing.T, answer *httptest.ResponseRecorder) string {
	t.Helper()
	if answer.Code != http.StatusOK {
		t.Fatalf("the answer = %d %q, want 200", answer.Code, answer.Body)
	}
	tag := answer.Header().Get("Etag")
	if !strongTagPattern.MatchString(tag) {
		t.Fatalf("the answer is tagged %q, want 32 hex digits in quotes", tag)
	}
	if !hasNoValue(answer.Header(), "Last-Modified") {
		t.Errorf("the answer Last-Modified = %q, want none", answer.Header().Values("Last-Modified"))
	}
	return tag
}

func TestFilesChecksAFileDatedAtTheEpochByATagOfItsContent(t *testing.T) {
	t.Parallel()

	folder := fstest.MapFS{"robots.txt": {Data: []byte("User-agent: *"), ModTime: time.Unix(0, 0)}}
	handler := gospa.Files(folder, gospa.FilesOptions{})
	tag := contentTag(t, answerTo(handler, http.MethodGet, "/robots.txt"))
	tagCheckAnswer := answerTo(handler, http.MethodGet, "/robots.txt", "If-None-Match", tag)
	if tagCheckAnswer.Code != http.StatusNotModified {
		t.Errorf("GET /robots.txt dated at the epoch with its tag = %d %q, want 304",
			tagCheckAnswer.Code, tagCheckAnswer.Body)
	}
}

func TestFilesSendsAPartOfAFile(t *testing.T) {
	t.Parallel()

	for name, folder := range foldersWithAndWithoutDates("docs/guide.pdf") {
		handler := gospa.Files(folder, gospa.FilesOptions{})
		answer := answerTo(handler, http.MethodGet, "/docs/guide.pdf", "Range", "bytes=0-6")
		if answer.Code != http.StatusPartialContent || answer.Body.String() != "content" {
			t.Errorf("GET the first 7 bytes of a %s /docs/guide.pdf = %d %q, want 206 content", name, answer.Code, answer.Body)
		}
	}
}

func TestFilesSendsAFileThatCannotSeek(t *testing.T) {
	t.Parallel()

	for name, folder := range foldersWithAndWithoutDates("logo.png") {
		handler := gospa.Files(unseekableFS{MapFS: folder}, gospa.FilesOptions{})
		for range 2 {
			answer := answerTo(handler, http.MethodGet, "/logo.png", "Range", "bytes=11-")
			if answer.Code != http.StatusPartialContent || answer.Body.String() != "logo.png" {
				t.Errorf("GET the end of a %s /logo.png that cannot seek = %d %q, want 206 logo.png",
					name, answer.Code, answer.Body)
			}
		}
	}
}

func TestFilesReadsAFileThatCannotSeekOnlyAsFarAsItSends(t *testing.T) {
	t.Parallel()

	size := 1 << 20
	folder := fstest.MapFS{"clip.mp4": {Data: make([]byte, size), ModTime: buildTime}}
	cases := []struct {
		method, rangeHeader string
		maxBytesRead        int64
	}{
		{method: http.MethodHead, maxBytesRead: 0},
		{method: http.MethodGet, rangeHeader: "bytes=0-0", maxBytesRead: 1},
		{method: http.MethodGet, rangeHeader: "bytes=0-99", maxBytesRead: 100},
	}
	for _, tc := range cases {
		bytesRead := &atomic.Int64{}
		handler := gospa.Files(unseekableFS{MapFS: folder, bytesRead: bytesRead}, gospa.FilesOptions{})
		answer := answerTo(handler, tc.method, "/clip.mp4", "Range", tc.rangeHeader)
		if got := bytesRead.Load(); got > tc.maxBytesRead {
			t.Errorf("%s /clip.mp4 %s read %d bytes, want at most %d", tc.method, tc.rangeHeader, got, tc.maxBytesRead)
		}
		if got := answer.Header().Get("Content-Length"); tc.rangeHeader == "" && got != strconv.Itoa(size) {
			t.Errorf("%s /clip.mp4 Content-Length = %q, want %d", tc.method, got, size)
		}
	}
}

func TestFilesSendsTheWholeFileThatCannotSeekForSeveralRanges(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(unseekableFS{MapFS: folderWithDates("logo.png")}, gospa.FilesOptions{})
	for _, rangeHeader := range []string{"bytes=11-12,0-3", "bytes=0-5,3-8", "bytes=0-1,5-6"} {
		request := httptest.NewRequest(http.MethodGet, "/logo.png", nil)
		request.Header.Set("Range", rangeHeader)
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		if answer.Code != http.StatusOK || answer.Body.String() != "content of logo.png" {
			t.Errorf("GET %s of /logo.png that cannot seek = %d %q, want 200 with the whole file",
				rangeHeader, answer.Code, answer.Body)
		}
		if got := request.Header.Get("Range"); got != rangeHeader {
			t.Errorf("GET %s of /logo.png left the request Range %q, want it as sent", rangeHeader, got)
		}
	}
}

func TestFilesSendsSeveralRangesOfAFileThatCanSeek(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithDates("logo.png"), gospa.FilesOptions{})
	answer := answerTo(handler, http.MethodGet, "/logo.png", "Range", "bytes=11-12,0-3")
	if answer.Code != http.StatusPartialContent {
		t.Fatalf("GET two ranges of /logo.png = %d %q, want 206", answer.Code, answer.Body)
	}
	if got := answer.Header().Get("Content-Type"); !strings.HasPrefix(got, "multipart/byteranges") {
		t.Errorf("GET two ranges of /logo.png Content-Type = %q, want multipart/byteranges", got)
	}
	body := answer.Body.String()
	if !strings.Contains(body, "\r\n\r\nlo\r\n") || !strings.Contains(body, "\r\n\r\ncont\r\n") {
		t.Errorf("GET two ranges of /logo.png = %q, want the parts lo and cont", body)
	}
}

func TestFilesSendsAChangedFileWithNoDateToABrowserHoldingItsOldTag(t *testing.T) {
	t.Parallel()

	folder := folderWithoutDates("logo.png")
	handler := gospa.Files(folder, gospa.FilesOptions{})
	oldTag := contentTag(t, answerTo(handler, http.MethodGet, "/logo.png"))
	folder["logo.png"].Data = []byte("a new logo")
	answer := answerTo(handler, http.MethodGet, "/logo.png", "If-None-Match", oldTag)
	if answer.Code != http.StatusOK || answer.Body.String() != "a new logo" {
		t.Fatalf("GET the changed /logo.png with its old tag = %d %q, want 200 a new logo", answer.Code, answer.Body)
	}
	if newTag := contentTag(t, answer); newTag == oldTag {
		t.Errorf("GET the changed /logo.png tagged %q, the tag of its old content", newTag)
	}
}

func TestFilesTagsAFileWithNoDateByTheBytesItSends(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithoutDates("docs/guide.pdf"), gospa.FilesOptions{})
	answer := answerTo(handler, http.MethodGet, "/docs/guide.pdf")
	sum := sha256.Sum256(answer.Body.Bytes())
	if got, want := contentTag(t, answer), `"`+hex.EncodeToString(sum[:16])+`"`; got != want {
		t.Errorf("GET /docs/guide.pdf %q tagged %s, want %s", answer.Body, got, want)
	}
}

func TestFilesSendsAFileWithNoDateThatCannotSeekWithNothingToCheck(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(unseekableFS{MapFS: folderWithoutDates("logo.png")}, gospa.FilesOptions{})
	answer := answerTo(handler, http.MethodGet, "/logo.png")
	if answer.Code != http.StatusOK || answer.Body.String() != "content of logo.png" {
		t.Fatalf("GET an undated /logo.png that cannot seek = %d %q, want 200 with the file", answer.Code, answer.Body)
	}
	for _, key := range []string{"ETag", "Last-Modified"} {
		if !hasNoValue(answer.Header(), key) {
			t.Errorf("GET an undated /logo.png that cannot seek %s = %q, want none", key, answer.Header().Values(key))
		}
	}
}

func TestFilesFollowsTheLinksOfASubFolderOnlyInsideIt(t *testing.T) {
	t.Parallel()

	folder := folderWithDates("public/logo.png", "public/docs/guide.pdf", "public/private.png", "private.png")
	linkTargets := map[string]string{
		"public/link.png":       "logo.png",
		"public/docs/up.png":    "../logo.png",
		"public/chain.png":      "link.png",
		"public/dotted.pdf":     "./docs/./guide.pdf",
		"public/docs-link":      "docs",
		"public/docs-up":        "docs/..",
		"public/outside.png":    "../private.png",
		"public/absolute.png":   "/logo.png",
		"public/loop.png":       "loop.png",
		"public/dangling.png":   "missing.png",
		"public/empty.png":      "",
		"public/via-empty.png":  "empty.png/logo.png",
		"public/file-slash.png": "logo.png/",
		"public/file-up.png":    "logo.png/../logo.png",
		"public/chain-41.png":   "logo.png",
	}
	for linkNumber := 1; linkNumber <= 40; linkNumber++ {
		linkTargets["public/chain-"+strconv.Itoa(linkNumber)+".png"] = "chain-" + strconv.Itoa(linkNumber+1) + ".png"
	}
	for name, target := range linkTargets {
		folder[name] = &fstest.MapFile{Data: []byte(target), Mode: fs.ModeSymlink, ModTime: buildTime}
	}
	subFolder, err := fs.Sub(folder, "public")
	if err != nil {
		t.Fatalf("Sub() = %v", err)
	}
	handler := gospa.Files(subFolder, gospa.FilesOptions{})
	for target, want := range map[string]int{
		"/link.png":       http.StatusOK,
		"/docs/up.png":    http.StatusOK,
		"/chain.png":      http.StatusOK,
		"/chain-2.png":    http.StatusOK,
		"/dotted.pdf":     http.StatusOK,
		"/docs-link":      http.StatusNotFound,
		"/docs-up":        http.StatusNotFound,
		"/outside.png":    http.StatusNotFound,
		"/absolute.png":   http.StatusNotFound,
		"/loop.png":       http.StatusNotFound,
		"/dangling.png":   http.StatusNotFound,
		"/empty.png":      http.StatusNotFound,
		"/via-empty.png":  http.StatusNotFound,
		"/file-slash.png": http.StatusNotFound,
		"/file-up.png":    http.StatusNotFound,
		"/chain-1.png":    http.StatusNotFound,
	} {
		if answer := answerTo(handler, http.MethodGet, target); answer.Code != want {
			t.Errorf("GET %s = %d %q, want %d", target, answer.Code, answer.Body, want)
		}
	}
}

func TestFilesSendsTheCallersNotFound(t *testing.T) {
	t.Parallel()

	handler := gospa.Files(folderWithDates("logo.png", "docs/guide.pdf"), gospa.FilesOptions{NotFound: callersNotFound})
	for _, target := range []string{"/missing.png", "/docs/", "/.env", "//logo.png"} {
		answer := answerTo(handler, http.MethodGet, target)
		if answer.Code != http.StatusTeapot || answer.Body.String() != "the caller's own answer" {
			t.Errorf("GET %s = %d %q, want the caller's own answer", target, answer.Code, answer.Body)
		}
	}
}
