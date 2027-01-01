// SPDX-License-Identifier: Apache-2.0

package compile

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/gotool"
	"github.com/gopherium/framework/pluginkit/wire"
)

// ErrNewerModuleNeeded reports a plugin that needs a newer version of a library than the program holds.
var ErrNewerModuleNeeded = errors.New("the plugin needs a newer version of a library than the program holds")

// ErrLibraryConflict reports a plugin that needs another version of a module than other plugins bring.
var ErrLibraryConflict = errors.New("the plugin needs another version of a library than other plugins bring")

// PluginSource is what a compiled plugin is made from.
type PluginSource struct {
	// StoreFolder holds the store of the program the plugin is for.
	StoreFolder string
	// ModulePath and Version name the module of the plugin, such as example.com/hello and v0.1.0.
	ModulePath, Version string
	// LibraryVersions are the versions of the modules other plugins for the store bring, by module path.
	LibraryVersions map[string]string
}

// moduleAtVersion returns the module path and the version of the plugin, as the go command writes them.
func (s PluginSource) moduleAtVersion() string { return s.ModulePath + "@" + s.Version }

// WritePlugin compiles a plugin against the store of a program and writes it into the new folder.
func WritePlugin(ctx context.Context, source PluginSource, folder string) error {
	return runWithWorkFolder(func(workFolder string) error {
		store, err := filelist.ReadStore(source.StoreFolder)
		if err != nil {
			return fmt.Errorf("the store in %s: %w", source.StoreFolder, err)
		}
		command := newGoCommand(store.BuildInfo, workFolder, workFolder, "mod")
		compiler := pluginCompiler{source: source, store: store, command: command}
		if err := compiler.writeFiles(ctx, folder); err != nil {
			return err
		}
		if err := compiler.checkLink(ctx, folder); err != nil {
			_ = os.RemoveAll(folder)
			return fmt.Errorf("the compiled plugin did not link into version %s: %w", store.Version, err)
		}
		return nil
	})
}

// pluginCompiler compiles the module of one plugin beside the modules of the program it is for.
type pluginCompiler struct {
	source PluginSource
	store  *filelist.Store
	// command runs in the work folder.
	command goCommand
	// sharedLibraryPaths name the libraries go.mod requires in the versions other plugins bring.
	sharedLibraryPaths []string
}

// writeFiles writes the compiled plugin into the new folder.
func (c pluginCompiler) writeFiles(ctx context.Context, folder string) error {
	manifestFile, packages, err := c.readPlugin(ctx)
	if err != nil {
		return err
	}
	writer, err := filelist.NewWriter(folder)
	if err != nil {
		return err
	}
	writer.Copy(filelist.ManifestFile, manifestFile, 0o644)
	c.compilePackages(ctx, writer, packages)
	return writer.FinishPlugin(filelist.Plugin{
		ProgramVersion: c.store.Version, StoreChecksum: c.store.Checksum, Modules: modulesOf(packages),
	})
}

// compilePackages has writer write the archive of each of packages.
func (c pluginCompiler) compilePackages(ctx context.Context, writer *filelist.Writer, packages []listedPackage) {
	tools := gotool.Tools{
		Folder: filepath.Join(c.store.Folder, filelist.ToolsFolder), WorkFolder: c.command.folder,
		Settings: c.store.BuildInfo.Settings, MaxProcs: runtime.GOMAXPROCS(0),
	}
	archives := maps.Clone(c.store.Archives)
	for _, pkg := range packages {
		writer.WriteFile(filelist.ArchivePath(pkg.ImportPath), func(file string) error {
			archives[pkg.ImportPath] = file
			err := tools.Compile(ctx, gotool.PackageSource{
				ImportPath: pkg.ImportPath, Folder: pkg.Dir, FolderInArchive: pkg.folderInArchive(),
				LanguageVersion: pkg.languageVersion(), GoFiles: pkg.GoFiles,
				EmbedFilesByPattern: filesByPattern(pkg.EmbedPatterns, pkg.EmbedFiles),
			}, archives, file)
			if err != nil {
				return fmt.Errorf("the package %s did not compile with the libraries it gets for version %s: %w",
					pkg.ImportPath, c.store.Version, err)
			}
			return nil
		})
	}
}

// checkLink rejects the compiled plugin in folder when it does not link or makes the program need a system library.
func (c pluginCompiler) checkLink(ctx context.Context, folder string) error {
	program := trialProgram{storeFolder: c.store.Folder, pluginFolders: []string{folder}}
	for _, name := range c.store.VariableNames {
		program.variables = append(program.variables, link.Variable{Name: name})
	}
	programFile, _, err := program.write(ctx, c.command.folder)
	if err != nil {
		return err
	}
	return checkStaticallyLinked(programFile)
}

// modulesOf returns the module of each of packages outside the standard library once, by path.
func modulesOf(packages []listedPackage) []filelist.Module {
	modules := map[string]*listedModule{}
	for _, pkg := range packages {
		if pkg.Module != nil {
			modules[pkg.Module.Path] = pkg.Module
		}
	}
	var sortedModules []filelist.Module
	for _, path := range slices.Sorted(maps.Keys(modules)) {
		module := filelist.Module{Path: path, Version: modules[path].Version, Sum: modules[path].Sum}
		sortedModules = append(sortedModules, module)
	}
	return sortedModules
}

// readPlugin returns the file of the plugin's manifest and the packages it brings, each after the ones it imports.
func (c pluginCompiler) readPlugin(ctx context.Context) (string, []listedPackage, error) {
	folder, err := c.downloadModule(ctx)
	if err != nil {
		return "", nil, err
	}
	manifest, err := wire.Read(os.DirFS(folder))
	if err := cmp.Or(err, c.checkManifest(manifest)); err != nil {
		return "", nil, fmt.Errorf("%s of %s: %w", filelist.ManifestFile, c.source.moduleAtVersion(), err)
	}
	packages, err := c.readPackages(ctx, manifest.Backend)
	return filepath.Join(folder, filelist.ManifestFile), packages, err
}

// readPackages returns the packages the plugin brings, with its libraries in the versions other plugins bring.
func (c pluginCompiler) readPackages(ctx context.Context, backend string) ([]listedPackage, error) {
	isTried := map[string]bool{"": true}
	for {
		packages, err := c.requiredPackages(ctx, backend)
		if err != nil {
			return nil, err
		}
		ownPackages, err := c.ownPackages(backend, packages)
		if err == nil {
			return ownPackages, nil
		}
		c.sharedLibraryPaths = c.sharedLibraryPathsOf(packages)
		joinedPaths := strings.Join(c.sharedLibraryPaths, " ")
		if isTried[joinedPaths] {
			return nil, err
		}
		isTried[joinedPaths] = true
	}
}

// requiredPackages returns the packages backend imports, each from a module version that a go.mod requires.
func (c pluginCompiler) requiredPackages(ctx context.Context, backend string) ([]listedPackage, error) {
	packages, err := c.importedPackages(ctx, backend)
	if err := cmp.Or(err, c.checkBackend(backend, packages)); err != nil {
		return nil, err
	}
	return packages, c.checkRequirements(ctx)
}

// checkSharedVersions rejects a package from a module that other plugins bring in another version.
func (c pluginCompiler) checkSharedVersions(packages []listedPackage) error {
	for _, module := range modulesOf(packages) {
		if version := c.sharedVersionOf(module.Path); version != "" && version != module.Version {
			return fmt.Errorf("%w: %s %s, and they bring %s", ErrLibraryConflict, module.Path, module.Version, version)
		}
	}
	return nil
}

// sharedLibraryPathsOf returns the paths of the libraries in packages that other plugins bring too.
func (c pluginCompiler) sharedLibraryPathsOf(packages []listedPackage) []string {
	var paths []string
	for _, module := range modulesOf(packages) {
		if module.Path != c.source.ModulePath && c.sharedVersionOf(module.Path) != "" {
			paths = append(paths, module.Path)
		}
	}
	return paths
}

// sharedVersionOf returns the version other plugins bring of the module path, empty for a module of the program.
func (c pluginCompiler) sharedVersionOf(path string) string {
	if _, isInProgram := c.moduleOfProgram(path); isInProgram {
		return ""
	}
	return c.source.LibraryVersions[path]
}

// downloadModule has the go command download the module of the plugin and returns its folder.
func (c pluginCompiler) downloadModule(ctx context.Context) (string, error) {
	writeErr := c.writeGoMod()
	out, err := c.command.output(ctx, "mod", "download", "-json", "--", c.source.moduleAtVersion())
	var module struct{ Dir, Error string }
	_ = json.Unmarshal([]byte(out), &module)
	if module.Error != "" {
		err = errors.New(module.Error)
	}
	return module.Dir, cmp.Or(writeErr, err)
}

// writeGoMod writes a go.mod that requires the plugin, the modules of the program and the shared libraries.
func (c pluginCompiler) writeGoMod() error {
	lines := []string{
		"module plugin-build", "go " + strings.TrimPrefix(c.store.BuildInfo.GoVersion, "go"),
		"require " + c.source.ModulePath + " " + c.source.Version,
	}
	for _, module := range c.store.BuildInfo.Deps {
		lines = append(lines, "require "+module.Path+" "+module.Version)
	}
	for _, path := range c.sharedLibraryPaths {
		lines = append(lines, "require "+path+" "+c.source.LibraryVersions[path])
	}
	text := strings.Join(lines, "\n") + "\n"
	return os.WriteFile(filepath.Join(c.command.folder, "go.mod"), []byte(text), 0o644)
}

// checkManifest rejects a manifest with no backend, with code for the browser or with another version than the module.
func (c pluginCompiler) checkManifest(manifest wire.Manifest) error {
	if manifest.Backend == "" {
		return errors.New("it names no backend, the only code of a plugin that is compiled")
	}
	if manifest.Frontend != "" || manifest.Screens != "" {
		return errors.New("it names a frontend or screens, and a compiled plugin holds only Go packages")
	}
	if "v"+manifest.Version != c.source.Version {
		return fmt.Errorf("it names the version %q, and the module %s needs %q", manifest.Version, c.source.Version,
			strings.TrimPrefix(c.source.Version, "v"))
	}
	return nil
}

// importedPackages returns the packages a program that imports backend gets, or rejects one changed since its download.
func (c pluginCompiler) importedPackages(ctx context.Context, backend string) ([]listedPackage, error) {
	importingText := fmt.Sprintf("package plugins\n\nimport _ %q\n", backend)
	importingFile := filepath.Join(c.command.folder, "plugins.go")
	writeErr := cmp.Or(c.writeGoMod(), os.WriteFile(importingFile, []byte(importingText), 0o644))
	packages, err := c.command.packages(ctx, ".")
	if err == nil {
		_, err = c.command.output(ctx, "mod", "verify")
	}
	return packages, cmp.Or(writeErr, err)
}

// checkBackend rejects a backend the program holds and one that is no package of the plugin in its version.
func (c pluginCompiler) checkBackend(backend string, packages []listedPackage) error {
	if c.store.Archives[backend] != "" {
		return fmt.Errorf("version %s of the program holds the package %s already", c.store.Version, backend)
	}
	isBackend := func(p listedPackage) bool {
		return p.ImportPath == backend && p.Module != nil && p.Module.String() == c.source.moduleAtVersion()
	}
	if !slices.ContainsFunc(packages, isBackend) {
		return fmt.Errorf("the backend %s is no package of %s", backend, c.source.moduleAtVersion())
	}
	return nil
}

// checkRequirements rejects a plugin that needs a package of a module version no go.mod requires.
func (c pluginCompiler) checkRequirements(ctx context.Context) error {
	writeErr := c.writeGoMod()
	offlineCommand := c.command
	offlineCommand.env = slices.Concat(c.command.env, []string{"GOPROXY=off", "GONOPROXY=none"})
	_, err := offlineCommand.packages(ctx, ".")
	if err != nil {
		err = fmt.Errorf("each package has to be in a module version that a go.mod requires: %w", err)
	}
	return cmp.Or(writeErr, err)
}

// checkVersions rejects a package the program holds in an older version, or from another module, than the plugin needs.
func (c pluginCompiler) checkVersions(packages []listedPackage) error {
	for _, pkg := range packages {
		module := cmp.Or(pkg.Module, &listedModule{})
		moduleInProgram, isInProgram := c.moduleOfProgram(module.Path)
		switch {
		case moduleInProgram.version != "" && moduleInProgram.version != module.Version:
			return fmt.Errorf("%w: %s %s, and the program holds %s", ErrNewerModuleNeeded, module.Path, module.Version,
				moduleInProgram.version)
		case !isInProgram && !pkg.Standard && c.store.Archives[pkg.ImportPath] != "":
			return fmt.Errorf("%w: %s %s, and the program holds the package %s from another module",
				ErrNewerModuleNeeded, module.Path, module.Version, pkg.ImportPath)
		}
	}
	return nil
}

// programModule is what the program says about one of its modules.
type programModule struct {
	// version is empty for the module of the program itself.
	version string
	// isOnlyInStore reports whether only the store has the module as the program was built with it.
	isOnlyInStore bool
}

// moduleOfProgram returns what the program says about the module path, and whether the program holds it.
func (c pluginCompiler) moduleOfProgram(path string) (programModule, bool) {
	if path == c.store.BuildInfo.Main.Path {
		return programModule{isOnlyInStore: true}, true
	}
	for _, module := range c.store.BuildInfo.Deps {
		if module.Path == path {
			return programModule{version: module.Version, isOnlyInStore: module.Replace != nil}, true
		}
	}
	return programModule{}, false
}

// ownPackages returns those of packages that backend needs and the store lacks, and rejects one that does not fit.
func (c pluginCompiler) ownPackages(backend string, packages []listedPackage) ([]listedPackage, error) {
	if err := cmp.Or(c.checkSharedVersions(packages), c.checkVersions(packages)); err != nil {
		return nil, err
	}
	var ownPackages []listedPackage
	isNeeded := map[string]bool{backend: true}
	for _, candidate := range slices.Backward(packages) {
		if !isNeeded[candidate.ImportPath] || candidate.ImportPath == "unsafe" {
			continue
		}
		isInStore := c.store.Archives[candidate.ImportPath] != ""
		if err := c.checkPackage(candidate, isInStore); err != nil {
			return nil, err
		}
		if isInStore {
			continue
		}
		ownPackages = append(ownPackages, candidate)
		for _, importPath := range candidate.Imports {
			isNeeded[importPath] = true
		}
	}
	slices.Reverse(ownPackages)
	return ownPackages, nil
}

// checkPackage rejects a package that could not be linked beside the program or takes symbols that are not for it.
func (c pluginCompiler) checkPackage(candidate listedPackage, isInStore bool) error {
	otherFiles := slices.Concat(candidate.SFiles, candidate.SysoFiles)
	module := cmp.Or(candidate.Module, &listedModule{})
	moduleInProgram, _ := c.moduleOfProgram(module.Path)
	switch {
	case module.Path == c.store.BuildInfo.Main.Path && !hasPathPrefix(candidate.ImportPath, c.store.Wiring.SDKImport):
		return fmt.Errorf("the plugin imports %s, which belongs to the program and not to its SDK", candidate.ImportPath)
	case isInStore:
		return nil
	case candidate.Standard, moduleInProgram.isOnlyInStore:
		return fmt.Errorf("the plugin imports %s, which the store does not hold", candidate.ImportPath)
	case len(candidate.GoFiles) == 0:
		return fmt.Errorf("the package %s holds no Go files but tests", candidate.ImportPath)
	case len(otherFiles) > 0:
		return fmt.Errorf("the package %s holds %s, and assembly and object files are not compiled",
			candidate.ImportPath, strings.Join(otherFiles, ", "))
	}
	return c.checkLinknames(candidate)
}

// hasPathPrefix reports whether importPath is prefix or the path of a package below it.
func hasPathPrefix(importPath, prefix string) bool {
	return strings.HasPrefix(importPath+"/", prefix+"/")
}
