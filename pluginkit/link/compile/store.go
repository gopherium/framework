// SPDX-License-Identifier: Apache-2.0

// Package compile makes stores and compiled plugins for package link, on a machine with Go.
package compile

import (
	"cmp"
	"context"
	"debug/buildinfo"
	"debug/elf"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/wire"
)

// StoreSource is what a store is made from.
type StoreSource struct {
	// ProgramFile is the released program, one for Linux, and ModuleFolder the source it was built from.
	ProgramFile, ModuleFolder string
	// Version, such as 1.4.0, and Commit are what the program says about itself, which WriteStore cannot check.
	Version, Commit string
	// Wiring is how the program generates the list of its plugins.
	Wiring wire.Config
	// ExtraPackages are patterns of packages a plugin may import although the program does not use them, such as std.
	ExtraPackages []string
	// Variables are the string variables the linker set in the released program, in the order of its flags.
	Variables []link.Variable
}

// WriteStore compiles the packages of a program and writes them, with Go's compiler and linker, into the new folder.
func WriteStore(ctx context.Context, source StoreSource, folder string) error {
	source.Wiring = wiringWithoutFrontend(source.Wiring)
	return runWithWorkFolder(func(workFolder string) error {
		program, err := readProgram(ctx, source, workFolder)
		if err != nil {
			return err
		}
		if err := program.writeFiles(source, folder); err != nil {
			return err
		}
		_, checksum, err := linkTrialProgram(ctx, workFolder, source.Variables, folder)
		if err := cmp.Or(err, checkSameProgram(source.ProgramFile, checksum)); err != nil {
			_ = os.RemoveAll(folder)
			return err
		}
		return nil
	})
}

// runWithWorkFolder runs task with a temporary folder and returns its error as one of this package.
func runWithWorkFolder(task func(workFolder string) error) error {
	workFolder, err := newWorkFolder()
	if err == nil {
		defer func() { _ = os.RemoveAll(workFolder) }()
		err = task(workFolder)
	}
	if err != nil {
		return fmt.Errorf("compile: %w", err)
	}
	return nil
}

// newWorkFolder creates a folder in the GOTMPDIR of the environment, else in the temporary folder of the system.
func newWorkFolder() (string, error) {
	temporaryFolder, err := filelist.RealPath(cmp.Or(os.Getenv("GOTMPDIR"), os.TempDir()))
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(temporaryFolder, "compile-")
}

// linkTrialProgram links the store and the plugins in the folders into a program in workFolder.
func linkTrialProgram(
	ctx context.Context, workFolder string, variables []link.Variable, storeFolder string, pluginFolders ...string,
) (programFile, checksum string, err error) {
	store, err := link.ReadStore(storeFolder)
	var plugins []*link.Plugin
	for _, folder := range pluginFolders {
		plugin, pluginErr := link.ReadPlugin(folder)
		plugins, err = append(plugins, plugin), cmp.Or(err, pluginErr)
	}
	if err != nil {
		return "", "", err
	}
	inputs, err := link.NewInputs(store, plugins...)
	if err != nil {
		return "", "", err
	}
	programFile = filepath.Join(workFolder, "program")
	opts := link.Options{MaxProcs: runtime.GOMAXPROCS(0), Variables: variables}
	record, err := link.WriteProgram(ctx, inputs, programFile, opts)
	return programFile, record.ProgramChecksum, err
}

// checkSameProgram rejects a store when the program linked from it, by its checksum, is not the one in programFile.
func checkSameProgram(programFile, linkedChecksum string) error {
	checksum, err := filelist.Checksum(programFile)
	if err == nil && checksum != linkedChecksum {
		return fmt.Errorf("the store gives another program than %s: the release has to give the linker -s -w -buildid=, "+
			"Variables has to hold each variable it set and its value, in the order of its flags, "+
			"and ModuleFolder has to be its source", programFile)
	}
	return err
}

// releasedProgram is what a released program and the go command say about it.
type releasedProgram struct {
	buildInfo *debug.BuildInfo
	// toolFolder is where the go command keeps its compiler and linker.
	toolFolder  string
	packages    []listedPackage
	mainPackage listedPackage
	// sourceFiles are the slash paths of the source files a link reads.
	sourceFiles []string
}

// readProgram returns the released program of source with its packages compiled, or why it cannot have a store.
func readProgram(ctx context.Context, source StoreSource, workFolder string) (releasedProgram, error) {
	buildInfo, err := buildinfo.ReadFile(source.ProgramFile)
	if err != nil {
		return releasedProgram{}, err
	}
	if err := cmp.Or(checkSettings(buildInfo.Settings), checkStaticallyLinked(source.ProgramFile)); err != nil {
		return releasedProgram{}, err
	}
	if _, err := os.Stat(filepath.Join(source.ModuleFolder, "go.mod")); err != nil {
		return releasedProgram{}, err
	}
	command := newGoCommand(*buildInfo, source.ModuleFolder, workFolder, "readonly")
	toolFolder, err := command.output(ctx, "env", "GOTOOLDIR")
	if err != nil {
		return releasedProgram{}, err
	}
	packages, err := command.packages(ctx, append([]string{"-export", buildInfo.Path}, source.ExtraPackages...)...)
	if err != nil {
		return releasedProgram{}, err
	}
	isMain := func(p listedPackage) bool { return p.ImportPath == buildInfo.Path }
	mainPackage := packages[slices.IndexFunc(packages, isMain)]
	files, err := sourceFiles(source, mainPackage)
	return releasedProgram{
		buildInfo: buildInfo, toolFolder: toolFolder, packages: packages, mainPackage: mainPackage, sourceFiles: files,
	}, cmp.Or(err, checkModules(packages, buildInfo.Deps))
}

// writeFiles writes the store of the program, made from source, into the new folder.
func (p releasedProgram) writeFiles(source StoreSource, folder string) error {
	writer, err := filelist.NewWriter(folder)
	if err != nil {
		return err
	}
	for _, tool := range []string{"compile", "link"} {
		writer.Copy(filelist.ToolsFolder+tool, filepath.Join(p.toolFolder, tool), 0o755)
	}
	for _, pkg := range p.packages {
		if pkg.Export != "" && pkg.Name != "main" {
			writer.Copy(filelist.ArchivePath(pkg.ImportPath), pkg.Export, 0o644)
		}
	}
	for _, file := range p.sourceFiles {
		writer.Copy(filelist.SourceFolder+file, filepath.Join(source.ModuleFolder, filepath.FromSlash(file)), 0o644)
	}
	store := filelist.Store{
		Version: source.Version, Commit: source.Commit, BuildInfo: *p.buildInfo, Wiring: source.Wiring,
		Main: filelist.MainPackage{
			LanguageVersion: p.mainPackage.languageVersion(), GoFiles: p.mainPackage.GoFiles,
			EmbedFilesByPattern: filesByPattern(p.mainPackage.EmbedPatterns, p.mainPackage.EmbedFiles),
		},
	}
	for _, variable := range source.Variables {
		store.VariableNames = append(store.VariableNames, variable.Name)
	}
	return writer.FinishStore(store)
}

// requiredSettings are the build settings a link repeats, so every program a store is made from has them.
var requiredSettings = map[string]string{
	"-buildmode": "exe", "-compiler": "gc", "-gcflags": "all=-dwarf=false", "-trimpath": "true",
	"CGO_ENABLED": "0", "GOARCH": runtime.GOARCH, "GOOS": "linux",
}

// allowedKeys are the keys of the build settings a program may have with any value.
var allowedKeys = []string{
	"-tags", "DefaultGODEBUG", "GO" + strings.ToUpper(runtime.GOARCH), "vcs", "vcs.revision", "vcs.time", "vcs.modified",
}

// checkSettings rejects a program with a build setting a link does not repeat.
func checkSettings(settings []debug.BuildSetting) error {
	values := map[string]string{}
	for _, setting := range settings {
		values[setting.Key] = setting.Value
	}
	for _, key := range slices.Sorted(maps.Keys(requiredSettings)) {
		if values[key] != requiredSettings[key] {
			return fmt.Errorf("the program was built with %s=%s, and a store made on this machine needs %s=%s",
				key, values[key], key, requiredSettings[key])
		}
	}
	for _, setting := range settings {
		if requiredSettings[setting.Key] == "" && !slices.Contains(allowedKeys, setting.Key) {
			return fmt.Errorf("the program was built with %s=%s, which a store cannot repeat", setting.Key, setting.Value)
		}
	}
	return nil
}

// checkStaticallyLinked rejects a program that starts only on a machine with a loader and the libraries it names.
func checkStaticallyLinked(programFile string) error {
	program, err := elf.Open(programFile)
	if err != nil {
		return err
	}
	defer func() { _ = program.Close() }()
	isLoaderPath := func(p *elf.Prog) bool { return p.Type == elf.PT_INTERP }
	libraries, err := program.ImportedLibraries()
	if err == nil && slices.ContainsFunc(program.Progs, isLoaderPath) {
		return fmt.Errorf("the program needs the loader and the libraries %q of the machine it runs on", libraries)
	}
	return err
}

// checkModules rejects a package of a module the program does not hold at the same version.
func checkModules(packages []listedPackage, dependencies []*debug.Module) error {
	versions := map[string]string{}
	for _, module := range dependencies {
		versions[module.Path] = module.Version
	}
	for _, pkg := range packages {
		module := pkg.Module
		if module != nil && !module.Main && module.Version != versions[module.Path] {
			return fmt.Errorf("the package %s comes from %s %s, and the program holds %s",
				pkg.ImportPath, module.Path, module.Version, cmp.Or(versions[module.Path], "no version of it"))
		}
	}
	return nil
}

// wiringWithoutFrontend returns wiring with its roots written out and the files for the browser left out.
func wiringWithoutFrontend(wiring wire.Config) wire.Config {
	if len(wiring.Roots) == 0 {
		wiring.Roots = []string{"plugins"}
	}
	wiring.TSWiringPath, wiring.TSLicense, wiring.TSScreensPath, wiring.PackageJSONPath = "../unused.ts", "", "", ""
	return wiring
}

// sourceFiles returns the slash paths of the main package's files and of each plugin's manifest, which a link reads.
func sourceFiles(source StoreSource, mainPackage listedPackage) ([]string, error) {
	mainFolder := strings.TrimPrefix(mainPackage.ImportPath, mainPackage.Module.Path)
	var files []string
	for _, name := range slices.Concat(mainPackage.GoFiles, mainPackage.EmbedFiles) {
		files = append(files, strings.TrimPrefix(path.Join(mainFolder, name), "/"))
	}
	for _, file := range filelist.GeneratedFiles(source.Wiring) {
		if !slices.Contains(files, file) {
			return nil, fmt.Errorf("the generated file %s is not in the main package, the only one a link compiles again", file)
		}
	}
	for _, root := range source.Wiring.Roots {
		manifests, err := wire.Load(source.ModuleFolder, []string{root}, source.Wiring.Reserved)
		if err != nil {
			return nil, err
		}
		for _, manifest := range manifests {
			files = append(files, path.Join(root, manifest.ID, filelist.ManifestFile))
		}
	}
	return files, nil
}
