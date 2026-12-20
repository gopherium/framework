// SPDX-License-Identifier: Apache-2.0

// Package testkit runs programs built on gonsole from tests, in process and as built binaries.
package testkit

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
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

// FreeAddr returns a loopback address whose port nothing listens on.
// To start a server, bind port 0 and use WaitForListening instead. Another program may take this port.
func FreeAddr(t testing.TB) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("testkit: reserve a port: %v", err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	return address
}

// WaitForListening returns the address the server logs on stderr when it starts listening.
// It accepts text and JSON logs and keeps draining stderr after returning.
func WaitForListening(t testing.TB, stderr io.Reader) string {
	t.Helper()
	lines := bufio.NewScanner(stderr)
	for lines.Scan() {
		if address := listeningAddress(lines.Bytes()); address != "" {
			go func() { _, _ = io.Copy(io.Discard, stderr) }()
			return address
		}
	}
	t.Fatal("server never reported listening")
	return ""
}

type logRecord struct {
	Msg  string `json:"msg"`
	Addr string `json:"addr"`
}

// listeningAddress reads the addr field of a listening record written by slog.
func listeningAddress(line []byte) string {
	var record logRecord
	if len(line) > 0 && line[0] == '{' {
		if json.Unmarshal(line, &record) != nil {
			return ""
		}
	} else {
		record = textRecord(line)
	}
	if record.Msg != "listening" {
		return ""
	}
	return record.Addr
}

func textRecord(line []byte) logRecord {
	var record logRecord
	// Serve appends the bound address after any fields set by Logger.With.
	for fields := string(line); fields != ""; {
		key, tail := textToken(fields, '=')
		value, rest := textToken(tail, ' ')
		switch key {
		case "msg":
			record.Msg = value
		case "addr":
			record.Addr = value
		}
		fields = rest
	}
	return record
}

// Both keys and values in slog text can contain their separator when quoted.
func textToken(text string, separator byte) (value, rest string) {
	if !strings.HasPrefix(text, `"`) {
		value, rest, _ = strings.Cut(text, string(separator))
		return value, rest
	}
	quoted, err := strconv.QuotedPrefix(text)
	if err != nil {
		return "", ""
	}
	rest = text[len(quoted):]
	if len(rest) > 0 && rest[0] != separator {
		return "", ""
	}
	value, _ = strconv.Unquote(quoted)
	return value, strings.TrimPrefix(rest, string(separator))
}
