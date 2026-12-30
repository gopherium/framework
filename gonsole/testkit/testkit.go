// SPDX-License-Identifier: Apache-2.0

// Package testkit runs programs built on gonsole from tests, in process and as built binaries.
package testkit

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gopherium/framework/gonsole"
)

// Result is what one in process run answers.
type Result struct {
	// Code is the exit code the run returned.
	Code int
	// Stdout is everything the run wrote to standard output.
	Stdout string
	// Stderr is everything the run wrote to standard error.
	Stderr string
}

// Run runs p with args in process, feeding stdin, and answers its exit code and output.
func Run(t testing.TB, p gonsole.Program, stdin string, args ...string) Result {
	t.Helper()
	var stdout, stderr strings.Builder
	code := p.Run(t.Context(), args, strings.NewReader(stdin), &stdout, &stderr)
	return Result{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}
}

// Getenv returns a getenv that reads only values.
func Getenv(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}

// CoverBinary returns the cover built binary called name and its environment, skipping outside a cover run.
func CoverBinary(t testing.TB, prefix, name string) (string, []string) {
	t.Helper()
	bindir, coverdir := os.Getenv(prefix+"COVER_BINDIR"), os.Getenv(prefix+"COVER_GOCOVERDIR")
	if bindir == "" || coverdir == "" {
		t.Skip("skipping binary test: run via make cover")
	}
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		return strings.HasPrefix(entry, prefix) || strings.HasPrefix(entry, "GOCOVERDIR=")
	})
	return filepath.Join(bindir, name), append(env, "GOCOVERDIR="+coverdir)
}

// FreeAddr returns a loopback address nothing listens on. Linux keeps it until t ends for servers with SO_REUSEADDR.
func FreeAddr(t testing.TB) string {
	t.Helper()
	address, err := loopbackAddress(t)
	if err != nil {
		t.Fatalf("testkit: reserve a port: %v", err)
	}
	return address
}

// WaitForListening returns the address Serve logs on stderr once it listens, and drains the rest of stderr.
func WaitForListening(t testing.TB, stderr io.Reader) string {
	t.Helper()
	lines := bufio.NewScanner(stderr)
	for lines.Scan() {
		if address := listeningAddress(lines.Text()); address != "" {
			go func() { _, _ = io.Copy(io.Discard, stderr) }()
			return address
		}
	}
	t.Fatal("server never reported listening")
	return ""
}

// quotedText matches a quoted string as slog's handlers write it.
const quotedText = `"(?:[^"\\]|\\.)*"`

// textAttribute matches an attribute as slog's text and default handlers write it.
const textAttribute = `(?:` + quotedText + `|[^ ="]+)=(?:` + quotedText + `|[^ "]+)`

// textAttributes matches any number of attributes, each after a space.
const textAttributes = `(?: +` + textAttribute + `)*`

// textRecordPattern matches a line of slog's text or default handler, capturing its message and the address it names.
var textRecordPattern = regexp.MustCompile(
	`(?:(?:` + textAttribute + ` )*?msg=|(?:DEBUG|INFO|WARN|ERROR)[-+\d]* )(.*?)` + textAttributes +
		` +(?:(?:[^ ="]+\.)?addr|"(?:[^"\\]|\\.)*\.addr")=(` + quotedText + `|[^ "]+)` + textAttributes + `$`)

// jsonRecordPattern matches a line of slog's JSON handler, capturing its message and the address it names.
var jsonRecordPattern = regexp.MustCompile(
	`"msg":"(.*?)",.*"addr":(` + quotedText + `)(?:,(?:[^]["]|` + quotedText + `)*(?:\[.*)?)?\}+$`)

// listeningAddress returns the address line names, empty unless its message is listening.
func listeningAddress(line string) string {
	pattern := textRecordPattern
	if strings.HasPrefix(line, "{") {
		pattern = jsonRecordPattern
	}
	record := pattern.FindStringSubmatch(line)
	if record == nil || record[1] != "listening" {
		return ""
	}
	if unquotedAddress, err := strconv.Unquote(record[2]); err == nil {
		return unquotedAddress
	}
	return record[2]
}
