// SPDX-License-Identifier: Apache-2.0

package linktest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/compile"
	"github.com/gopherium/framework/pluginkit/wire"
)

// Variables are the string variables the linker sets in a released greeter, in the order of its flags.
var Variables = []link.Variable{{Name: "main.buildName", Value: "official"}, {Name: "main.commit", Value: "0123abcd"}}

// ReleaseFlags are the flags of go build for a released greeter.
var ReleaseFlags = []string{
	"-trimpath", "-buildvcs=false", "-gcflags=all=-dwarf=false",
	"-ldflags=-s -w -buildid= -X main.buildName=official -X main.commit=0123abcd",
}

// GreeterWiring returns how greeter generates the list of its plugins.
func GreeterWiring() wire.Config {
	return wire.Config{
		SDKImport: "example.com/greeter/sdk", FrontendSDK: "example-sdk", License: "Apache-2.0",
		GoWiringPath: "cmd/greeter/plugins_gen.go", ManifestIndexPath: "cmd/greeter/plugins_index.json",
		TSWiringPath: "plugins.ts", RegistrationList: true, Reserved: []string{"account"},
	}
}

// WriteGreeterSource writes the source of greeter and its SDK into folder and generates the list of its plugins.
func WriteGreeterSource(folder string) error {
	return errors.Join(
		writeFiles(folder, moduleFiles("greeter_v1.4.0")),
		writeFiles(filepath.Join(folder, "sdk"), moduleFiles("greeter_sdk_v0.4.0")),
		wire.Run(folder, GreeterWiring()),
	)
}

// BuildGreeter has the go command build greeter from the source in folder into programFile with flags.
func BuildGreeter(folder, programFile string, flags ...string) error {
	return RunGo(folder, slices.Concat([]string{"build", "-o", programFile}, flags, []string{"./cmd/greeter"})...)
}

// BuildGreeterWithPlugins has the go command build greeter in folder with plugins, each named like hello@v0.1.0.
func BuildGreeterWithPlugins(folder, programFile string, plugins ...string) error {
	source, installedRoot := filepath.Join(folder, "source"), "../installed"
	err := WriteGreeterSource(source)
	for _, plugin := range plugins {
		id, _, _ := strings.Cut(plugin, "@")
		err = errors.Join(err, RunGo(source, "get", "example.com/"+plugin))
		manifest, readErr := os.ReadFile(filepath.Join(os.Getenv("GOMODCACHE"), "example.com", plugin, "plugin.json"))
		err = errors.Join(err, readErr,
			writeFiles(filepath.Join(source, installedRoot, id), map[string]string{"plugin.json": string(manifest)}))
	}
	wiring := GreeterWiring()
	wiring.Roots = []string{"plugins", installedRoot}
	return errors.Join(err, wire.Run(source, wiring), BuildGreeter(source, programFile, ReleaseFlags...))
}

// NewStoreSource writes the source and the program of greeter into folder and returns what a store of version needs.
func NewStoreSource(folder, version string) (compile.StoreSource, error) {
	source := compile.StoreSource{
		ProgramFile: filepath.Join(folder, "greeter"), ModuleFolder: filepath.Join(folder, "source"),
		Version: version, Commit: "0123abcd",
		Wiring: GreeterWiring(), ExtraPackages: []string{"embed", "strings"}, Variables: slices.Clone(Variables),
	}
	return source, errors.Join(
		WriteGreeterSource(source.ModuleFolder),
		BuildGreeter(source.ModuleFolder, source.ProgramFile, ReleaseFlags...),
	)
}

// StoreFolder returns the folder of a store of greeter 1.4.0, one for all tests of a process, which leave it as it is.
var StoreFolder = sync.OnceValues(func() (string, error) {
	folder := filepath.Join(runFolder, "store")
	source, err := NewStoreSource(filepath.Dir(ProgramFile()), "1.4.0")
	return folder, errors.Join(err, compile.WriteStore(context.Background(), source, folder))
})

// ProgramFile returns the file of the program the store in StoreFolder is made from.
func ProgramFile() string { return filepath.Join(runFolder, "greeter", "greeter") }

// compileOnceByFolder holds a function for the folder of each plugin the tests share, which compiles it once.
var compileOnceByFolder sync.Map

// PluginFolder returns the folder of version of the plugin called name, compiled once against the store in StoreFolder.
func PluginFolder(name, version string) (string, error) {
	folder := filepath.Join(runFolder, name+"-"+version)
	compileOnce, _ := compileOnceByFolder.LoadOrStore(folder, sync.OnceValue(func() error {
		storeFolder, err := StoreFolder()
		source := compile.PluginSource{StoreFolder: storeFolder, ModulePath: "example.com/" + name, Version: version}
		return errors.Join(err, compile.WritePlugin(context.Background(), source, folder))
	}))
	return folder, compileOnce.(func() error)()
}

// PluginFiles returns the module example.com/<id>, a plugin that greets with greetingExpr, which uses importPath.
func PluginFiles(id, importPath, greetingExpr string, modules ...string) map[string]string {
	requirements := strings.Join(append([]string{"example.com/greeter/sdk v0.4.0"}, modules...), "\n\t")
	return map[string]string{
		"go.mod":      "module example.com/" + id + "\n\ngo 1.27\n\nrequire (\n\t" + requirements + "\n)\n",
		"plugin.json": PluginManifest(id, "0.1.0", "example.com/"+id),
		id + ".go": "package " + id + "\n\nimport (\n\t\"example.com/greeter/sdk\"\n\t\"" + importPath + "\"\n)\n\n" +
			"func Register(deps sdk.Deps) (sdk.Plugin, error) {\n" +
			"\treturn sdk.New(\"" + id + "\", " + greetingExpr + "), nil\n}\n",
	}
}

// PluginManifest returns the plugin.json of version of the plugin id, whose code is in the package backend.
func PluginManifest(id, version, backend string) string {
	return `{"id": "` + id + `", "name": "A plugin", "version": "` + version + `", "backend": "` + backend + `"}`
}

// SourceNeedingSystemLibrary returns a Go file of the package name whose program starts only on a machine with library.
func SourceNeedingSystemLibrary(name, library string) string {
	return "package " + name + "\n\nimport _ \"unsafe\"\n\n//go:cgo_import_dynamic _ _ \"" + library + "\"\n"
}

// SourceWithLinkname returns a Go file of the package name in which the variable text stands for the symbol target.
func SourceWithLinkname(name, target string) string {
	return "package " + name + "\n\nimport _ \"unsafe\"\n\n//go:linkname text " + target + "\nvar text string\n"
}

// RunGo has the go command do what args say in folder, where it may change go.mod.
func RunGo(folder string, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = folder
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("go %s: %w\n%s", args[0], err, out)
	}
	return nil
}
