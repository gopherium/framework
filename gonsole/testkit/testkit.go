// SPDX-License-Identifier: Apache-2.0

// Package testkit runs programs built on gonsole from tests, in process and as built binaries.
package testkit

import (
	"bufio"
	"bytes"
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
	messageSeen bool
	listening   bool
	address     string
}

// listeningAddress reads the addr field of a listening record written by slog.
func listeningAddress(line []byte) string {
	var record logRecord
	if len(line) > 0 && line[0] == '{' {
		if !json.Valid(line) {
			return ""
		}
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.UseNumber()
		_, _ = dec.Token() // opening brace of a validated object
		record.readJSON(dec, true)
	} else {
		record.readText(line)
	}
	if !record.listening {
		return ""
	}
	return record.address
}

// The built-in message precedes Logger.With fields. Serve appends the bound
// address after them, possibly inside a group.
func (r *logRecord) field(key string, value any) {
	switch {
	case key == "msg" && !r.messageSeen:
		r.messageSeen = true
		r.listening = value == "listening"
	case key == "addr" || strings.HasSuffix(key, ".addr"):
		r.address, _ = value.(string)
	}
}

// Decode fields in order. A map would lose duplicate keys and their order.
func (r *logRecord) readJSON(dec *json.Decoder, top bool) {
	for dec.More() {
		key, _ := dec.Token()
		value, _ := dec.Token()
		switch {
		case value == json.Delim('{'):
			r.readJSON(dec, false)
		case value == json.Delim('['):
			// Arrays are attribute data, never slog groups.
			for dec.More() {
				var ignored json.RawMessage
				_ = dec.Decode(&ignored)
			}
			_, _ = dec.Token()
		case key == "addr" || (top && key == "msg"):
			r.field(key.(string), value)
		}
	}
	_, _ = dec.Token() // closing brace
}

func (r *logRecord) readText(line []byte) {
	for fields := string(line); fields != ""; {
		key, tail := textToken(fields, '=')
		value, rest := textToken(tail, ' ')
		r.field(key, value)
		fields = rest
	}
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
