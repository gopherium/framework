// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"
)

// bindBuildSteps binds the steps that describe the folder and how it is served.
func bindBuildSteps(sc *godog.ScenarioContext) {
	sc.Step(`^a (built app|public folder) that holds ((?:"[^"]*"(?:, | and )?)+)$`, aBuiltAppOrPublicFolderThatHolds)
	sc.Step(`^a public folder that holds "([^"]*)" that reads:$`, aPublicFolderThatHoldsAFileThatReads)
	sc.Step(`^a built app whose page reads:$`, aBuiltAppWhosePageReads)
	sc.Step(`^the build holds no "([^"]*)"$`, theBuildHoldsNoFile)
	sc.Step(`^the build writes "([^"]*)"(?: again)? as:$`, theBuildWritesTheFileAs)
	sc.Step(`^the window for hashed files is (\d+) hours?$`, theWindowForHashedFilesIsHours)
	sc.Step(`^the files were last changed at "([^"]*)"$`, theFilesWereLastChangedAt)
	sc.Step(`^the files carry no date, as embedded files do$`, theFilesCarryNoDate)
	sc.Step(`^the app carries the value "([^"]*)" set to "([^"]*)"$`, theAppCarriesTheValueSetTo)
	sc.Step(`^the app carries the value "([^"]*)" set to:$`, theAppCarriesTheValueSetToTheDocString)
	sc.Step(`^the caller answers not found in its own way$`, theCallerAnswersNotFoundInItsOwnWay)
}

// bindRequestSteps binds the steps in which a browser asks and the program starts.
func bindRequestSteps(sc *godog.ScenarioContext) {
	sc.Step(`^a browser asks for "([^"]*)"$`, aBrowserAsksFor)
	sc.Step(`^the browser asks for "([^"]*)" again with the (tag|date) it got$`, theBrowserAsksAgainWithTheTagOrDateItGot)
	sc.Step(`^a browser asks for "([^"]*)" with the method "([^"]*)"$`, aBrowserAsksForAPathWithTheMethod)
	sc.Step(`^a browser asks for "([^"]*)" with the range "([^"]*)"$`, aBrowserAsksForAPathWithTheRange)
	sc.Step(`^the program starts again with the value "([^"]*)" set to "([^"]*)"$`, theProgramStartsAgainWithTheValueSetTo)
	sc.Step(`^the app is set up$`, theAppIsSetUp)
}

// bindAnswerSteps binds the steps that check the answer.
func bindAnswerSteps(sc *godog.ScenarioContext) {
	sc.Step(`^the answer is the page$`, theAnswerIsThePage)
	sc.Step(`^the answer is the file "([^"]*)" with the type "([^"]*)"$`, theAnswerIsTheFileWithTheType)
	sc.Step(`^the answer is not found$`, theAnswerIsNotFound)
	sc.Step(`^the answer reads:$`, theAnswerReads)
	sc.Step(`^the answer holds:$`, theAnswerHolds)
	sc.Step(`^the answer carries "([^":]+): ([^"]*)"$`, theAnswerCarriesTheHeader)
	sc.Step(`^the answer carries a tag$`, theAnswerCarriesATag)
	sc.Step(`^the answer carries no date$`, theAnswerCarriesNoDate)
	sc.Step(`^the answer is 304 with no body$`, theAnswerIs304WithNoBody)
	sc.Step(`^the answer is 405 allowing "([^"]*)"$`, theAnswerIs405Allowing)
	sc.Step(`^the answer is 206 holding the first (\d+) bytes of "([^"]*)"$`, theAnswerIs206HoldingTheFirstBytesOf)
	sc.Step(`^the answer carries the length of the page$`, theAnswerCarriesTheLengthOfThePage)
	sc.Step(`^the answer has no body$`, theAnswerHasNoBody)
	sc.Step(`^setting it up fails naming "([^"]*)"$`, settingItUpFailsNaming)
	sc.Step(`^the caller's own answer is sent$`, theCallersOwnAnswerIsSent)
}

// aBuiltAppOrPublicFolderThatHolds puts each name of quotedList in a folder served as folderKind, index.html as a page.
func aBuiltAppOrPublicFolderThatHolds(ctx context.Context, folderKind, quotedList string) {
	w := worldOf(ctx)
	w.isApp = folderKind == "built app"
	for _, name := range quotedNames(quotedList) {
		content := "content of " + name
		if name == "index.html" {
			content = defaultPage
		}
		w.write(name, content)
	}
}

// aPublicFolderThatHoldsAFileThatReads puts name in a public folder with the doc string as its content.
func aPublicFolderThatHoldsAFileThatReads(ctx context.Context, name string, docString *godog.DocString) {
	worldOf(ctx).write(name, docString.Content)
}

// aBuiltAppWhosePageReads makes the scenario a built app whose page is the doc string.
func aBuiltAppWhosePageReads(ctx context.Context, docString *godog.DocString) {
	w := worldOf(ctx)
	w.isApp = true
	w.write("index.html", docString.Content)
}

// theBuildHoldsNoFile takes name out of the build.
func theBuildHoldsNoFile(ctx context.Context, name string) {
	delete(worldOf(ctx).folder, name)
}

// theBuildWritesTheFileAs puts name in the build with the doc string as its content.
func theBuildWritesTheFileAs(ctx context.Context, name string, docString *godog.DocString) {
	worldOf(ctx).write(name, docString.Content)
}

// theWindowForHashedFilesIsHours sets how many hours a browser keeps a hashed file.
func theWindowForHashedFilesIsHours(ctx context.Context, hours int) {
	worldOf(ctx).opts.HashedMaxAge = time.Duration(hours) * time.Hour
}

// theFilesWereLastChangedAt makes every file carry the date modTimeText gives in RFC 3339.
func theFilesWereLastChangedAt(ctx context.Context, modTimeText string) error {
	modTime, err := time.Parse(time.RFC3339, modTimeText)
	if err != nil {
		return err
	}
	worldOf(ctx).setModTime(modTime)
	return nil
}

// theFilesCarryNoDate makes every file carry no date.
func theFilesCarryNoDate(ctx context.Context) {
	worldOf(ctx).setModTime(time.Time{})
}

// theAppCarriesTheValueSetTo makes the page carry content under name.
func theAppCarriesTheValueSetTo(ctx context.Context, name, content string) {
	worldOf(ctx).setValue(name, content)
}

// theAppCarriesTheValueSetToTheDocString makes the page carry the doc string under name.
func theAppCarriesTheValueSetToTheDocString(ctx context.Context, name string, docString *godog.DocString) {
	worldOf(ctx).setValue(name, docString.Content)
}

// theCallerAnswersNotFoundInItsOwnWay makes the caller answer not found with its own body.
func theCallerAnswersNotFoundInItsOwnWay(ctx context.Context) {
	worldOf(ctx).opts.NotFound = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(callersAnswer))
	})
}

// aBrowserAsksFor sends a GET for target.
func aBrowserAsksFor(ctx context.Context, target string) error {
	return worldOf(ctx).sendRequest(http.MethodGet, target)
}

// theBrowserAsksAgainWithTheTagOrDateItGot sends a GET for target that checks the tag or the date the last answer gave.
func theBrowserAsksAgainWithTheTagOrDateItGot(ctx context.Context, target, validator string) error {
	w := worldOf(ctx)
	if validator == "tag" {
		return w.sendRequest(http.MethodGet, target, "If-None-Match", w.tag)
	}
	return w.sendRequest(http.MethodGet, target, "If-Modified-Since", w.lastModified)
}

// aBrowserAsksForAPathWithTheMethod sends a request for target with method.
func aBrowserAsksForAPathWithTheMethod(ctx context.Context, target, method string) error {
	return worldOf(ctx).sendRequest(method, target)
}

// aBrowserAsksForAPathWithTheRange sends a GET for the part of target that rangeHeader names.
func aBrowserAsksForAPathWithTheRange(ctx context.Context, target, rangeHeader string) error {
	return worldOf(ctx).sendRequest(http.MethodGet, target, "Range", rangeHeader)
}

// theProgramStartsAgainWithTheValueSetTo sets the value under name to content and sets the app up again.
func theProgramStartsAgainWithTheValueSetTo(ctx context.Context, name, content string) {
	w := worldOf(ctx)
	w.setValue(name, content)
	w.handler = nil
}

// theAppIsSetUp sets the app up and keeps the error App gives.
func theAppIsSetUp(ctx context.Context) {
	worldOf(ctx).setUp()
}

// theAnswerIsThePage checks that the answer is index.html with every value the app carries written in.
func theAnswerIsThePage(ctx context.Context) error {
	w := worldOf(ctx)
	if err := checkStatusCode(w, http.StatusOK); err != nil {
		return err
	}
	if contentType := w.answer.Header().Get("Content-Type"); contentType != "text/html; charset=utf-8" {
		return fmt.Errorf("the answer to %s is typed %q, not as a page", w.path, contentType)
	}
	body := w.answer.Body.String()
	for _, meta := range w.opts.Meta {
		element := `<meta name="` + html.EscapeString(meta.Name) + `" content="` + html.EscapeString(meta.Content) + `">`
		if strings.Count(body, element) != 1 {
			return fmt.Errorf("the page %q does not hold %q once", body, element)
		}
		body = strings.Replace(body, element, "", 1)
	}
	if page := string(w.folder["index.html"].Data); body != page {
		return fmt.Errorf("the answer to %s reads %q, not the page %q", w.path, w.answer.Body, page)
	}
	return nil
}

// theAnswerIsTheFileWithTheType checks that the answer sends the file name typed as contentType.
func theAnswerIsTheFileWithTheType(ctx context.Context, name, contentType string) error {
	w := worldOf(ctx)
	if err := checkStatusCode(w, http.StatusOK); err != nil {
		return err
	}
	if got := w.answer.Header().Get("Content-Type"); got != contentType {
		return fmt.Errorf("the answer to %s is typed %q, not %q", w.path, got, contentType)
	}
	if body, want := w.answer.Body.String(), string(w.folder[name].Data); body != want {
		return fmt.Errorf("the answer to %s reads %q, not the file %q", w.path, body, want)
	}
	return nil
}

// theAnswerIsNotFound checks that the answer is 404.
func theAnswerIsNotFound(ctx context.Context) error {
	return checkStatusCode(worldOf(ctx), http.StatusNotFound)
}

// theAnswerReads checks that the answer reads the doc string exactly.
func theAnswerReads(ctx context.Context, docString *godog.DocString) error {
	w := worldOf(ctx)
	if body := w.answer.Body.String(); body != docString.Content {
		return fmt.Errorf("the answer to %s reads %q, not %q", w.path, body, docString.Content)
	}
	return nil
}

// theAnswerHolds checks that the answer holds the doc string.
func theAnswerHolds(ctx context.Context, docString *godog.DocString) error {
	w := worldOf(ctx)
	if body := w.answer.Body.String(); !strings.Contains(body, docString.Content) {
		return fmt.Errorf("the answer to %s reads %q, which does not hold %q", w.path, body, docString.Content)
	}
	return nil
}

// theAnswerCarriesTheHeader checks that the answer carries value under key.
func theAnswerCarriesTheHeader(ctx context.Context, key, value string) error {
	w := worldOf(ctx)
	if got := w.answer.Header().Get(key); got != value {
		return fmt.Errorf("the answer to %s carries %s %q, not %q", w.path, key, got, value)
	}
	return nil
}

// theAnswerCarriesATag checks that the answer carries an entity tag.
func theAnswerCarriesATag(ctx context.Context) error {
	w := worldOf(ctx)
	if tag := w.answer.Header().Get("ETag"); !strings.HasPrefix(tag, `"`) || !strings.HasSuffix(tag, `"`) {
		return fmt.Errorf("the answer to %s carries the tag %q, not a strong tag", w.path, tag)
	}
	return nil
}

// theAnswerCarriesNoDate checks that the answer carries no Last-Modified date.
func theAnswerCarriesNoDate(ctx context.Context) error {
	w := worldOf(ctx)
	if lastModifiedValues := w.answer.Header().Values("Last-Modified"); len(lastModifiedValues) > 0 {
		return fmt.Errorf("the answer to %s carries the date %q", w.path, lastModifiedValues)
	}
	return nil
}

// theAnswerIs304WithNoBody checks that the answer is 304 with no body.
func theAnswerIs304WithNoBody(ctx context.Context) error {
	w := worldOf(ctx)
	if err := checkStatusCode(w, http.StatusNotModified); err != nil {
		return err
	}
	return theAnswerHasNoBody(ctx)
}

// theAnswerIs405Allowing checks that the answer is 405 and allows methods.
func theAnswerIs405Allowing(ctx context.Context, methods string) error {
	w := worldOf(ctx)
	if err := checkStatusCode(w, http.StatusMethodNotAllowed); err != nil {
		return err
	}
	return theAnswerCarriesTheHeader(ctx, "Allow", methods)
}

// theAnswerIs206HoldingTheFirstBytesOf checks that the answer is 206 holding the first byteCount bytes of name.
func theAnswerIs206HoldingTheFirstBytesOf(ctx context.Context, byteCount int, name string) error {
	w := worldOf(ctx)
	if err := checkStatusCode(w, http.StatusPartialContent); err != nil {
		return err
	}
	if body, want := w.answer.Body.String(), string(w.folder[name].Data[:byteCount]); body != want {
		return fmt.Errorf("the answer to %s holds %q, not %q", w.path, body, want)
	}
	return nil
}

// theAnswerCarriesTheLengthOfThePage checks that the answer carries the length of the page a GET of its path sends.
func theAnswerCarriesTheLengthOfThePage(ctx context.Context) error {
	w := worldOf(ctx)
	headAnswer := w.answer
	if err := w.sendRequest(http.MethodGet, w.path); err != nil {
		return err
	}
	contentLength, want := headAnswer.Header().Get("Content-Length"), strconv.Itoa(w.answer.Body.Len())
	w.answer = headAnswer
	if contentLength != want {
		return fmt.Errorf("the answer to HEAD %s carries the length %q, not %s", w.path, contentLength, want)
	}
	return nil
}

// theAnswerHasNoBody checks that the answer has no body.
func theAnswerHasNoBody(ctx context.Context) error {
	w := worldOf(ctx)
	if w.answer.Body.Len() != 0 {
		return fmt.Errorf("the answer to %s has the body %q", w.path, w.answer.Body)
	}
	return nil
}

// settingItUpFailsNaming checks that App failed with an error naming name.
func settingItUpFailsNaming(ctx context.Context, name string) error {
	w := worldOf(ctx)
	if w.setupErr == nil {
		return errors.New("the app was set up")
	}
	if !strings.Contains(w.setupErr.Error(), name) {
		return fmt.Errorf("setting the app up failed with %q, which does not name %q", w.setupErr, name)
	}
	return nil
}

// theCallersOwnAnswerIsSent checks that the answer is the caller's own not found answer.
func theCallersOwnAnswerIsSent(ctx context.Context) error {
	w := worldOf(ctx)
	if err := checkStatusCode(w, http.StatusNotFound); err != nil {
		return err
	}
	if body := w.answer.Body.String(); body != callersAnswer {
		return fmt.Errorf("the answer to %s reads %q, not the caller's own answer", w.path, body)
	}
	return nil
}

// checkStatusCode checks that the answer has the status code.
func checkStatusCode(w *world, code int) error {
	if w.answer == nil {
		return errors.New("no browser asked for anything")
	}
	if w.answer.Code != code {
		return fmt.Errorf("the answer to %s is %d %q, not %d", w.path, w.answer.Code, w.answer.Body, code)
	}
	return nil
}
