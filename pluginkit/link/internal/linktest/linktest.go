// SPDX-License-Identifier: Apache-2.0

// Package linktest serves the small modules in testdata to the go command, for the tests that compile and link them.
package linktest

import (
	"archive/zip"
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// testdata holds each module as one text file, whose name ends with the version of the module.
//
//go:embed testdata
var testdata embed.FS

// runFolder holds the files the tests of this process share while Run runs.
var runFolder string

// Run runs tests with the go command of this process pointed at the modules in testdata and returns their exit code.
func Run(tests func() int) int {
	folder, err := os.MkdirTemp("", "linktest-")
	if err == nil {
		defer func(previousRunFolder string) {
			removeFolder(folder)
			runFolder = previousRunFolder
		}(runFolder)
		runFolder = folder
		err = serveModules()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return tests()
}

// proxyFolder returns where the go command finds the modules.
func proxyFolder() string { return filepath.Join(runFolder, "proxy") }

// serveModules writes the modules in testdata and has the go command of this process find those and no others.
func serveModules() error {
	err := errors.Join(
		os.Setenv("GOENV", "off"),
		os.Setenv("GOPROXY", "file://"+proxyFolder()),
		os.Setenv("GONOPROXY", "none"),
		os.Setenv("GOSUMDB", "off"),
		os.Setenv("GOMODCACHE", filepath.Join(runFolder, "modcache")),
	)
	names, _ := fs.Glob(testdata, "testdata/*.txt")
	for _, name := range names {
		name = strings.TrimSuffix(filepath.Base(name), ".txt")
		files := moduleFiles(name)
		path, _, _ := strings.Cut(strings.TrimPrefix(files["go.mod"], "module "), "\n")
		err = errors.Join(err, AddModule(path, name[strings.LastIndex(name, "_")+1:], files))
	}
	return err
}

// removeFolder removes folder with the read-only folders the go command keeps modules in.
func removeFolder(folder string) {
	_ = filepath.WalkDir(folder, func(path string, entry fs.DirEntry, _ error) error {
		if entry.IsDir() {
			return os.Chmod(path, 0o755)
		}
		return nil
	})
	_ = os.RemoveAll(folder)
}

// AddModule serves version of the module path with files, go.mod among them, to the go command while Run runs.
func AddModule(path, version string, files map[string]string) error {
	folder := filepath.Join(proxyFolder(), filepath.FromSlash(path), "@v")
	servedVersions, _ := os.ReadFile(filepath.Join(folder, "list"))
	return writeFiles(folder, map[string]string{
		"list":            string(servedVersions) + version + "\n",
		version + ".info": `{"Version": "` + version + `"}`,
		version + ".mod":  files["go.mod"],
		version + ".zip":  zipOf(files, path+"@"+version+"/"),
	})
}

// zipOf returns a zip file of files, with prefix in front of each path.
func zipOf(files map[string]string, prefix string) string {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, path := range slices.Sorted(maps.Keys(files)) {
		file, _ := zw.Create(prefix + path)
		_, _ = io.WriteString(file, files[path])
	}
	_ = zw.Close()
	return buf.String()
}

// moduleFiles returns the files of the module in the text file called name, by slash path.
func moduleFiles(name string) map[string]string {
	text, _ := testdata.ReadFile("testdata/" + name + ".txt")
	files, path := map[string]string{}, ""
	for line := range strings.Lines(string(text)) {
		if marker, isMarker := strings.CutPrefix(line, "-- "); isMarker {
			path = strings.TrimSuffix(marker, " --\n")
			continue
		}
		files[path] += line
	}
	delete(files, "")
	return files
}

// writeFiles writes files into folder by slash path.
func writeFiles(folder string, files map[string]string) error {
	var err error
	for path, text := range files {
		file := filepath.Join(folder, filepath.FromSlash(path))
		err = errors.Join(err, os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(text), 0o644))
	}
	return err
}
