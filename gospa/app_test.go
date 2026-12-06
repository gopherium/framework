// SPDX-License-Identifier: Apache-2.0

package gospa_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gopherium/framework/gospa"
)

// page is the page of the test apps.
const page = `<!doctype html><html><head><title>App</title></head><body><div id="root"></div></body></html>`

// newAppBuild returns a build with dates holding the page and each name with its own name as content.
func newAppBuild(names ...string) fstest.MapFS {
	build := folderWithDates(names...)
	build["index.html"] = &fstest.MapFile{Data: []byte(page), ModTime: buildTime}
	return build
}

// caseInsensitiveFS wraps a folder that opens a name in any case, as on macOS and Windows.
type caseInsensitiveFS struct {
	fstest.MapFS
}

// Open opens name in lower case.
func (c caseInsensitiveFS) Open(name string) (fs.File, error) {
	return c.MapFS.Open(strings.ToLower(name))
}

// newApp returns the handler App gives for build and opts, failing the test when App fails.
func newApp(t *testing.T, build fs.FS, opts gospa.AppOptions) http.Handler {
	t.Helper()
	handler, err := gospa.App(build, opts)
	if err != nil {
		t.Fatalf("App() = %v", err)
	}
	return handler
}

// checkPageAnswer checks that answer sends want as the page, checked on every load and dated by nothing.
func checkPageAnswer(t *testing.T, target string, answer *httptest.ResponseRecorder, want string) {
	t.Helper()
	header := answer.Header()
	if answer.Code != http.StatusOK || answer.Body.String() != want {
		t.Errorf("GET %s = %d %q, want 200 with the page %q", target, answer.Code, answer.Body, want)
	}
	for key, value := range map[string]string{
		"Content-Type":           "text/html; charset=utf-8",
		"Cache-Control":          "no-cache",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := header.Get(key); got != value {
			t.Errorf("GET %s %s = %q, want %q", target, key, got, value)
		}
	}
	if !hasNoValue(header, "Last-Modified") {
		t.Errorf("GET %s Last-Modified = %q, want none", target, header.Values("Last-Modified"))
	}
	if tag := header.Get("Etag"); !strongTagPattern.MatchString(tag) {
		t.Errorf("GET %s Etag = %q, want a tag of 32 hex digits in quotes", target, tag)
	}
}

func TestAppSendsThePageForEveryPathThatNamesNoFile(t *testing.T) {
	t.Parallel()

	handler := newApp(t, newAppBuild("favicon.svg", "images/logo.png"), gospa.AppOptions{})
	for _, target := range []string{
		"/", "/posts/42", "/settings/", "/images", "/images/", "/images/missing.png", "/favicon.svg/",
		"/index.html", "/.well-known/missing", "/assets-old/app.js", "/assetsfoo", "/docs/assets/missing.js",
	} {
		answer := answerTo(handler, http.MethodGet, target)
		checkPageAnswer(t, target, answer, page)
	}
}

func TestAppSendsThePageWithItsValuesForIndexHTMLInAnyCase(t *testing.T) {
	t.Parallel()

	build := caseInsensitiveFS{MapFS: newAppBuild()}
	handler, err := gospa.App(build, gospa.AppOptions{Meta: []gospa.Meta{{Name: "api-root", Content: "/api/"}}})
	if err != nil {
		t.Fatalf("App() = %v", err)
	}
	want := strings.Replace(page, "<head>", `<head><meta name="api-root" content="/api/">`, 1)
	for _, target := range []string{"/index.html", "/INDEX.HTML", "/Index.html"} {
		checkPageAnswer(t, target, answerTo(handler, http.MethodGet, target), want)
	}
}

func TestAppSendsThePageForAnEmptyPath(t *testing.T) {
	t.Parallel()

	handler := newApp(t, newAppBuild(), gospa.AppOptions{})
	answer := answerTo(http.StripPrefix("/admin", handler), http.MethodGet, "/admin")
	checkPageAnswer(t, "/admin", answer, page)
}

func TestAppSendsAFileTheBuildWrote(t *testing.T) {
	t.Parallel()

	handler := newApp(t, newAppBuild("images/logo.png", "docs/index.html", ".well-known/security.txt"), gospa.AppOptions{})
	for target, contentType := range map[string]string{
		"/images/logo.png":          "image/png",
		"/docs/index.html":          "text/html; charset=utf-8",
		"/.well-known/security.txt": "text/plain; charset=utf-8",
	} {
		answer := answerTo(handler, http.MethodGet, target)
		if answer.Code != http.StatusOK || answer.Body.String() != "content of "+target[1:] {
			t.Errorf("GET %s = %d %q, want 200 with the file", target, answer.Code, answer.Body)
		}
		if got := answer.Header().Get("Content-Type"); got != contentType {
			t.Errorf("GET %s Content-Type = %q, want %q", target, got, contentType)
		}
		if got := answer.Header().Get("Last-Modified"); got != "Sun, 01 Nov 2026 10:00:00 GMT" {
			t.Errorf("GET %s Last-Modified = %q, want the date of the file", target, got)
		}
	}
}

func TestAppAnswersNotFoundUnderAssetsForAPathThatNamesNoFile(t *testing.T) {
	t.Parallel()

	handler := newApp(t, newAppBuild("assets/index-DWLUpakq.js", "assets/fonts/inter-Bx3kP9qa.woff2"), gospa.AppOptions{})
	for _, target := range []string{
		"/assets/index-0ldHa5h1.js", "/assets/", "/assets", "/assets/fonts", "/assets/fonts/", "/assets/index-DWLUpakq.js/",
	} {
		answer := answerTo(handler, http.MethodGet, target)
		if answer.Code != http.StatusNotFound || strings.Contains(answer.Body.String(), "<html>") {
			t.Errorf("GET %s = %d %q, want 404", target, answer.Code, answer.Body)
		}
	}
}

func TestAppLetsABrowserKeepAHashedFileForTheWindow(t *testing.T) {
	t.Parallel()

	build := newAppBuild(
		"assets/index-DWLUpakq.js", "assets/vendor-a_B-9xYz.js", "assets/chunks/posts-0ldHa5h1.js",
		"assets/index-DWLUpakq.js.map", "assets/index-DWLUpak.js", "assets/logo.svg", "assets/index-DWLUpakq",
		"assets/index-DWLUpakqX.js", "docs/assets/index-DWLUpakq.js", "favicon-DWLUpakq.svg", "favicon.svg",
	)
	cases := map[time.Duration]string{
		0:                            "public, max-age=31536000, immutable",
		time.Hour:                    "public, max-age=3600, immutable",
		90*time.Minute + time.Second: "public, max-age=5401, immutable",
		1500 * time.Millisecond:      "public, max-age=1, immutable",
	}
	for maxAge, hashedCacheControl := range cases {
		handler := newApp(t, build, gospa.AppOptions{HashedMaxAge: maxAge})
		for target, want := range map[string]string{
			"/assets/index-DWLUpakq.js":        hashedCacheControl,
			"/assets/vendor-a_B-9xYz.js":       hashedCacheControl,
			"/assets/chunks/posts-0ldHa5h1.js": hashedCacheControl,
			"/assets/index-DWLUpakq.js.map":    hashedCacheControl,
			"/assets/index-DWLUpak.js":         "no-cache",
			"/assets/logo.svg":                 "no-cache",
			"/assets/index-DWLUpakq":           "no-cache",
			"/assets/index-DWLUpakqX.js":       "no-cache",
			"/docs/assets/index-DWLUpakq.js":   "no-cache",
			"/favicon-DWLUpakq.svg":            "no-cache",
			"/favicon.svg":                     "no-cache",
			"/":                                "no-cache",
			"/posts/42":                        "no-cache",
		} {
			if got := answerTo(handler, http.MethodGet, target).Header().Get("Cache-Control"); got != want {
				t.Errorf("GET %s with the window %v Cache-Control = %q, want %q", target, maxAge, got, want)
			}
		}
	}
	if gospa.DefaultHashedMaxAge != 365*24*time.Hour {
		t.Errorf("DefaultHashedMaxAge = %v, want one year", gospa.DefaultHashedMaxAge)
	}
}

func TestAppReadsThePageAgainEachTimeItIsSent(t *testing.T) {
	t.Parallel()

	build := newAppBuild()
	handler := newApp(t, build, gospa.AppOptions{})
	firstAnswer := answerTo(handler, http.MethodGet, "/posts/42")
	build["index.html"] = &fstest.MapFile{Data: []byte(`<!doctype html><title>Rebuilt</title>`), ModTime: buildTime}
	secondAnswer := answerTo(handler, http.MethodGet, "/posts/42", "If-None-Match", firstAnswer.Header().Get("Etag"))
	checkPageAnswer(t, "/posts/42", secondAnswer, `<!doctype html><title>Rebuilt</title>`)
}

func TestAppAnswersAServerErrorWhenThePageIsGone(t *testing.T) {
	t.Parallel()

	build := newAppBuild()
	handler := newApp(t, build, gospa.AppOptions{})
	delete(build, "index.html")
	answer := answerTo(handler, http.MethodGet, "/posts/42")
	if answer.Code != http.StatusInternalServerError || strings.Contains(answer.Body.String(), "index.html") {
		t.Errorf("GET /posts/42 with no page = %d %q, want 500 naming no file", answer.Code, answer.Body)
	}
}

func TestAppAnswersForbiddenAndNeverThePageForAFileItMayNotOpen(t *testing.T) {
	t.Parallel()

	build := permissionDeniedFS{
		MapFS:        newAppBuild("images/logo.png", "assets/index-DWLUpakq.js"),
		isDeniedName: map[string]bool{"images/logo.png": true, "assets/index-DWLUpakq.js": true},
	}
	handler := newApp(t, build, gospa.AppOptions{NotFound: callersNotFound})
	for _, target := range []string{"/images/logo.png", "/assets/index-DWLUpakq.js"} {
		if answer := answerTo(handler, http.MethodGet, target); answer.Code != http.StatusForbidden {
			t.Errorf("GET %s it may not open = %d %q, want 403", target, answer.Code, answer.Body)
		}
	}
}

func TestAppAnswersForbiddenAndNeverThePageForAFileInAFolderItMayNotLookInto(t *testing.T) {
	t.Parallel()

	build := lookupDeniedFS{
		folder:       newAppBuild("private/logo.png"),
		isDeniedName: map[string]bool{"private/logo.png": true},
	}
	handler := newApp(t, build, gospa.AppOptions{})
	if answer := answerTo(handler, http.MethodGet, "/private/logo.png"); answer.Code != http.StatusForbidden {
		t.Errorf("GET /private/logo.png in a folder it may not look into = %d %q, want 403", answer.Code, answer.Body)
	}
}

func TestAppAnswersForbiddenForEveryPagePathWhenThePageMayNotBeRead(t *testing.T) {
	t.Parallel()

	isDeniedName := map[string]bool{}
	handler := newApp(t, permissionDeniedFS{MapFS: newAppBuild(), isDeniedName: isDeniedName}, gospa.AppOptions{})
	isDeniedName["index.html"] = true
	for _, target := range []string{"/", "/posts/42", "/index.html"} {
		if answer := answerTo(handler, http.MethodGet, target); answer.Code != http.StatusForbidden {
			t.Errorf("GET %s with a page it may not read = %d %q, want 403", target, answer.Code, answer.Body)
		}
	}
}

func TestAppAnswersAServerErrorAndNeverThePageForAFileWithoutDetails(t *testing.T) {
	t.Parallel()

	build := &unseekableFS{MapFS: newAppBuild("images/logo.png")}
	handler := newApp(t, build, gospa.AppOptions{})
	build.doesStatFail = true
	answer := answerTo(handler, http.MethodGet, "/images/logo.png")
	if answer.Code != http.StatusInternalServerError || answer.Body.String() == page {
		t.Errorf("GET /images/logo.png without details = %d %q, want 500", answer.Code, answer.Body)
	}
}

func TestAppChecksThePageByATagOfTheBytesSentAndNeverByItsDate(t *testing.T) {
	t.Parallel()

	handler := newApp(t, newAppBuild(), gospa.AppOptions{})
	firstAnswer := answerTo(handler, http.MethodGet, "/posts/42")
	tag := firstAnswer.Header().Get("Etag")
	tagCheckAnswer := answerTo(handler, http.MethodGet, "/posts/42", "If-None-Match", tag)
	if tagCheckAnswer.Code != http.StatusNotModified || tagCheckAnswer.Body.Len() != 0 {
		t.Errorf("GET /posts/42 with its tag = %d %q, want 304 with no body", tagCheckAnswer.Code, tagCheckAnswer.Body)
	}
	laterDate := buildTime.Add(time.Hour).Format(http.TimeFormat)
	dateCheckAnswer := answerTo(handler, http.MethodGet, "/posts/42", "If-Modified-Since", laterDate)
	checkPageAnswer(t, "/posts/42", dateCheckAnswer, page)
}

func TestAppWritesItsValuesIntoThePage(t *testing.T) {
	t.Parallel()

	values := []gospa.Meta{{Name: "api-root", Content: "/api/"}, {Name: "write-timeout", Content: "30"}}
	handler := newApp(t, newAppBuild("help.html"), gospa.AppOptions{Meta: values})
	want := `<!doctype html><html><head><meta name="api-root" content="/api/"><meta name="write-timeout" content="30">` +
		`<title>App</title></head><body><div id="root"></div></body></html>`
	for _, target := range []string{"/", "/posts/42", "/index.html"} {
		answer := answerTo(handler, http.MethodGet, target)
		checkPageAnswer(t, target, answer, want)
	}
	if got := answerTo(handler, http.MethodGet, "/help.html").Body.String(); got != "content of help.html" {
		t.Errorf("GET /help.html = %q, want the file as built", got)
	}
}

func TestAppGivesThePageANewTagWhenItsValuesChange(t *testing.T) {
	t.Parallel()

	build := newAppBuild()
	oldValueHandler := newApp(t, build, gospa.AppOptions{Meta: []gospa.Meta{{Name: "write-timeout", Content: "30"}}})
	tag := answerTo(oldValueHandler, http.MethodGet, "/").Header().Get("Etag")
	newValueHandler := newApp(t, build, gospa.AppOptions{Meta: []gospa.Meta{{Name: "write-timeout", Content: "60"}}})
	answer := answerTo(newValueHandler, http.MethodGet, "/", "If-None-Match", tag)
	want := strings.Replace(page, "<head>", `<head><meta name="write-timeout" content="60">`, 1)
	checkPageAnswer(t, "/", answer, want)
}

func TestAppAnswersHeadWithTheHeadersOfThePage(t *testing.T) {
	t.Parallel()

	handler := newApp(t, newAppBuild(), gospa.AppOptions{})
	answer := answerTo(handler, http.MethodHead, "/posts/42")
	checkPageAnswer(t, "HEAD /posts/42", answer, "")
	if got := answer.Header().Get("Content-Length"); got != strconv.Itoa(len(page)) {
		t.Errorf("HEAD /posts/42 Content-Length = %q, want %d", got, len(page))
	}
}

func TestAppAnswersOnlyGetAndHead(t *testing.T) {
	t.Parallel()

	handler := newApp(t, newAppBuild("favicon.svg"), gospa.AppOptions{NotFound: callersNotFound})
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		for _, target := range []string{"/", "/posts/42", "/favicon.svg", "/assets/index-0ldHa5h1.js", "/.env"} {
			answer := answerTo(handler, method, target)
			if answer.Code != http.StatusMethodNotAllowed || answer.Header().Get("Allow") != "GET, HEAD" {
				t.Errorf("%s %s = %d allowing %q, want 405 allowing GET, HEAD",
					method, target, answer.Code, answer.Header().Get("Allow"))
			}
		}
	}
}

func TestAppNeverSendsAHiddenFileOrAPathWithAnEmptySegment(t *testing.T) {
	t.Parallel()

	build := newAppBuild(".env", ".git/config", "assets/index-DWLUpakq.js", "GIT~1/config", "index.html.", "INDEX~1.HTM")
	handler := newApp(t, build, gospa.AppOptions{})
	for _, target := range []string{
		"/.env", "/.git/config", "/.git/", "/../go.mod", "/%2e%2e/go.mod", "/posts/../.env",
		"//assets/index-DWLUpakq.js", "/posts//42", "//",
		"/GIT~1/config", "/index.html.", "/index.html%20", "/INDEX~1.HTM", "/posts/~42",
	} {
		answer := answerTo(handler, http.MethodGet, target)
		if answer.Code != http.StatusNotFound || answer.Body.String() == page {
			t.Errorf("GET %s = %d %q, want 404", target, answer.Code, answer.Body)
		}
	}
}

func TestAppSendsTheCallersNotFound(t *testing.T) {
	t.Parallel()

	handler := newApp(t, newAppBuild(".env"), gospa.AppOptions{NotFound: callersNotFound})
	for _, target := range []string{"/assets/index-0ldHa5h1.js", "/assets/", "/.env", "/posts//42"} {
		answer := answerTo(handler, http.MethodGet, target)
		if answer.Code != http.StatusTeapot || answer.Body.String() != "the caller's own answer" {
			t.Errorf("GET %s = %d %q, want the caller's own answer", target, answer.Code, answer.Body)
		}
	}
}

func TestAppIsNotSetUpWithoutWhatItNeeds(t *testing.T) {
	t.Parallel()

	buildWithAFolderPage := newAppBuild()
	buildWithAFolderPage["index.html"] = &fstest.MapFile{Mode: fs.ModeDir | 0o755}
	buildWithAPipePage := newAppBuild()
	buildWithAPipePage["index.html"] = &fstest.MapFile{Mode: fs.ModeNamedPipe}
	cases := []struct {
		name  string
		build fstest.MapFS
		opts  gospa.AppOptions
		want  string
	}{
		{name: "a build with no page", build: folderWithDates("favicon.svg"), want: "index.html"},
		{name: "a page that is a folder", build: buildWithAFolderPage, want: "index.html"},
		{name: "a page that is a named pipe", build: buildWithAPipePage, want: "index.html"},
		{
			name: "a value with no name",
			opts: gospa.AppOptions{Meta: []gospa.Meta{{Content: "30"}}},
			want: "gospa: page value 0 has no name",
		},
		{
			name: "a name given twice",
			opts: gospa.AppOptions{Meta: []gospa.Meta{{Name: "a", Content: "1"}, {Name: "a", Content: "2"}}},
			want: `gospa: page value "a" is given twice`,
		},
		{
			name: "a window below one second",
			opts: gospa.AppOptions{HashedMaxAge: 500 * time.Millisecond},
			want: "gospa: HashedMaxAge 500ms is below one second",
		},
		{
			name: "a negative window",
			opts: gospa.AppOptions{HashedMaxAge: -time.Hour},
			want: "gospa: HashedMaxAge -1h0m0s is below one second",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			build := testCase.build
			if build == nil {
				build = newAppBuild()
			}
			handler, err := gospa.App(build, testCase.opts)
			if err == nil || handler != nil {
				t.Fatalf("App() = %v, %v, want an error holding %q", handler, err, testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) || !strings.HasPrefix(err.Error(), "gospa: ") {
				t.Errorf("App() = %q, want a gospa error holding %q", err, testCase.want)
			}
		})
	}
}
