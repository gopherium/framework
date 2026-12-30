// SPDX-License-Identifier: Apache-2.0

package testkit_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gopherium/framework/gonsole"
	"github.com/gopherium/framework/gonsole/internal/exampleapp"
	"github.com/gopherium/framework/gonsole/testkit"
)

// databaseAddress is the database address the example program reads in these tests.
const databaseAddress = "postgres://localhost/myapp"

// halt is the value a stopper panics with to stop the helper it runs.
type halt struct{}

// stopper is a test that records why a helper skipped or failed it, and stops the helper.
type stopper struct {
	testing.TB
	skipped string
	failed  string
}

// Skip records why the helper skipped the test and stops it.
func (s *stopper) Skip(args ...any) {
	s.skipped = fmt.Sprint(args...)
	panic(halt{})
}

// Skipf records why the helper skipped the test and stops it.
func (s *stopper) Skipf(format string, args ...any) {
	s.skipped = fmt.Sprintf(format, args...)
	panic(halt{})
}

// SkipNow stops the helper without a reason.
func (s *stopper) SkipNow() {
	panic(halt{})
}

// Fatal records why the helper failed the test and stops it.
func (s *stopper) Fatal(args ...any) {
	s.failed = fmt.Sprint(args...)
	panic(halt{})
}

// Fatalf records why the helper failed the test and stops it.
func (s *stopper) Fatalf(format string, args ...any) {
	s.failed = fmt.Sprintf(format, args...)
	panic(halt{})
}

// stopped runs helper and reports whether a stopper stopped it.
func stopped(helper func()) (halted bool) {
	defer func() { _, halted = recover().(halt) }()
	helper()
	return false
}

func TestRunAnswersTheExitCodeAndTheOutput(t *testing.T) {
	t.Parallel()

	const dryRun = "myapp: dry run, nothing changed, pass -yes to apply\n"
	cases := []struct {
		name  string
		stdin string
		args  []string
		want  testkit.Result
	}{
		{"a write that reads its input", "sales by region\n", []string{"report:create", "-yes", "Q3"},
			testkit.Result{Code: gonsole.ExitDone, Stdout: "created Q3: sales by region\n"}},
		{"a dry run", "sales by region\n", []string{"report:create", "Q3"},
			testkit.Result{Code: gonsole.ExitDone, Stdout: "would create Q3: sales by region\n", Stderr: dryRun}},
		{"a command that fails", "", []string{"report:revoke", "monthly"},
			testkit.Result{Code: gonsole.ExitFailed, Stderr: "myapp: report \"monthly\" does not exist\n"}},
		{"a command that reads a setting", "", []string{"demo:sync"},
			testkit.Result{Code: gonsole.ExitDone, Stdout: "would sync the demo\n", Stderr: dryRun}},
		{"a misused line", "", []string{"reprot"}, testkit.Result{Code: gonsole.ExitMisused,
			Stderr: "myapp: unknown command \"reprot\", run \"myapp list\" to see every command\n"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			p := exampleapp.Program(testkit.Getenv(map[string]string{"MYAPP_DATABASE_URL": databaseAddress}))

			got := testkit.Run(t, p, tc.stdin, tc.args...)

			if got != tc.want {
				t.Errorf("Run() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRunRunsUnderTheContextOfTheTest(t *testing.T) {
	t.Parallel()

	var done <-chan struct{}
	p := gonsole.Program{Name: "myapp", Commands: []gonsole.Command{{
		Name: "status", Summary: "print the status",
		Run: func(ctx context.Context, _ gonsole.Call) error {
			done = ctx.Done()
			return nil
		},
	}}}

	testkit.Run(t, p, "", "status")

	if done == nil {
		t.Error("the command ran under a context that never ends, want the test's context")
	}
}

func TestGetenvReadsOnlyTheValuesItHolds(t *testing.T) {
	t.Setenv("MYAPP_OWNER", "maria.perez@example.com")

	getenv := testkit.Getenv(map[string]string{"MYAPP_DATABASE_URL": databaseAddress})

	if got := getenv("MYAPP_DATABASE_URL"); got != databaseAddress {
		t.Errorf("getenv(MYAPP_DATABASE_URL) = %q, want %q", got, databaseAddress)
	}
	if got := getenv("MYAPP_OWNER"); got != "" {
		t.Errorf("getenv(MYAPP_OWNER) = %q, want empty, never the process environment", got)
	}
}

func TestCoverBinaryAnswersTheBinaryAndItsEnvironment(t *testing.T) {
	bindir, coverdir := t.TempDir(), t.TempDir()
	t.Setenv("MYAPP_COVER_BINDIR", bindir)
	t.Setenv("MYAPP_COVER_GOCOVERDIR", coverdir)
	t.Setenv("MYAPP_DATABASE_URL", databaseAddress)
	t.Setenv("GOCOVERDIR", filepath.Join(bindir, "elsewhere"))
	t.Setenv("KEPT", "yes")
	t.Setenv("KEPT_MYAPP_", "yes")
	s := &stopper{TB: t}
	var binary string
	var env []string

	if stopped(func() { binary, env = testkit.CoverBinary(s, "MYAPP_", "myapp") }) {
		t.Fatalf("CoverBinary skipped with %q, want the binary", s.skipped)
	}

	if want := filepath.Join(bindir, "myapp"); binary != want {
		t.Errorf("binary = %q, want %q", binary, want)
	}
	for _, kept := range []string{"KEPT=yes", "KEPT_MYAPP_=yes"} {
		if !slices.Contains(env, kept) {
			t.Errorf("env holds no %s, want every variable whose name does not start with the prefix", kept)
		}
	}
	covers := slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		return !strings.HasPrefix(entry, "MYAPP_") && !strings.HasPrefix(entry, "GOCOVERDIR=")
	})
	if want := []string{"GOCOVERDIR=" + coverdir}; !slices.Equal(covers, want) {
		t.Errorf("prefixed and cover entries = %q, want only %q", covers, want)
	}
	if env[len(env)-1] != "GOCOVERDIR="+coverdir {
		t.Errorf("last entry = %q, want the cover folder", env[len(env)-1])
	}
}

func TestCoverBinarySkipsOutsideACoverRun(t *testing.T) {
	cases := []struct {
		name     string
		bindir   string
		coverdir string
	}{
		{"no binary folder", "", "/cover"},
		{"no cover folder", "/bin", ""},
		{"neither folder", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MYAPP_COVER_BINDIR", tc.bindir)
			t.Setenv("MYAPP_COVER_GOCOVERDIR", tc.coverdir)
			s := &stopper{TB: t}

			halted := stopped(func() { testkit.CoverBinary(s, "MYAPP_", "myapp") })

			if want := "skipping binary test: run via make cover"; !halted || s.skipped != want {
				t.Errorf("CoverBinary stopped %t, skipped %q, want a skip %q", halted, s.skipped, want)
			}
		})
	}
}

func TestFreeAddrAnswersALoopbackAddressNothingListensOn(t *testing.T) {
	t.Parallel()

	address := testkit.FreeAddr(t)

	host, _, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("FreeAddr() = %q, want a 127.0.0.1 address", address)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("listening on %s: %v, want a free port", address, err)
	}
	defer func() { _ = listener.Close() }()
	if listener.Addr().String() != address {
		t.Errorf("listening on %s bound %s, want the very address", address, listener.Addr())
	}
}

func TestWaitForListeningReturnsOnceTheServerListensAndDrainsTheRest(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		log     string
		address string
	}{
		{"a text log", "level=INFO msg=starting\nlevel=INFO msg=listening addr=127.0.0.1:8080\n", "127.0.0.1:8080"},
		{"a JSON log", `{"level":"INFO","msg":"starting"}` + "\n" +
			`{"level":"INFO","msg":"listening","addr":"[::1]:8080"}` + "\n", "[::1]:8080"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			read, write := io.Pipe()
			defer func() { _ = write.Close() }()
			go func() { _, _ = io.WriteString(write, tc.log) }()

			if address := testkit.WaitForListening(t, read); address != tc.address {
				t.Errorf("WaitForListening() = %q, want %q", address, tc.address)
			}

			written := make(chan error, 1)
			go func() {
				_, err := io.WriteString(write, "level=INFO msg=\"shutting down\"\n")
				written <- err
			}()
			select {
			case err := <-written:
				if err != nil {
					t.Errorf("writing a later line: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("a later line blocked, want the rest of stderr drained")
			}
		})
	}
}

func TestWaitForListeningSkipsEveryOtherLine(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		line string
	}{
		{"an empty line", ""},
		{"no record", "starting"},
		{"another message in text", `level=INFO msg="not listening" addr=:0`},
		{"another message in JSON", `{"level":"INFO","msg":"not listening","addr":":0"}`},
		{"a second message in text", `level=INFO msg="my \"app\"" msg=listening addr=:0`},
		{"a second message in JSON", `{"level":"INFO","msg":"my \"app\"","msg":"listening","addr":":0"}`},
		{"a quoted record in text", `level=INFO msg=starting note="got msg=listening addr=:0"`},
		{"a quoted record in JSON", `{"level":"INFO","msg":"starting","note":"{\"msg\":\"listening\",\"addr\":\":0\"}"}`},
		{"no address in text", "level=INFO msg=listening"},
		{"no address in JSON", `{"level":"INFO","msg":"listening"}`},
		{"half a record in text", `level=INFO msg=listening addr="/tmp/my`},
		{"half a record in JSON", `{"level":"INFO","msg":"listening","addr":":0"`},
		{"another key that ends in addr", "level=INFO msg=listening metrics_addr=:0"},
		{"an empty address in text", `level=INFO msg=listening addr=""`},
		{"an empty address in JSON", `{"level":"INFO","msg":"listening","addr":""}`},
		{"no address before another attribute", "level=INFO msg=listening addr= pid=1"},
		{"text after a quoted address", `level=INFO msg=listening addr=":0"extra`},
		{"a message that names a level", "INFO not  ready INFO listening addr=:0"},
		{"a debug record with another message", "DEBUG-2 retrying msg=listening addr=:0"},
		{"a warning with another message", "WARN retrying msg=listening addr=:0"},
		{"an error with another message", "ERROR+4 retrying msg=listening addr=:0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stderr := strings.NewReader(tc.line + "\nlevel=INFO msg=listening addr=127.0.0.1:8080\n")

			if address := testkit.WaitForListening(t, stderr); address != "127.0.0.1:8080" {
				t.Errorf("WaitForListening() = %q, want the address of the next line", address)
			}
		})
	}
}

func TestWaitForListeningWithLoggerAttributes(t *testing.T) {
	t.Parallel()

	handlers := map[string]func(io.Writer) slog.Handler{
		"text": func(w io.Writer) slog.Handler { return slog.NewTextHandler(w, nil) },
		"JSON": func(w io.Writer) slog.Handler { return slog.NewJSONHandler(w, nil) },
		"text with a source": func(w io.Writer) slog.Handler {
			return slog.NewTextHandler(w, &slog.HandlerOptions{AddSource: true,
				ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
					if source, ok := attr.Value.Any().(*slog.Source); ok {
						source.File = "/my INFO app/serve.go"
					}
					return attr
				}})
		},
	}
	cases := []struct {
		name           string
		withAttributes func(*slog.Logger) *slog.Logger
	}{
		{"another message and other addresses", func(l *slog.Logger) *slog.Logger {
			return l.With("msg", "context", "addr", 0, "addr", ":0")
		}},
		{"quoted keys and values", func(l *slog.Logger) *slog.Logger {
			return l.With("build=tag", "release one", "owner", "", "note", "msg=listening addr=:0 pid=1")
		}},
		{"a list of addresses", func(l *slog.Logger) *slog.Logger {
			return l.With("peers", []map[string]string{{"addr": ":0"}})
		}},
		{"groups", func(l *slog.Logger) *slog.Logger { return l.WithGroup("server").WithGroup("http") }},
		{"a quoted group", func(l *slog.Logger) *slog.Logger { return l.WithGroup(`my "http" server`) }},
	}
	for format, newHandler := range handlers {
		for _, tc := range cases {
			t.Run(tc.name+" in "+format, func(t *testing.T) {
				t.Parallel()

				for _, want := range []string{"127.0.0.1:8080", "[::1]:8080", `/tmp/my "app".sock`} {
					var log, longerLog strings.Builder
					tc.withAttributes(slog.New(newHandler(&log))).Info("listening", "addr", want)
					tc.withAttributes(slog.New(newHandler(&longerLog))).
						Info("listening", "addr", want, "peer addr", ":0", "peer-addr", ":0", "note", "old] addr=:0 pid=1",
							"tags", []string{"a", "b"}, "peers", []map[string]string{{"addr": ":0", "name": "a"}})

					for _, stderr := range []string{log.String(), longerLog.String()} {
						if address := testkit.WaitForListening(t, strings.NewReader(stderr)); address != want {
							t.Errorf("WaitForListening() = %q, want %q from %s", address, want, stderr)
						}
					}
				}
			})
		}
	}
}

func TestWaitForListeningReturnsThePortTheServerBound(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := exampleapp.Program(testkit.Getenv(map[string]string{
		"MYAPP_ADDR": "127.0.0.1:0", "MYAPP_DATABASE_URL": databaseAddress,
	}))
	read, write := io.Pipe()
	exitCode := make(chan int, 1)
	go func() {
		defer func() { _ = write.Close() }()
		exitCode <- p.Run(ctx, []string{"serve"}, strings.NewReader(""), io.Discard, write)
	}()

	address := testkit.WaitForListening(t, read)

	response, err := http.Get("http://" + address + "/")
	if err != nil {
		t.Fatalf("GET %s: %v, want the server that logged the address", address, err)
	}
	defer func() { _ = response.Body.Close() }()
	if body, err := io.ReadAll(response.Body); err != nil || string(body) != "quarterly\nyearly\n" {
		t.Errorf("GET %s = %q, %v, want the reports of the example program", address, body, err)
	}
	cancel()
	if code := <-exitCode; code != gonsole.ExitDone {
		t.Errorf("exit code = %d, want %d", code, gonsole.ExitDone)
	}
}

// bindFailure is the stderr line of a program whose server could not take its address.
const bindFailure = "myapp: http server: listen tcp 127.0.0.1:8080: bind: address already in use\n"

func TestWaitForListeningFailsWhenTheServerNeverListens(t *testing.T) {
	t.Parallel()

	s := &stopper{TB: t}

	halted := stopped(func() {
		testkit.WaitForListening(s, strings.NewReader(bindFailure))
	})

	if want := "server never reported listening"; !halted || s.failed != want {
		t.Errorf("WaitForListening stopped %t, failed %q, want a failure %q", halted, s.failed, want)
	}
}

func TestWaitForListeningReadsTheLogOfTheDefaultLogger(t *testing.T) {
	t.Parallel()

	for _, line := range []string{
		"INFO listening addr=127.0.0.1:8080",
		"myapp:INFO listening addr=127.0.0.1:8080",
		"2026/12/29 12:00:00 INFO listening service=myapp addr=127.0.0.1:8080",
		"2026/12/29 12:00:00 INFO listening  service=myapp  addr=127.0.0.1:8080",
	} {
		stderr := strings.NewReader("INFO starting up msg=listening addr=:0\n" +
			"INFO listening for metrics addr=:0\n" + line + "\n")

		if address := testkit.WaitForListening(t, stderr); address != "127.0.0.1:8080" {
			t.Errorf("WaitForListening() = %q, want 127.0.0.1:8080 from %s", address, line)
		}
	}
}
