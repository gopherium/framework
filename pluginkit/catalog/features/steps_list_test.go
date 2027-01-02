// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha512"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/catalog"
	"github.com/gopherium/framework/pluginkit/catalog/catalogtest"
	"github.com/gopherium/framework/pluginkit/catalog/signature"
)

// newKey returns the signing key whose seed is 32 times seed.
func newKey(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
}

var (
	timestampKey = newKey(1)
	listKey      = newKey(2)
	otherKey     = newKey(3)
)

// keysBySigner are the signing keys by the name a scenario gives their owner.
var keysBySigner = map[string]ed25519.PrivateKey{"somebody else": otherKey, "the timestamp key": timestampKey}

// repositoryWorld is the repository of one scenario and what a program read from it.
type repositoryWorld struct {
	t                *testing.T
	list             catalog.List
	timestampExpires time.Time
	// listSigner and timestampSigner are the keys the files are signed with, whatever the program trusts.
	listSigner, timestampSigner ed25519.PrivateKey
	// hasUnknownField gives the first plugin of the list a field the program does not know.
	hasUnknownField bool
	// changeFiles changes the signed files, by path, before the web server sends them.
	changeFiles func(files map[string][]byte)
	// isListEndless makes the web server send the list without an end.
	isListEndless bool
	// maxListSize is the most bytes of a list the program accepts.
	maxListSize int64
	newestList  *catalog.List
	err         error
	mu          sync.Mutex
	// requests are what the web server was asked for, guarded by mu.
	requests []*http.Request
}

// newRepositoryWorld returns the world of one scenario, whose web server is gone after t.
func newRepositoryWorld(t *testing.T) *repositoryWorld {
	return &repositoryWorld{
		t: t, listSigner: listKey, timestampSigner: timestampKey, maxListSize: 1 << 20,
		timestampExpires: time.Date(2027, time.January, 8, 0, 0, 0, 0, time.UTC),
		changeFiles:      func(map[string][]byte) {},
	}
}

// addList makes the list of serial with the plugin id the newest one.
func (w *repositoryWorld) addList(serial int64, id string) {
	w.list = catalog.List{
		Serial: serial, Expires: time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC),
		Plugins: []catalog.Plugin{{ID: id}},
	}
}

// setListExpiry makes the list valid until date.
func (w *repositoryWorld) setListExpiry(date string) (err error) {
	w.list.Expires, err = time.Parse(time.DateOnly, date)
	return err
}

// setTimestampExpiry makes the timestamp file valid until date.
func (w *repositoryWorld) setTimestampExpiry(date string) (err error) {
	w.timestampExpires, err = time.Parse(time.DateOnly, date)
	return err
}

// changeLetter makes the web server send the list with one other letter.
func (w *repositoryWorld) changeLetter() {
	path := catalog.ListPath(w.list.Serial)
	w.changeFiles = func(files map[string][]byte) {
		files[path] = bytes.Replace(files[path], []byte("events"), []byte("eventz"), 1)
	}
}

// replaceText returns the signed file with newText in place of the first oldText, signed again with key.
func (w *repositoryWorld) replaceText(file []byte, oldText, newText string, key ed25519.PrivateKey) []byte {
	_, content, _ := bytes.Cut(file, []byte("\n"))
	if !bytes.Contains(content, []byte(oldText)) {
		w.t.Fatalf("the file has no %s, but is %s", oldText, content)
	}
	content = bytes.Replace(content, []byte(oldText), []byte(newText), 1)
	return slices.Concat([]byte(signature.Sign(key, sha512.Sum384(content))), []byte("\n"), content)
}

// setTimestampFormat gives the timestamp file another format and signs it again.
func (w *repositoryWorld) setTimestampFormat(format string) {
	w.changeFiles = func(files map[string][]byte) {
		files[catalog.TimestampPath] = w.replaceText(
			files[catalog.TimestampPath], `"format":1`, `"format":`+format, w.timestampSigner)
	}
}

// signFiles returns the files of the repository by path, as the web server sends them.
func (w *repositoryWorld) signFiles() (map[string][]byte, error) {
	listFile := catalogtest.SignList(w.t, w.list, w.listSigner)
	if w.hasUnknownField {
		listFile = w.replaceText(listFile, `"plugins":[{`, `"plugins":[{"rating":{"stars":5},`, w.listSigner)
	}
	signer := catalog.Signer{
		ListKeys: []ed25519.PublicKey{w.listSigner.Public().(ed25519.PublicKey)}, MaxListSize: int64(len(listFile)),
	}
	timestampFile, err := signer.SignTimestamp(listFile, w.timestampExpires, w.timestampSigner)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{catalog.TimestampPath: timestampFile, catalog.ListPath(w.list.Serial): listFile}
	w.changeFiles(files)
	return files, nil
}

// addRequest keeps r as the last request the web server has received.
func (w *repositoryWorld) addRequest(r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.requests = append(w.requests, r)
}

// receivedRequests returns the requests the web server has received so far.
func (w *repositoryWorld) receivedRequests() []*http.Request {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.requests)
}

// startServer returns the address of a web server with the files of the repository.
func (w *repositoryWorld) startServer() (*url.URL, error) {
	files, err := w.signFiles()
	if err != nil {
		return nil, err
	}
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.addRequest(r)
		path := strings.TrimPrefix(r.URL.Path, "/")
		_, writeErr := rw.Write(files[path])
		for w.isListEndless && path != catalog.TimestampPath && writeErr == nil {
			_, writeErr = rw.Write(make([]byte, 1<<16))
		}
	}))
	w.t.Cleanup(server.Close)
	return url.Parse(server.URL)
}

// readNewestList reads the newest list on date as a program that last read the list lastSerial.
func (w *repositoryWorld) readNewestList(ctx context.Context, lastSerial int64, date string) error {
	now, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return err
	}
	address, err := w.startServer()
	if err != nil {
		return err
	}
	repository := catalog.Repository{
		Address: address, Client: &http.Client{Timeout: 10 * time.Second}, MaxListSize: w.maxListSize,
		TimestampKeys: []ed25519.PublicKey{timestampKey.Public().(ed25519.PublicKey)},
		ListKeys:      []ed25519.PublicKey{listKey.Public().(ed25519.PublicKey)},
	}
	w.newestList, w.err = repository.FetchList(ctx, lastSerial, now)
	return nil
}

// checkNewestList checks that the program has the list of serial with the plugin id.
func (w *repositoryWorld) checkNewestList(serial int64, id string) error {
	if w.err != nil {
		return w.err
	}
	hasPlugin := slices.ContainsFunc(w.newestList.Plugins, func(plugin catalog.Plugin) bool { return plugin.ID == id })
	if w.newestList.Serial != serial || !hasPlugin {
		return fmt.Errorf("the program has the list %+v", w.newestList)
	}
	return nil
}

// pathOf returns the path of a file as a scenario names it, such as: timestamp file, or: list 20.
func pathOf(name string) string {
	if serial, isList := strings.CutPrefix(name, "list "); isList {
		return "v1/lists/" + serial + ".txt"
	}
	return "v1/timestamp.txt"
}

// checkRequests checks that the web server was asked for the files called names in that order and for nothing else.
func (w *repositoryWorld) checkRequests(names ...string) error {
	var got, want []string
	for _, request := range w.receivedRequests() {
		got = append(got, request.RequestURI)
	}
	for _, name := range names {
		want = append(want, "/"+pathOf(name))
	}
	if !slices.Equal(got, want) {
		return fmt.Errorf("the web server was asked for %q, want %q", got, want)
	}
	return nil
}

// checkHeaders checks that each request has the headers called names, in that order, and no other.
func (w *repositoryWorld) checkHeaders(names ...string) error {
	for _, request := range w.receivedRequests() {
		if got := slices.Sorted(maps.Keys(request.Header)); !slices.Equal(got, names) {
			return fmt.Errorf("the request for %s has the headers %q, want %q", request.RequestURI, got, names)
		}
	}
	return nil
}

// quotedPattern matches one text in quotes.
var quotedPattern = regexp.MustCompile(`"([^"]*)"`)

// checkRejected checks that the program has no list, and an error with the path of the file and each quoted text.
func (w *repositoryWorld) checkRejected(name, quotedTexts string) error {
	if w.err == nil || w.newestList != nil {
		return errors.New("it was not rejected")
	}
	texts := []string{pathOf(name)}
	for _, match := range quotedPattern.FindAllStringSubmatch(quotedTexts, -1) {
		texts = append(texts, match[1])
	}
	for _, text := range texts {
		if !strings.Contains(w.err.Error(), text) {
			return fmt.Errorf("the error does not name %q: %w", text, w.err)
		}
	}
	return nil
}

// bindListSteps binds the steps of list.feature.
func bindListSteps(sc *godog.ScenarioContext, w *repositoryWorld) {
	sc.Step(`^a repository whose newest list is (\d+) and names the plugin "([^"]*)"$`, w.addList)
	sc.Step(`^(somebody else|the timestamp key) signed the list$`, func(signer string) {
		w.listSigner = keysBySigner[signer]
	})
	sc.Step(`^(somebody else) signed the timestamp file$`, func(signer string) {
		w.timestampSigner = keysBySigner[signer]
	})
	sc.Step(`^its timestamp file is valid until (\S+)$`, w.setTimestampExpiry)
	sc.Step(`^its list is valid until (\S+)$`, w.setListExpiry)
	sc.Step(`^the plugin has a field the program does not know$`, func() { w.hasUnknownField = true })
	sc.Step(`^one letter of the list was changed$`, w.changeLetter)
	sc.Step(`^its timestamp file has the format (\d+)$`, w.setTimestampFormat)
	sc.Step(`^the web server never stops sending the list$`, func() { w.isListEndless = true })
	sc.Step(`^the program accepts a list of (\d+) bytes$`, func(size int64) { w.maxListSize = size })
	sc.Step(`^a program that last read the list (\d+) reads the newest list$`,
		func(ctx context.Context, lastSerial int64) error {
			return w.readNewestList(ctx, lastSerial, "2027-01-02")
		})
	sc.Step(`^a program reads the newest list on (\S+)$`,
		func(ctx context.Context, date string) error { return w.readNewestList(ctx, 0, date) })
	sc.Step(`^it has the list (\d+) with the plugin "([^"]*)"$`, w.checkNewestList)
	sc.Step(`^the repository was asked only for the (timestamp file)$`, func(name string) error {
		return w.checkRequests(name)
	})
	sc.Step(`^the repository was asked only for the (timestamp file) and the (list \d+)$`,
		func(name, nextName string) error { return w.checkRequests(name, nextName) })
	sc.Step(`^each request has only the headers "([^"]*)" and "([^"]*)"$`,
		func(name, nextName string) error { return w.checkHeaders(name, nextName) })
	sc.Step(`^it is rejected, and the error names the (timestamp file|list \d+)(?:,| and) (.*)$`, w.checkRejected)
}
