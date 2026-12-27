// SPDX-License-Identifier: Apache-2.0

// Package filelist holds the lists that name every file of a store and of a compiled plugin with its checksum.
package filelist

import (
	"cmp"
	"fmt"
	"os"
	"path"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/gopherium/framework/pluginkit/wire"
)

// The names of the lists and of the plugin's manifest.
const (
	storeFile  = "store.json"
	pluginFile = "compiled-plugin.json"
	// ManifestFile is the name of a plugin's manifest.
	ManifestFile = "plugin.json"
)

// Store is what store.json, the list of a store, holds.
type Store struct {
	// Version and Commit are those of the program, and BuildInfo is what the released program answers about itself.
	Version   string          `json:"version"`
	Commit    string          `json:"commit"`
	BuildInfo debug.BuildInfo `json:"build_info"`
	// VariableNames are the string variables the linker set in the released program, in the order of its flags.
	VariableNames []string    `json:"variable_names"`
	Main          MainPackage `json:"main"`
	// Wiring is how a link generates the program's list of plugins.
	Wiring wire.Config `json:"wiring"`
	List
}

// MainPackage is what a link needs to compile the main package of a program again.
type MainPackage struct {
	// LanguageVersion is the Go version of the program's module, such as go1.27.
	LanguageVersion string   `json:"language_version"`
	GoFiles         []string `json:"go_files"`
	// EmbedFilesByPattern are the files each embed pattern of the package matches.
	EmbedFilesByPattern map[string][]string `json:"embedded_files"`
}

// Plugin is what compiled-plugin.json, the list of a compiled plugin, holds and, once read, its manifest.
type Plugin struct {
	// ProgramVersion and StoreChecksum are those of the store the plugin was compiled against.
	ProgramVersion string        `json:"program_version"`
	StoreChecksum  string        `json:"store_checksum"`
	Modules        []Module      `json:"modules"`
	Manifest       wire.Manifest `json:"-"`
	List
}

// Module is one module a compiled plugin holds packages of.
type Module struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Sum     string `json:"sum"`
}

// Setting returns the build setting called key of the released program, empty when it has none.
func (s *Store) Setting(key string) string {
	for _, setting := range s.BuildInfo.Settings {
		if setting.Key == key {
			return setting.Value
		}
	}
	return ""
}

// Platform returns the platform of the program, such as linux/amd64.
func (s *Store) Platform() string {
	return s.Setting("GOOS") + "/" + s.Setting("GOARCH")
}

// ArchEnvKey returns the key the go command records the version of the architecture goarch under, such as GOAMD64.
func ArchEnvKey(goarch string) string {
	return "GO" + strings.ToUpper(strings.TrimSuffix(goarch, "le"))
}

// ReadStore reads the list of the store in folder and checks every file it names.
func ReadStore(folder string) (*Store, error) {
	store := &Store{}
	err := store.read(folder, storeFile, store, ToolsFolder+"compile", ToolsFolder+"link")
	if err := cmp.Or(err, checkVersion(store.Version)); err != nil {
		return nil, err
	}
	store.Wiring, err = BackendWiring(store.Wiring)
	if err := cmp.Or(err, store.checkMainFiles(), store.checkGoSettings()); err != nil {
		return nil, fmt.Errorf("%s: %w", storeFile, err)
	}
	return store, nil
}

// checkGoSettings rejects a store with a GO variable that is not about its platform among its build settings.
func (s *Store) checkGoSettings() error {
	platformKeys := []string{"GOOS", "GOARCH", ArchEnvKey(s.Setting("GOARCH"))}
	for _, setting := range s.BuildInfo.Settings {
		if strings.HasPrefix(setting.Key, "GO") && !slices.Contains(platformKeys, setting.Key) {
			return fmt.Errorf("the build setting %s=%s is not about the platform", setting.Key, setting.Value)
		}
	}
	return nil
}

// checkMainFiles rejects a store whose list lacks a file the main package is compiled from.
func (s *Store) checkMainFiles() error {
	mainFolder := path.Dir(s.Wiring.GoWiringPath)
	for _, name := range s.Main.fileNames() {
		if file := SourceFolder + path.Join(mainFolder, name); s.FileChecksums[file] == "" {
			return fmt.Errorf("the main package needs %s, which the list does not name", file)
		}
	}
	return nil
}

// fileNames returns the sorted names of the Go files and the embedded files of the package.
func (m MainPackage) fileNames() []string {
	names := slices.Clone(m.GoFiles)
	for _, embedFiles := range m.EmbedFilesByPattern {
		names = append(names, embedFiles...)
	}
	slices.Sort(names)
	return names
}

// ReadPlugin reads the list of the compiled plugin in folder, checks every file it names and reads its manifest.
func ReadPlugin(folder string) (*Plugin, error) {
	plugin := &Plugin{}
	if err := cmp.Or(plugin.read(folder, pluginFile, plugin, ManifestFile), checkModules(plugin.Modules)); err != nil {
		return nil, err
	}
	manifest, err := wire.Read(os.DirFS(plugin.Folder))
	if err := cmp.Or(err, checkVersion(manifest.Version)); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	if plugin.Archives[manifest.Backend] == "" {
		return nil, fmt.Errorf("%s names no package %q, the backend in %s", pluginFile, manifest.Backend, ManifestFile)
	}
	plugin.Manifest = manifest
	return plugin, nil
}

// versionPattern matches a semantic version with no v in front.
var versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`)

// checkVersion rejects a text that is no version such as 1.4.0.
func checkVersion(version string) error {
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("%q is no version such as 1.4.0", version)
	}
	return nil
}

// modulePattern matches the path, the version and the sum of a module, parted by one space each.
var modulePattern = regexp.MustCompile(`^[A-Za-z0-9._~/-]+ v[A-Za-z0-9.+-]+ (h1:[A-Za-z0-9+/=]+)?$`)

// checkModules rejects a module whose text would break a line of a program's module list.
func checkModules(modules []Module) error {
	for _, module := range modules {
		text := module.Path + " " + module.Version + " " + module.Sum
		if !modulePattern.MatchString(text) {
			return fmt.Errorf("%q in %s is no module with its version and sum", text, pluginFile)
		}
	}
	return nil
}
