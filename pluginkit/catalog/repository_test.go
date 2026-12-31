// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gopherium/framework/pluginkit/catalog"
	"github.com/gopherium/framework/pluginkit/catalog/catalogtest"
	"github.com/gopherium/framework/pluginkit/catalog/signature"
)

// newKey returns the signing key whose seed is 32 times seed.
func newKey(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
}

// publicKeys returns the public keys of keys.
func publicKeys(keys ...ed25519.PrivateKey) []ed25519.PublicKey {
	var public []ed25519.PublicKey
	for _, key := range keys {
		public = append(public, key.Public().(ed25519.PublicKey))
	}
	return public
}

var (
	timestampKey = newKey(1)
	listKey      = newKey(2)
	otherKey     = newKey(3)
)

// webServer serves the files of a repository by their paths and keeps what it was asked.
type webServer struct {
	*httptest.Server
	mu       sync.Mutex
	handlers map[string]http.HandlerFunc
	requests []*http.Request
}

// newWebServer returns a web server that serves no file yet.
func newWebServer(t *testing.T) *webServer {
	t.Helper()
	server := &webServer{handlers: map[string]http.HandlerFunc{}}
	server.Server = httptest.NewTLSServer(server)
	t.Cleanup(server.Close)
	return server
}

// ServeHTTP answers with the handler of the path.
func (s *webServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r)
	if handler := s.handlers[r.URL.Path]; handler != nil {
		handler(w, r)
		return
	}
	http.NotFound(w, r)
}

// receivedRequests returns the requests the web server has received so far.
func (s *webServer) receivedRequests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// handleFunc answers the path with handler from now on.
func (s *webServer) handleFunc(path string, handler http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers["/packages/"+path] = handler
}

// serveFile answers the path with content from now on.
func (s *webServer) serveFile(path string, content []byte) {
	s.handleFunc(path, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(content) })
}

// publish serves listFile as the list 20 and a timestamp file that names it, valid until 8 January.
func (s *webServer) publish(t *testing.T, listFile []byte) {
	t.Helper()
	timestampFile, err := newSigner().SignTimestamp(listFile, january(8), timestampKey)
	if err != nil {
		t.Fatal(err)
	}
	s.serveFile(catalog.TimestampPath, timestampFile)
	s.serveFile(catalog.ListPath(20), listFile)
}

// newRepository returns the repository of the web server, whose certificate only its own client trusts.
func (s *webServer) newRepository(t *testing.T) catalog.Repository {
	t.Helper()
	address, err := url.Parse(s.URL + "/packages")
	if err != nil {
		t.Fatal(err)
	}
	return catalog.Repository{
		Address: address, Client: s.Client(), MaxListSize: 1 << 20,
		TimestampKeys: publicKeys(timestampKey), ListKeys: publicKeys(listKey),
	}
}

// signText returns a file with the signature of text in its first line.
func signText(text string, key ed25519.PrivateKey) []byte {
	return []byte(signature.Sign(key, sha512.Sum384([]byte(text))) + "\n" + text)
}

// timestampText returns the content of a timestamp file that names listFile, with changes to its fields.
func timestampText(t *testing.T, listFile []byte, changes map[string]any) string {
	t.Helper()
	checksum := sha256.Sum256(listFile)
	fields := map[string]any{
		"type": "timestamp", "format": 1, "serial": 20, "expires": january(8),
		"size": len(listFile), "checksum": hex.EncodeToString(checksum[:]),
	}
	for name, value := range changes {
		fields[name] = value
	}
	text, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestTheNewestListIsRead(t *testing.T) {
	t.Parallel()

	server := newWebServer(t)
	server.publish(t, catalogtest.SignList(t, newList(), listKey))

	list, err := server.newRepository(t).FetchList(t.Context(), 0, january(2))

	if want := newList(); err != nil || !reflect.DeepEqual(*list, want) {
		t.Errorf("FetchList() = %+v, %v, want %+v", list, err, want)
	}
}

func TestAnyTrustedKeyCanSign(t *testing.T) {
	t.Parallel()

	server := newWebServer(t)
	server.publish(t, catalogtest.SignList(t, newList(), listKey))
	repository := server.newRepository(t)
	repository.TimestampKeys = publicKeys(otherKey, timestampKey)
	repository.ListKeys = publicKeys(otherKey, listKey)

	if _, err := repository.FetchList(t.Context(), 0, january(2)); err != nil {
		t.Errorf("FetchList() = %v with a second trusted key, want nil", err)
	}
}

func TestARequestAsksForACompressedFileAndSaysNothingElse(t *testing.T) {
	t.Parallel()

	server := newWebServer(t)
	server.publish(t, catalogtest.SignList(t, newList(), listKey))

	if _, err := server.newRepository(t).FetchList(t.Context(), 10, january(2)); err != nil {
		t.Fatal(err)
	}

	var addresses []string
	wantHeader := http.Header{"Accept-Encoding": {"gzip"}, "User-Agent": {"Go-http-client/1.1"}}
	for _, request := range server.receivedRequests() {
		addresses = append(addresses, request.RequestURI)
		if !reflect.DeepEqual(request.Header, wantHeader) {
			t.Errorf("the request for %s has the header %v, want %v", request.RequestURI, request.Header, wantHeader)
		}
	}
	if want := []string{"/packages/v1/timestamp.txt", "/packages/v1/lists/20.txt"}; !slices.Equal(addresses, want) {
		t.Errorf("the repository was asked for %q, want %q", addresses, want)
	}
}

func TestATimestampFileThatCannotBeTrustedIsRejected(t *testing.T) {
	t.Parallel()

	listFile := catalogtest.SignList(t, newList(), listKey)
	for _, tc := range []struct {
		name          string
		timestampFile []byte
		wantTexts     []string
	}{
		{"signed by another key", signText(timestampText(t, listFile, nil), otherKey), []string{"signature"}},
		{"signed by the list key", signText(timestampText(t, listFile, nil), listKey), []string{"signature"}},
		{"without a signature", []byte(timestampText(t, listFile, nil)), []string{"signature", "1 keys"}},
		{"empty", nil, []string{"signature"}},
		{"not JSON", signText("not JSON", timestampKey), []string{"invalid character"}},
		{"that is a list", catalogtest.SignList(t, newList(), timestampKey), []string{`"list"`, `"timestamp"`}},
		{"of another format", signText(timestampText(t, listFile, map[string]any{"format": 2, "size": "large"}),
			timestampKey), []string{"format 2", "format 1"}},
		{"of a wrong type", signText(timestampText(t, listFile, map[string]any{"size": "large"}), timestampKey),
			[]string{"size"}},
		{"expired at this moment", signText(timestampText(t, listFile, map[string]any{"expires": january(2)}), timestampKey),
			[]string{"2027-01-02T00:00:00Z"}},
		{"without an expiry", signText(timestampText(t, listFile, map[string]any{"expires": nil}), timestampKey),
			[]string{"0001-01-01T00:00:00Z", "2027-01-02T00:00:00Z"}},
		{"older than the last list", signText(timestampText(t, listFile, map[string]any{"serial": 9}), timestampKey),
			[]string{"list 9", "list 10"}},
		{"with a list too large", signText(timestampText(t, listFile, map[string]any{"size": 1<<20 + 1}), timestampKey),
			[]string{"1048577 bytes", "1048576 bytes"}},
		{"too large itself", bytes.Repeat([]byte("a"), 1<<16+1), []string{"65536 bytes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := newWebServer(t)
			server.serveFile(catalog.TimestampPath, tc.timestampFile)
			server.serveFile(catalog.ListPath(20), listFile)

			list, err := server.newRepository(t).FetchList(t.Context(), 10, january(2))

			if list != nil {
				t.Errorf("FetchList() = %+v, want no list", list)
			}
			checkErrorNames(t, err, append(tc.wantTexts, "catalog: ", server.URL+"/packages/v1/timestamp.txt")...)
			if count := len(server.receivedRequests()); count != 1 {
				t.Errorf("the repository was asked %d times, want once", count)
			}
		})
	}
}

func TestAListThatCannotBeTrustedIsRejected(t *testing.T) {
	t.Parallel()

	const validList = `"type": "list", "expires": "2027-01-31T00:00:00Z"`
	for _, tc := range []struct {
		name      string
		listFile  []byte
		wantTexts []string
	}{
		{"signed by another key", catalogtest.SignList(t, newList(), otherKey), []string{"signature"}},
		{"signed by the timestamp key", catalogtest.SignList(t, newList(), timestampKey), []string{"signature"}},
		{"not JSON", signText("not JSON", listKey), []string{"invalid character"}},
		{"that is a timestamp file", signText(timestampText(t, nil, nil), listKey), []string{`"timestamp"`, `"list"`}},
		{"of another format", signText(`{`+validList+`, "format": 2, "serial": 20, "stores": 1}`, listKey),
			[]string{"format 2", "format 1"}},
		{"of a wrong type", signText(`{`+validList+`, "format": 1, "serial": 20, "stores": 1}`, listKey), []string{"stores"}},
		{"of another serial", signText(`{`+validList+`, "format": 1, "serial": 21}`, listKey),
			[]string{"list 21", "list 20"}},
		{"expired at this moment", signText(`{"type": "list", "format": 1, "serial": 20, "expires": "2027-01-02T00:00:00Z"}`,
			listKey), []string{"2027-01-02T00:00:00Z"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := newWebServer(t)
			server.serveFile(catalog.TimestampPath, signText(timestampText(t, tc.listFile, nil), timestampKey))
			server.serveFile(catalog.ListPath(20), tc.listFile)

			list, err := server.newRepository(t).FetchList(t.Context(), 10, january(2))

			if list != nil {
				t.Errorf("FetchList() = %+v, want no list", list)
			}
			checkErrorNames(t, err, append(tc.wantTexts, "catalog: ", server.URL+"/packages/v1/lists/20.txt")...)
		})
	}
}

func TestOnlyTheListTheTimestampFileNamesIsRead(t *testing.T) {
	t.Parallel()

	listFile := catalogtest.SignList(t, newList(), listKey)
	otherList := newList()
	otherList.Plugins[0].Name = "Museums"
	otherListFile := catalogtest.SignList(t, otherList, listKey)
	if len(otherListFile) != len(listFile) {
		t.Fatalf("the other list file has %d bytes, want %d", len(otherListFile), len(listFile))
	}
	for _, tc := range []struct {
		name      string
		listFile  []byte
		wantTexts []string
	}{
		{"one byte shorter", listFile[:len(listFile)-1], []string{"SHA-256"}},
		{"one byte longer", append(bytes.Clone(listFile), '\n'), []string{fmt.Sprint(len(listFile), " bytes")}},
		{"as long and signed", otherListFile, []string{"SHA-256"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := newWebServer(t)
			server.publish(t, listFile)
			server.serveFile(catalog.ListPath(20), tc.listFile)

			_, err := server.newRepository(t).FetchList(t.Context(), 10, january(2))

			checkErrorNames(t, err, append(tc.wantTexts, "v1/lists/20.txt")...)
		})
	}
}

func TestAListOfExactlyTheAcceptedSizeIsRead(t *testing.T) {
	t.Parallel()

	server := newWebServer(t)
	listFile := catalogtest.SignList(t, newList(), listKey)
	server.publish(t, listFile)
	repository := server.newRepository(t)
	repository.MaxListSize = int64(len(listFile))

	if _, err := repository.FetchList(t.Context(), 20, january(2)); err != nil {
		t.Errorf("FetchList() = %v for a list of the accepted size and the last serial, want nil", err)
	}
}

func TestAFileWithoutAnEndIsNotReadToTheEnd(t *testing.T) {
	t.Parallel()

	for _, path := range []string{catalog.TimestampPath, catalog.ListPath(20)} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			server := newWebServer(t)
			server.publish(t, catalogtest.SignList(t, newList(), listKey))
			server.handleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
				for err := error(nil); err == nil; {
					_, err = w.Write(make([]byte, 1<<16))
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			_, err := server.newRepository(t).FetchList(ctx, 10, january(2))

			checkErrorNames(t, err, path, "bytes")
			if ctx.Err() != nil {
				t.Error("FetchList() read on until its time was over")
			}
		})
	}
}

func TestAnOlderListIsToldApartFromOtherErrors(t *testing.T) {
	t.Parallel()

	server := newWebServer(t)
	server.publish(t, catalogtest.SignList(t, newList(), listKey))

	_, olderListErr := server.newRepository(t).FetchList(t.Context(), 21, january(2))
	_, expiredErr := server.newRepository(t).FetchList(t.Context(), 20, january(8))

	if !errors.Is(olderListErr, catalog.ErrOlderList) {
		t.Errorf("FetchList() = %v after the list 21, want %v", olderListErr, catalog.ErrOlderList)
	}
	if expiredErr == nil || errors.Is(expiredErr, catalog.ErrOlderList) {
		t.Errorf("FetchList() = %v on the last day, want another error than %v", expiredErr, catalog.ErrOlderList)
	}
}

func TestAnErrorHasNoTextOfTheServer(t *testing.T) {
	t.Parallel()

	const serverText = "\x1b[2Jtext of the server"
	listFile := catalogtest.SignList(t, newList(), listKey)
	timestampFile := signText(timestampText(t, listFile, map[string]any{"checksum": serverText}), timestampKey)
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{"status", func(w http.ResponseWriter, _ *http.Request) {
			connection, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = fmt.Fprintf(connection, "HTTP/1.1 500 %s\r\nConnection: close\r\n\r\n", serverText)
			_ = connection.Close()
		}, "500"},
		{"checksum", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(timestampFile) }, "SHA-256"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := newWebServer(t)
			server.publish(t, listFile)
			server.handleFunc(catalog.TimestampPath, tc.handler)

			_, err := server.newRepository(t).FetchList(t.Context(), 10, january(2))

			checkErrorNames(t, err, tc.want)
			if strings.Contains(fmt.Sprint(err), "text of the server") {
				t.Errorf("the error is %q, want no text of the server in it", err)
			}
		})
	}
}

func TestAnErrorHidesThePasswordOfTheAddress(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, host, want string
	}{
		{"without the file", newWebServer(t).Listener.Addr().String(), "the web server answered"},
		{"without a web server", "127.0.0.1:0", "dial tcp 127.0.0.1:0"},
		{"that is no address", "exa mple.com", "invalid URL escape"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repository := newWebServer(t).newRepository(t)
			repository.Address.User = url.UserPassword("maria", "password-of-maria")
			repository.Address.Host = tc.host

			_, err := repository.FetchList(t.Context(), 10, january(2))

			checkErrorNames(t, err, "https://maria:xxxxx@", "/packages/v1/timestamp.txt: "+tc.want)
			if strings.Contains(fmt.Sprint(err), "password-of-maria") {
				t.Errorf("the error is %q, want no password in it", err)
			}
		})
	}
}

func TestNoCookieIsSentOrKept(t *testing.T) {
	t.Parallel()

	server := newWebServer(t)
	listFile := catalogtest.SignList(t, newList(), listKey)
	server.publish(t, listFile)
	server.handleFunc(catalog.ListPath(20), func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "visitor", Value: "1"})
		_, _ = w.Write(listFile)
	})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	repository := server.newRepository(t)
	repository.Client.Jar = jar
	cookies := []*http.Cookie{{Name: "session", Value: "1"}}
	jar.SetCookies(repository.Address, cookies)

	if _, err := repository.FetchList(t.Context(), 10, january(2)); err != nil {
		t.Fatal(err)
	}

	for _, request := range server.receivedRequests() {
		if got := request.Cookies(); len(got) != 0 {
			t.Errorf("the request for %s has the cookies %v, want none", request.RequestURI, got)
		}
	}
	if got := jar.Cookies(repository.Address.JoinPath(catalog.ListPath(20))); !reflect.DeepEqual(got, cookies) {
		t.Errorf("the program has the cookies %v, want %v", got, cookies)
	}
	if repository.Client.Jar != jar {
		t.Error("FetchList() changed the client of its caller")
	}
}

func TestNoRedirectIsFollowed(t *testing.T) {
	t.Parallel()

	server := newWebServer(t)
	listFile := catalogtest.SignList(t, newList(), listKey)
	server.publish(t, listFile)
	server.serveFile("moved.txt", listFile)
	server.handleFunc(catalog.ListPath(20), func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/packages/moved.txt", http.StatusFound)
	})
	repository := server.newRepository(t)

	_, err := repository.FetchList(t.Context(), 10, january(2))

	checkErrorNames(t, err, "v1/lists/20.txt", "302")
	if count := len(server.receivedRequests()); count != 2 {
		t.Errorf("the web server was asked %d times, want 2", count)
	}
	if repository.Client.CheckRedirect != nil {
		t.Error("FetchList() changed the client of its caller")
	}
}

// openBodies counts the answers of a transport whose body nobody closed yet.
type openBodies struct {
	http.RoundTripper
	count atomic.Int64
}

// RoundTrip counts the body of an answer until it is closed.
func (b *openBodies) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := b.RoundTripper.RoundTrip(request)
	if err == nil {
		b.count.Add(1)
		response.Body = &countedBody{ReadCloser: response.Body, count: &b.count}
	}
	return response, err
}

// countedBody takes itself off count when it is closed.
type countedBody struct {
	io.ReadCloser
	count *atomic.Int64
}

// Close closes the body.
func (b *countedBody) Close() error {
	b.count.Add(-1)
	return b.ReadCloser.Close()
}

func TestTheBodyOfEveryAnswerIsClosed(t *testing.T) {
	t.Parallel()

	server := newWebServer(t)
	server.publish(t, catalogtest.SignList(t, newList(), listKey))
	bodies := &openBodies{RoundTripper: server.Client().Transport}
	repository := server.newRepository(t)
	repository.Client = &http.Client{Transport: bodies}

	_, err := repository.FetchList(t.Context(), 10, january(2))
	server.handleFunc(catalog.TimestampPath, http.NotFound)
	_, notFoundErr := repository.FetchList(t.Context(), 10, january(2))

	if err != nil || notFoundErr == nil {
		t.Errorf("FetchList() = %v, then %v, want nil, then an error", err, notFoundErr)
	}
	if count := bodies.count.Load(); count != 0 {
		t.Errorf("%d bodies are open, want none", count)
	}
}

func TestAnAnswerThatIsNoFileIsRejected(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{"not found", http.NotFound, "404"},
		{"broken off", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Content-Length", "9") }, "EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := newWebServer(t)
			server.publish(t, catalogtest.SignList(t, newList(), listKey))
			server.handleFunc(catalog.ListPath(20), tc.handler)

			_, err := server.newRepository(t).FetchList(t.Context(), 10, january(2))

			checkErrorNames(t, err, server.URL+"/packages/v1/lists/20.txt", tc.want)
		})
	}
}

func TestAStoppedFetchSaysSo(t *testing.T) {
	t.Parallel()

	server := newWebServer(t)
	server.publish(t, catalogtest.SignList(t, newList(), listKey))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := server.newRepository(t).FetchList(ctx, 10, january(2)); !errors.Is(err, context.Canceled) {
		t.Errorf("FetchList() = %v after a stop, want %v", err, context.Canceled)
	}
}

func TestAnAddressThatIsNoAddressIsRejected(t *testing.T) {
	t.Parallel()

	repository := newWebServer(t).newRepository(t)
	repository.Address = &url.URL{Scheme: "https", Host: "exa mple.com"}

	_, err := repository.FetchList(t.Context(), 10, january(2))

	checkErrorNames(t, err, "catalog: ", "https://exa%20mple.com/v1/timestamp.txt")
}

func TestASignedFileIsTheSignatureThenTheContent(t *testing.T) {
	t.Parallel()

	listFile, err := newSigner().SignList(catalog.List{Serial: 20, Expires: january(31)}, nil, january(2), listKey)
	if err != nil {
		t.Fatal(err)
	}
	timestampFile, err := newSigner().SignTimestamp(listFile, january(8), timestampKey)
	if err != nil {
		t.Fatal(err)
	}

	checksum := sha256.Sum256(listFile)
	wantList := `{"type":"list","format":1,"serial":20,"expires":"2027-01-31T00:00:00Z","stores":null,"plugins":null}`
	wantTimestamp := fmt.Sprintf(
		`{"type":"timestamp","format":1,"serial":20,"expires":"2027-01-08T00:00:00Z","size":%d,"checksum":"%x"}`,
		len(listFile), checksum)
	if want := signText(wantList, listKey); !bytes.Equal(listFile, want) {
		t.Errorf("SignList() = %s, want %s", listFile, want)
	}
	if want := signText(wantTimestamp, timestampKey); !bytes.Equal(timestampFile, want) {
		t.Errorf("SignTimestamp() = %s, want %s", timestampFile, want)
	}
}

func TestOnlyAListFileGetsATimestamp(t *testing.T) {
	t.Parallel()

	for name, listFile := range map[string][]byte{
		"empty":                    nil,
		"without a signature":      []byte(`{"type":"list","format":1,"serial":20}`),
		"signed by another key":    signText(`{"type":"list","format":1,"serial":20}`, timestampKey),
		"not JSON":                 signText("not JSON", listKey),
		"of another format":        signText(`{"type":"list","format":2,"serial":20}`, listKey),
		"that is a timestamp file": signText(timestampText(t, nil, nil), listKey),
	} {
		if file, err := newSigner().SignTimestamp(listFile, january(8), timestampKey); err == nil || file != nil {
			t.Errorf("SignTimestamp() of a list file %s = %q, %v, want an error", name, file, err)
		}
	}
}

func TestADateJSONCannotHoldIsRejected(t *testing.T) {
	t.Parallel()

	year10000 := time.Date(10000, time.January, 1, 0, 0, 0, 0, time.UTC)
	hourBefore := year10000.Add(-time.Hour)
	list := catalog.List{Serial: 20, Expires: year10000}
	checkErr := newSigner().CheckList(list, nil, hourBefore)
	listFile, listErr := newSigner().SignList(list, nil, hourBefore, listKey)
	timestampFile, timestampErr := newSigner().SignTimestamp(
		catalogtest.SignList(t, newList(), listKey), year10000, timestampKey)

	for name, err := range map[string]error{"CheckList": checkErr, "SignList": listErr, "SignTimestamp": timestampErr} {
		if err == nil || !strings.HasPrefix(err.Error(), "catalog: ") {
			t.Errorf("%s() = %v for the year 10000, want an error", name, err)
		}
	}
	if listFile != nil || timestampFile != nil {
		t.Error("a file was signed beside the error")
	}
}
