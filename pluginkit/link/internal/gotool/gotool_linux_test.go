// SPDX-License-Identifier: Apache-2.0

package gotool_test

import (
	"debug/buildinfo"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/link/internal/gotool"
)

// buildFlags are the flags a program is built with so that the tools can repeat its bytes.
var buildFlags = []string{"-trimpath", "-buildvcs=false", "-gcflags=all=-dwarf=false"}

// programFiles are the source files of a program with an embedded file and a package of its own.
var programFiles = map[string]string{
	"go.mod": "module example.com/greeter\n\ngo 1.26\n",
	"main.go": "package main\n\nimport (\n\t_ \"embed\"\n\t\"os\"\n\n\t\"example.com/greeter/words\"\n)\n\n" +
		"//go:embed name.txt\nvar name string\n\nvar build string\n\n" +
		"func main() { _, _ = os.Stdout.WriteString(build + words.Greeting(name)) }\n",
	"name.txt":       "Maria Perez",
	"words/words.go": "package words\n\nfunc Greeting(name string) string { return \"Hello, \" + name }\n",
}

// writeFiles writes each file of files under folder, by its slash path.
func writeFiles(t *testing.T, folder string, files map[string]string) {
	t.Helper()
	for path, text := range files {
		file := filepath.Join(folder, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// goOutput runs the go command in folder and returns what it prints, with no space at either end.
func goOutput(t *testing.T, folder string, args ...string) string {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = folder
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOFLAGS=")
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, exitErr.Stderr)
		}
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// archivesOf returns the archive of each package the program in folder imports, by import path.
func archivesOf(t *testing.T, folder string) map[string]string {
	t.Helper()
	args := slices.Concat([]string{"list", "-export", "-deps", "-f", "{{.ImportPath}}={{.Export}}"}, buildFlags,
		[]string{"."})
	archives := map[string]string{}
	for line := range strings.Lines(goOutput(t, folder, args...)) {
		importPath, archive, _ := strings.Cut(strings.TrimSpace(line), "=")
		if archive != "" && importPath != "example.com/greeter" {
			archives[importPath] = archive
		}
	}
	return archives
}

// newTools returns the tools of the Go that runs the tests, their lists written into a new folder.
func newTools(t *testing.T) gotool.Tools {
	t.Helper()
	return gotool.Tools{
		Folder:     goOutput(t, t.TempDir(), "env", "GOTOOLDIR"),
		WorkFolder: t.TempDir(),
		Settings:   []debug.BuildSetting{{Key: "GOARCH", Value: runtime.GOARCH}, {Key: "GOOS", Value: runtime.GOOS}},
		MaxProcs:   1,
	}
}

// writeFakeLinker writes a shell script that takes the place of the linker into folder.
func writeFakeLinker(t *testing.T, folder, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(folder, "link"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// mainPackage returns the main package of the program in folder.
func mainPackage(folder string) gotool.PackageSource {
	return gotool.PackageSource{
		ImportPath: "main", Folder: folder, FolderInArchive: "example.com/greeter", LanguageVersion: "go1.26",
		GoFiles: []string{"main.go"}, EmbedFilesByPattern: map[string][]string{"name.txt": {"name.txt"}},
	}
}

// wordsPackage returns the package words of one Go file in folder.
func wordsPackage(folder, file string) gotool.PackageSource {
	return gotool.PackageSource{
		ImportPath: "example.com/words", Folder: folder, FolderInArchive: "example.com/words", LanguageVersion: "go1.27",
		GoFiles: []string{file},
	}
}

func TestToolsRepeatTheBytesOfTheGoCommand(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, programFiles)
	builtFile := filepath.Join(t.TempDir(), "built")
	args := slices.Concat([]string{"build"}, buildFlags,
		[]string{"-ldflags=-s -w -buildid= -X main.build=1.4.0:", "-o", builtFile, "."})
	goOutput(t, folder, args...)
	buildInfo, err := buildinfo.ReadFile(builtFile)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(buildInfo.Settings, func(s debug.BuildSetting) bool { return s.Key == "DefaultGODEBUG" }) {
		t.Fatalf("the program holds no DefaultGODEBUG setting, which its older Go version should give: %v", buildInfo)
	}
	archives := archivesOf(t, folder)
	tools := newTools(t)
	tools.Settings = buildInfo.Settings
	mainArchive := filepath.Join(tools.WorkFolder, "main.a")

	if err := tools.Compile(t.Context(), mainPackage(folder), archives, mainArchive); err != nil {
		t.Fatal(err)
	}
	linkedFile := filepath.Join(t.TempDir(), "linked")
	source := gotool.ProgramSource{
		MainArchive: mainArchive, Archives: archives, BuildInfo: *buildInfo, Variables: []string{"main.build=1.4.0:"},
	}
	if err := tools.Link(t.Context(), source, linkedFile); err != nil {
		t.Fatal(err)
	}

	builtBytes, linkedBytes := fileContent(t, builtFile), fileContent(t, linkedFile)
	if builtBytes != linkedBytes {
		t.Fatalf("the linked program of %d bytes differs from the built one of %d bytes", len(linkedBytes), len(builtBytes))
	}
	out, err := exec.Command(linkedFile).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), "1.4.0:Hello, Maria Perez"; got != want {
		t.Errorf("the linked program printed %q, want %q", got, want)
	}
}

func TestCompileNamesTheFileAndTheLineOfAMistake(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, map[string]string{"words.go": "package words\n\nvar Greeting = missing\n"})
	tools := newTools(t)

	err := tools.Compile(t.Context(), wordsPackage(folder, "words.go"), nil, filepath.Join(tools.WorkFolder, "words.a"))

	var toolErr *gotool.Error
	if !errors.As(err, &toolErr) {
		t.Fatalf("Compile() = %v, want a *gotool.Error", err)
	}
	if toolErr.Tool != "compile" {
		t.Errorf("Tool = %q, want compile", toolErr.Tool)
	}
	if want := "words.go:3:16: undefined: missing\n"; toolErr.Output != want {
		t.Errorf("Output = %q, want %q", toolErr.Output, want)
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Errorf("Compile() = %v, want it to wrap the exit of the tool", err)
	}
}

func TestCompileTakesAFileNamedLikeAFlag(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, map[string]string{"-o.go": "package words\n\nconst Greeting = \"Hello\"\n"})
	tools := newTools(t)
	archive := filepath.Join(tools.WorkFolder, "words.a")

	if err := tools.Compile(t.Context(), wordsPackage(folder, "-o.go"), nil, archive); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archive); err != nil {
		t.Error(err)
	}
}

func TestCompileRejectsAFolderWhoseNameWouldStayInTheProgram(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "one;two")
	writeFiles(t, folder, map[string]string{"words.go": "package words\n"})
	tools := newTools(t)

	err := tools.Compile(t.Context(), wordsPackage(folder, "words.go"), nil, filepath.Join(tools.WorkFolder, "words.a"))

	want := "the folder " + folder + " out of a program, for it holds a semicolon"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Compile() = %v, want an error with %q", err, want)
	}
}

func TestLinkSaysWhatTheLinkerPrinted(t *testing.T) {
	tools := newTools(t)
	source := gotool.ProgramSource{MainArchive: filepath.Join(tools.WorkFolder, "missing.a")}

	err := tools.Link(t.Context(), source, filepath.Join(t.TempDir(), "linked"))

	var toolErr *gotool.Error
	if !errors.As(err, &toolErr) {
		t.Fatalf("Link() = %v, want a *gotool.Error", err)
	}
	if toolErr.Tool != "link" || !strings.Contains(toolErr.Output, "missing.a") {
		t.Errorf("Link() = %+v, want an error of the link tool that names missing.a", toolErr)
	}
	if text := err.Error(); !strings.Contains(text, "link") || !strings.Contains(text, "missing.a") {
		t.Errorf("the error reads %q, want it to name the tool and what it printed", text)
	}
}

func TestToolsGetNoSettingOfTheMachine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GOFLAGS", "-race")
	folder := t.TempDir()
	settings := []debug.BuildSetting{{Key: "-tags", Value: "embedweb"}, {Key: "GOAMD64", Value: "v2"}}
	tools := gotool.Tools{Folder: folder, WorkFolder: t.TempDir(), Settings: settings, MaxProcs: 3}
	writeFakeLinker(t, folder, "/usr/bin/env >&2\nexit 1\n")

	err := tools.Link(t.Context(), gotool.ProgramSource{}, filepath.Join(t.TempDir(), "linked"))

	var toolErr *gotool.Error
	if !errors.As(err, &toolErr) {
		t.Fatalf("Link() = %v, want a *gotool.Error", err)
	}
	shellVariables := []string{"PWD", "_", "SHLVL"}
	env := []string{}
	for line := range strings.Lines(toolErr.Output) {
		name, _, _ := strings.Cut(strings.TrimSpace(line), "=")
		if !slices.Contains(shellVariables, name) {
			env = append(env, strings.TrimSpace(line))
		}
	}
	slices.Sort(env)
	if want := []string{"GOAMD64=v2", "GOMAXPROCS=3"}; !slices.Equal(env, want) {
		t.Errorf("the tool ran with %q, want %q", env, want)
	}
}

func TestToolsNeedTheirWorkFolder(t *testing.T) {
	tools := newTools(t)
	tools.WorkFolder = filepath.Join(tools.WorkFolder, "missing")

	if err := tools.Compile(t.Context(), gotool.PackageSource{}, nil, "words.a"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Compile() = %v, want %v", err, os.ErrNotExist)
	}
	if err := tools.Link(t.Context(), gotool.ProgramSource{}, "linked"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Link() = %v, want %v", err, os.ErrNotExist)
	}
}

// fileContent returns the content of file.
func fileContent(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
