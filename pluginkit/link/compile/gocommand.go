// SPDX-License-Identifier: Apache-2.0

package compile

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/version"
	"os"
	"os/exec"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/gopherium/framework/pluginkit/link/internal/gotool"
)

// goCommand runs the go command with the settings of one program and the go.mod of one folder.
type goCommand struct {
	folder string
	env    []string
	// buildFlags are the build flags of the program.
	buildFlags []string
}

// newGoCommand returns the go command in folder for a program, its temporary files in workFolder and -mod=moduleMode.
func newGoCommand(buildInfo debug.BuildInfo, folder, workFolder, moduleMode string) goCommand {
	command := goCommand{
		folder: folder,
		env: append(os.Environ(), "GOTMPDIR="+workFolder, "GOROOT=", "GOTOOLCHAIN="+buildInfo.GoVersion,
			"GOEXPERIMENT=,", "GOFIPS140=off", "GO111MODULE=on", "GOWORK=off", "GOFLAGS=-mod="+moduleMode,
			"GOVCS="+cmp.Or(os.Getenv("GOVCS"), "public:off,private:all")),
		buildFlags: []string{"-buildvcs=false", "-pgo=off"},
	}
	for _, setting := range buildInfo.Settings {
		switch {
		case strings.HasPrefix(setting.Key, "GO"), setting.Key == "CGO_ENABLED":
			command.env = append(command.env, setting.Key+"="+setting.Value)
		case setting.Key == "-gcflags", setting.Key == "-tags", setting.Key == "-trimpath":
			command.buildFlags = append(command.buildFlags, setting.Key+"="+setting.Value)
		}
	}
	return command
}

// output returns what the go command prints for args, with why ctx ended or what the go command says went wrong.
func (g goCommand) output(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir, cmd.Env = g.folder, g.env
	gotool.UseOwnSession(cmd)
	out, err := cmd.Output()
	var exitErr *exec.ExitError
	switch {
	case ctx.Err() != nil:
		err = context.Cause(ctx)
	case errors.As(err, &exitErr):
		err = fmt.Errorf("go %s: %w\n%s", args[0], err, exitErr.Stderr)
	}
	return strings.TrimSpace(string(out)), err
}

// listedPackage is what go list says about one package.
type listedPackage struct {
	ImportPath, Name, Dir string
	// Export is the file of the compiled package.
	Export                     string
	Standard                   bool
	Module                     *listedModule
	GoFiles, SFiles, SysoFiles []string
	EmbedPatterns, EmbedFiles  []string
	Imports                    []string
}

// listedFields are the names of the fields of listedPackage, which go list fills.
const listedFields = "ImportPath,Name,Dir,Export,Standard,Module," +
	"GoFiles,SFiles,SysoFiles,EmbedPatterns,EmbedFiles,Imports"

// listedModule is what go list says about the module of a package.
type listedModule struct {
	Path, Version, Sum, GoVersion string
}

// packages returns the packages args name and all they import, each after the ones it imports.
func (g goCommand) packages(ctx context.Context, args ...string) ([]listedPackage, error) {
	listArgs := slices.Concat([]string{"list", "-deps", "-json=" + listedFields}, g.buildFlags, args)
	out, err := g.output(ctx, listArgs...)
	var packages []listedPackage
	for dec := json.NewDecoder(bytes.NewReader([]byte(out))); err == nil && dec.More(); {
		var pkg listedPackage
		err = dec.Decode(&pkg)
		packages = append(packages, pkg)
	}
	return packages, err
}

// languageVersion returns the Go version the package is written in, go1.16 when its go.mod names none.
func (p listedPackage) languageVersion() string {
	return version.Lang("go" + cmp.Or(p.Module.GoVersion, "1.16"))
}

// isForPlugins reports whether a plugin can use the package, unlike Go's internal and vendored ones and race detector.
func (p listedPackage) isForPlugins() bool {
	names := strings.Split(p.ImportPath, "/")
	return !p.Standard || names[0] != "vendor" && !slices.Contains(names, "internal") && p.ImportPath != "runtime/race"
}

// folderInArchive returns the path that stands for the folder of a package of a downloaded module in its archive.
func (p listedPackage) folderInArchive() string {
	return p.Module.String() + strings.TrimPrefix(p.ImportPath, p.Module.Path)
}

// String returns the path and the version of the module, as the go command writes them.
func (m *listedModule) String() string { return m.Path + "@" + m.Version }
