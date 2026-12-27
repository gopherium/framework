// SPDX-License-Identifier: Apache-2.0

// Package gotool runs Go's compiler and linker with the flags the go command gives them.
package gotool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
)

// The marks Go looks for around the build info inside a program.
const (
	buildInfoStart = "\x30\x77\xaf\x0c\x92\x74\x08\x02\x41\xe1\xc1\x07\xe6\xd6\x18\xe6"
	buildInfoEnd   = "\xf9\x32\x43\x31\x86\x18\x20\x72\x00\x82\x42\x10\x41\x16\xd8\xf2"
)

// Error is a tool that did not start, rejected its input or was ended, with all it printed.
type Error struct {
	// Tool is compile or link.
	Tool   string
	Output string
	// Err is how the tool ended.
	Err error
}

// Error returns the tool, how it ended and what it printed.
func (e *Error) Error() string {
	return strings.TrimSpace(fmt.Sprintf("the %s tool of Go failed: %v\n%s", e.Tool, e.Err, e.Output))
}

// Unwrap returns how the tool ended.
func (e *Error) Unwrap() error {
	return e.Err
}

// Tools is the compiler and the linker in one folder, and how they run.
type Tools struct {
	// Folder holds the files compile and link.
	Folder string
	// WorkFolder takes the lists the tools read.
	WorkFolder string
	// Settings are the build settings of the program the packages belong to, such as GOARCH.
	Settings []debug.BuildSetting
	// MaxProcs is how many processors a tool uses at once.
	MaxProcs int
}

// PackageSource is the source of one package.
type PackageSource struct {
	// ImportPath is main for the main package of a program.
	ImportPath string
	// Folder is the absolute path of the package's files.
	Folder string
	// FolderInArchive takes the place of Folder in every path the archive keeps.
	FolderInArchive string
	// LanguageVersion is the Go version of the package's module, such as go1.27.
	LanguageVersion string
	GoFiles         []string
	// EmbedFilesByPattern are the files each embed pattern of the package matches.
	EmbedFilesByPattern map[string][]string
}

// Compile compiles source into the file archive, reading its imports from archives, a file for each import path.
func (t Tools) Compile(ctx context.Context, source PackageSource, archives map[string]string, archive string) error {
	if strings.Contains(source.Folder, ";") {
		return fmt.Errorf("the compiler cannot leave the folder %s out of a program, for it holds a semicolon", source.Folder)
	}
	importcfg, embedcfg := filepath.Join(t.WorkFolder, "importcfg"), filepath.Join(t.WorkFolder, "embedcfg")
	err := errors.Join(
		os.WriteFile(importcfg, []byte(importLines(archives)), 0o644),
		os.WriteFile(embedcfg, embedJSON(source), 0o644),
	)
	if err != nil {
		return err
	}
	args := []string{
		"-o", archive, "-trimpath", source.Folder + "=>" + source.FolderInArchive, "-p", source.ImportPath,
		"-lang=" + source.LanguageVersion, "-complete", "-dwarf=false", "-nolocalimports",
		"-importcfg", importcfg, "-embedcfg", embedcfg, "-pack",
	}
	for _, name := range source.GoFiles {
		args = append(args, filepath.Join(source.Folder, name))
	}
	return t.run(ctx, "compile", source.Folder, args)
}

// ProgramSource is what one program is linked from.
type ProgramSource struct {
	MainArchive string
	// Archives are the files of every package but main, by import path.
	Archives map[string]string
	// BuildInfo holds the modules and the settings the program answers when asked for them.
	BuildInfo debug.BuildInfo
	// Variables are string variables of the program and their values, each as name=value.
	Variables []string
}

// Link links source into the file programFile.
func (t Tools) Link(ctx context.Context, source ProgramSource, programFile string) error {
	importcfg := filepath.Join(t.WorkFolder, "importcfg.link")
	source.BuildInfo.GoVersion = ""
	lines := importLines(source.Archives) +
		fmt.Sprintf("modinfo %q\n", buildInfoStart+source.BuildInfo.String()+buildInfoEnd)
	if err := os.WriteFile(importcfg, []byte(lines), 0o644); err != nil {
		return err
	}
	args := []string{"-o", programFile, "-importcfg", importcfg}
	for _, setting := range t.Settings {
		if setting.Key == "DefaultGODEBUG" {
			args = append(args, "-X=runtime.godebugDefault="+setting.Value)
		}
	}
	args = append(args, "-buildmode=exe", "-s", "-w", "-buildid=")
	for _, variable := range source.Variables {
		args = append(args, "-X", variable)
	}
	return t.run(ctx, "link", t.WorkFolder, append(args, source.MainArchive))
}

// env returns all the tools see of the machine: GOMAXPROCS and the GO settings of the program.
func (t Tools) env() []string {
	env := []string{"GOMAXPROCS=" + strconv.Itoa(t.MaxProcs)}
	for _, setting := range t.Settings {
		if strings.HasPrefix(setting.Key, "GO") {
			env = append(env, setting.Key+"="+setting.Value)
		}
	}
	return env
}

// run runs tool with args and returns why ctx stopped it or how it failed, with folderInOutput cut out of its output.
func (t Tools) run(ctx context.Context, tool, folderInOutput string, args []string) error {
	cmd := exec.CommandContext(ctx, filepath.Join(t.Folder, tool), args...)
	cmd.Env = t.env()
	UseOwnSession(cmd)
	out, err := cmd.CombinedOutput()
	switch {
	case ctx.Err() != nil:
		return context.Cause(ctx)
	case err != nil:
		text := strings.ReplaceAll(string(out), folderInOutput+string(filepath.Separator), "")
		return &Error{Tool: tool, Output: text, Err: err}
	}
	return nil
}

// importLines returns the list a tool finds the archive of each import path in.
func importLines(archives map[string]string) string {
	var lines strings.Builder
	for _, importPath := range slices.Sorted(maps.Keys(archives)) {
		fmt.Fprintf(&lines, "packagefile %s=%s\n", importPath, archives[importPath])
	}
	return lines.String()
}

// embedJSON returns the list the compiler finds the embedded files of source in.
func embedJSON(source PackageSource) []byte {
	list := struct {
		Patterns map[string][]string
		Files    map[string]string
	}{Patterns: map[string][]string{}, Files: map[string]string{}}
	for pattern, names := range source.EmbedFilesByPattern {
		list.Patterns[pattern] = names
		for _, name := range names {
			list.Files[name] = filepath.Join(source.Folder, filepath.FromSlash(name))
		}
	}
	data, _ := json.Marshal(list)
	return data
}
