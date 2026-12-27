// SPDX-License-Identifier: Apache-2.0

package filelist_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/wire"
)

// storeFiles are the files of a small store, by slash path.
var storeFiles = map[string]string{
	"tools/compile":                  "the compiler",
	"tools/link":                     "the linker",
	"packages/fmt.a":                 "the package fmt",
	"packages/example.com/words.a":   "the package words",
	"source/cmd/greeter/main.go":     "package main",
	"source/plugins/hi/plugin.json":  "{}",
	"packages/vendor/golang.org/x.a": "a package of the standard library",
}

// pluginFiles are the files of a small compiled plugin, by slash path.
var pluginFiles = map[string]string{
	"plugin.json":                  `{"id": "hello", "name": "Hello", "version": "0.1.0", "backend": "example.com/hello"}`,
	"packages/example.com/hello.a": "the package hello",
}

// storeWithoutFiles returns the small store before its files are known.
func storeWithoutFiles() filelist.Store {
	return filelist.Store{
		Version: "1.4.0",
		Commit:  "0123abcd",
		BuildInfo: debug.BuildInfo{
			GoVersion: "go1.27.5", Path: "example.com/greeter/cmd/greeter",
			Main:     debug.Module{Path: "example.com/greeter", Version: "(devel)"},
			Settings: []debug.BuildSetting{{Key: "GOARCH", Value: "amd64"}, {Key: "GOOS", Value: "linux"}},
		},
		VariableNames: []string{"main.buildName", "main.commit"},
		Main: filelist.MainPackage{
			LanguageVersion: "go1.27", GoFiles: []string{"main.go"},
			EmbedFilesByPattern: map[string][]string{"plugins_index.json": {"plugins_index.json"}},
		},
		Wiring: wire.Config{
			SDKImport: "example.com/greeter/sdk", GoWiringPath: "cmd/greeter/plugins_gen.go",
			Roots: []string{"plugins"}, RegistrationList: true, Reserved: []string{"account"},
		},
	}
}

// pluginWithoutFiles returns the small compiled plugin before its files are known.
func pluginWithoutFiles() filelist.Plugin {
	return filelist.Plugin{
		ProgramVersion: "1.4.0", StoreChecksum: "0123",
		Modules: []filelist.Module{{Path: "example.com/hello", Version: "v0.1.0", Sum: "h1:abc="}},
	}
}

// textWriter returns a function that writes text into a file.
func textWriter(text string) func(file string) error {
	return func(file string) error { return os.WriteFile(file, []byte(text), 0o755) }
}

// newWriter returns a writer of a new folder that holds files.
func newWriter(t *testing.T, files map[string]string) (writer *filelist.Writer, folder string) {
	t.Helper()
	parentFolder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder = filepath.Join(parentFolder, "folder")
	writer, err = filelist.NewWriter(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		writer.WriteFile(path, textWriter(files[path]))
	}
	return writer, folder
}

// writeStore writes the small store with files and returns its folder.
func writeStore(t *testing.T, files map[string]string) string {
	t.Helper()
	writer, folder := newWriter(t, files)
	if err := writer.FinishStore(storeWithoutFiles()); err != nil {
		t.Fatal(err)
	}
	return folder
}

// writePlugin writes plugin with files and returns its folder.
func writePlugin(t *testing.T, files map[string]string, plugin filelist.Plugin) string {
	t.Helper()
	writer, folder := newWriter(t, files)
	if err := writer.FinishPlugin(plugin); err != nil {
		t.Fatal(err)
	}
	return folder
}

// filesWithoutEntry returns a copy of files with no entry for path.
func filesWithoutEntry(files map[string]string, path string) map[string]string {
	remainingFiles := maps.Clone(files)
	delete(remainingFiles, path)
	return remainingFiles
}

// filesWithEntry returns a copy of files with text as the entry for path.
func filesWithEntry(files map[string]string, path, text string) map[string]string {
	changedFiles := maps.Clone(files)
	changedFiles[path] = text
	return changedFiles
}

// checksumOf returns the SHA-256 of text in hex.
func checksumOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// replaceInFile replaces oldText with newText in the file at path in folder.
func replaceInFile(t *testing.T, folder, path, oldText, newText string) {
	t.Helper()
	file := filepath.Join(folder, filepath.FromSlash(path))
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), oldText) {
		t.Fatalf("%s holds no %q: %s", path, oldText, data)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), oldText, newText, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAStoreIsReadAsItWasWritten(t *testing.T) {
	folder := writeStore(t, storeFiles)

	store, err := filelist.ReadStore(folder)
	if err != nil {
		t.Fatal(err)
	}

	got, want := *store, storeWithoutFiles()
	got.List = filelist.List{}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadStore() = %+v, want %+v", got, want)
	}
	if store.Folder != folder || store.Platform() != "linux/amd64" {
		t.Errorf("the store is in %q for %s, want %q for linux/amd64", store.Folder, store.Platform(), folder)
	}
	listText, err := os.ReadFile(filepath.Join(folder, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	if want := checksumOf(string(listText)); store.Checksum != want {
		t.Errorf("Checksum = %q, want %q, the one of store.json", store.Checksum, want)
	}
	wantArchives := map[string]string{
		"fmt":                 filepath.Join(folder, "packages/fmt.a"),
		"example.com/words":   filepath.Join(folder, "packages/example.com/words.a"),
		"vendor/golang.org/x": filepath.Join(folder, "packages/vendor/golang.org/x.a"),
	}
	if !maps.Equal(store.Archives, wantArchives) {
		t.Errorf("Archives = %v, want %v", store.Archives, wantArchives)
	}
	if got, want := store.FileChecksums[filelist.ArchivePath("fmt")], checksumOf("the package fmt"); got != want {
		t.Errorf("the checksum of the package fmt is %q, want %q", got, want)
	}
	if value := store.Setting("-tags"); value != "" {
		t.Errorf("Setting(-tags) = %q, want nothing, for the program was built with no tags", value)
	}
}

func TestAStoreKeepsItsFolderWhateverItsPathNamesLater(t *testing.T) {
	folder := writeStore(t, storeFiles)
	parentFolder, symlinkToWorkingFolder := filepath.Dir(folder), filepath.Join(t.TempDir(), "symlink")
	err := errors.Join(
		os.Symlink("folder", filepath.Join(parentFolder, "current")),
		os.Mkdir(filepath.Join(parentFolder, "working"), 0o755),
		os.Symlink(filepath.Join(parentFolder, "working"), symlinkToWorkingFolder),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(symlinkToWorkingFolder)
	tests := map[string]string{
		"a relative path":    "../folder",
		"a relative symlink": "../current",
		"a symlink":          filepath.Join(parentFolder, "current"),
	}
	for name, path := range tests {
		t.Run(name, func(t *testing.T) {
			store, err := filelist.ReadStore(path)
			if err != nil {
				t.Fatal(err)
			}

			if want := filepath.Join(folder, "packages/fmt.a"); store.Folder != folder || store.Archives["fmt"] != want {
				t.Errorf("the store is in %q and fmt in %q, want %q and %q", store.Folder, store.Archives["fmt"], folder, want)
			}
		})
	}
}

func TestTheGeneratedFilesAreThoseTheWiringNames(t *testing.T) {
	wiring := wire.Config{
		GoWiringPath: "cmd/greeter/plugins_gen.go", TSWiringPath: "../unused.ts", GoRegistryPath: "cmd/greeter/registry.go",
	}

	got := filelist.GeneratedFiles(wiring)

	if want := []string{"cmd/greeter/plugins_gen.go", "cmd/greeter/registry.go"}; !slices.Equal(got, want) {
		t.Errorf("GeneratedFiles() = %q, want %q", got, want)
	}
}

func TestAPluginIsReadAsItWasWritten(t *testing.T) {
	folder := writePlugin(t, pluginFiles, pluginWithoutFiles())

	plugin, err := filelist.ReadPlugin(folder)
	if err != nil {
		t.Fatal(err)
	}

	if plugin.Manifest.ID != "hello" || plugin.Manifest.Version != "0.1.0" {
		t.Errorf("the plugin is %s %s, want hello 0.1.0", plugin.Manifest.ID, plugin.Manifest.Version)
	}
	if plugin.ProgramVersion != "1.4.0" || plugin.StoreChecksum != "0123" || plugin.Folder != folder {
		t.Errorf("ReadPlugin() = %+v, want the plugin as written and its folder", plugin)
	}
	if want := pluginWithoutFiles().Modules; !slices.Equal(plugin.Modules, want) {
		t.Errorf("Modules = %v, want %v", plugin.Modules, want)
	}
	wantArchives := map[string]string{"example.com/hello": filepath.Join(folder, "packages/example.com/hello.a")}
	if !maps.Equal(plugin.Archives, wantArchives) {
		t.Errorf("Archives = %v, want %v", plugin.Archives, wantArchives)
	}
	listText, err := os.ReadFile(filepath.Join(folder, "compiled-plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if want := checksumOf(string(listText)); plugin.Checksum != want {
		t.Errorf("Checksum = %q, want %q, the one of compiled-plugin.json", plugin.Checksum, want)
	}
}

func TestTheSameFilesGiveTheSameList(t *testing.T) {
	firstStore, err := filelist.ReadStore(writeStore(t, storeFiles))
	if err != nil {
		t.Fatal(err)
	}
	secondStore, err := filelist.ReadStore(writeStore(t, storeFiles))
	if err != nil {
		t.Fatal(err)
	}
	if firstStore.Checksum != secondStore.Checksum {
		t.Errorf("two stores of the same files have the checksums %s and %s", firstStore.Checksum, secondStore.Checksum)
	}
}

func TestReadStoreNamesADamagedFile(t *testing.T) {
	tests := map[string]func(t *testing.T, folder, file string){
		"changed": func(t *testing.T, folder, _ string) {
			replaceInFile(t, folder, "packages/fmt.a", "the", "The")
		},
		"missing": func(t *testing.T, _, file string) {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		},
		"a folder": func(t *testing.T, _, file string) {
			if err := errors.Join(os.Remove(file), os.Mkdir(file, 0o755)); err != nil {
				t.Fatal(err)
			}
		},
		"a symlink to the same content": func(t *testing.T, _, file string) {
			if err := errors.Join(os.Rename(file, file+".moved"), os.Symlink("fmt.a.moved", file)); err != nil {
				t.Fatal(err)
			}
		},
		"unreadable": func(t *testing.T, _, file string) {
			if os.Getuid() == 0 {
				t.Skip("root reads every file")
			}
			if err := os.Chmod(file, 0); err != nil {
				t.Fatal(err)
			}
		},
		"followed by another damaged file": func(t *testing.T, folder, file string) {
			if err := errors.Join(os.Remove(file), os.Remove(filepath.Join(folder, "tools", "link"))); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, damageFile := range tests {
		t.Run(name, func(t *testing.T) {
			folder := writeStore(t, storeFiles)
			damageFile(t, folder, filepath.Join(folder, "packages", "fmt.a"))

			_, err := filelist.ReadStore(folder)

			if !errors.Is(err, filelist.ErrFileDamaged) || !strings.Contains(err.Error(), "packages/fmt.a") {
				t.Errorf("ReadStore() = %v, want ErrFileDamaged with packages/fmt.a named", err)
			}
		})
	}
}

func TestReadStoreNamesADamagedList(t *testing.T) {
	tests := map[string]func(file string) error{
		"missing": os.Remove,
		"cut off": func(file string) error { return os.Truncate(file, 100) },
	}
	for name, damageFile := range tests {
		t.Run(name, func(t *testing.T) {
			folder := writeStore(t, storeFiles)
			if err := damageFile(filepath.Join(folder, "store.json")); err != nil {
				t.Fatal(err)
			}

			err := checkStore(folder)

			if !errors.Is(err, filelist.ErrFileDamaged) || !strings.Contains(err.Error(), "store.json") {
				t.Errorf("ReadStore() = %v, want ErrFileDamaged with store.json named", err)
			}
		})
	}
}

func TestReadPluginNamesADamagedFile(t *testing.T) {
	folder := writePlugin(t, pluginFiles, pluginWithoutFiles())
	replaceInFile(t, folder, "plugin.json", "Hello", "Goodbye")

	_, err := filelist.ReadPlugin(folder)

	if !errors.Is(err, filelist.ErrFileDamaged) || !strings.Contains(err.Error(), "plugin.json") {
		t.Errorf("ReadPlugin() = %v, want ErrFileDamaged with plugin.json named", err)
	}
}

func TestAFileIsReadOnlyByItsPathInTheFolder(t *testing.T) {
	for _, path := range []string{"source/../../outside", "source/../tools/link", "/etc/hostname", "source//main.go"} {
		t.Run(path, func(t *testing.T) {
			folder := writeStore(t, storeFiles)
			outsideFile := filepath.Join(filepath.Dir(folder), "outside")
			if err := os.WriteFile(outsideFile, []byte("the linker"), 0o644); err != nil {
				t.Fatal(err)
			}
			replaceInFile(t, folder, "store.json", `"source/cmd/greeter/main.go": "`+checksumOf("package main"),
				`"`+path+`": "`+checksumOf("the linker"))

			_, err := filelist.ReadStore(folder)

			if !errors.Is(err, filelist.ErrFileDamaged) || !strings.Contains(err.Error(), path) {
				t.Errorf("ReadStore() = %v, want ErrFileDamaged with %s named", err, path)
			}
		})
	}
}

func TestAFileBehindASymlinkedFolderIsNeverRead(t *testing.T) {
	folder := writeStore(t, storeFiles)
	toolsFolder := filepath.Join(folder, "tools")
	outsideFolder := filepath.Join(filepath.Dir(folder), "outside")
	if err := errors.Join(os.Rename(toolsFolder, outsideFolder), os.Symlink(outsideFolder, toolsFolder)); err != nil {
		t.Fatal(err)
	}

	_, err := filelist.ReadStore(folder)

	if !errors.Is(err, filelist.ErrFileDamaged) || !strings.Contains(err.Error(), "tools/compile") {
		t.Errorf("ReadStore() = %v, want ErrFileDamaged with tools/compile named", err)
	}
}

func TestAnUnusableListIsRejected(t *testing.T) {
	tests := map[string]struct {
		folder func(t *testing.T) string
		check  func(folder string) error
		want   string
	}{
		"a store of another format": {
			folder: func(t *testing.T) string {
				folder := writeStore(t, storeFiles)
				replaceInFile(t, folder, "store.json", `"format": 1`, `"format": 2`)
				return folder
			},
			check: checkStore, want: "store.json has the format 2, and this version reads the format 1",
		},
		"a plugin of another format": {
			folder: func(t *testing.T) string {
				folder := writePlugin(t, pluginFiles, pluginWithoutFiles())
				replaceInFile(t, folder, "compiled-plugin.json", `"format": 1`, `"format": 2`)
				return folder
			},
			check: checkPlugin, want: "compiled-plugin.json has the format 2, and this version reads the format 1",
		},
		"a store with no JSON in its list": {
			folder: func(t *testing.T) string {
				folder := writeStore(t, storeFiles)
				replaceInFile(t, folder, "store.json", "{", "[")
				return folder
			},
			check: checkStore, want: "store.json",
		},
		"a store with no linker": {
			folder: func(t *testing.T) string { return writeStore(t, filesWithoutEntry(storeFiles, "tools/link")) },
			check:  checkStore, want: "store.json names no tools/link",
		},
		"a store with no compiler": {
			folder: func(t *testing.T) string { return writeStore(t, filesWithoutEntry(storeFiles, "tools/compile")) },
			check:  checkStore, want: "store.json names no tools/compile",
		},
		"a plugin with no manifest": {
			folder: func(t *testing.T) string {
				return writePlugin(t, filesWithoutEntry(pluginFiles, "plugin.json"), pluginWithoutFiles())
			},
			check: checkPlugin, want: "compiled-plugin.json names no plugin.json",
		},
		"a package whose path would break a line": {
			folder: func(t *testing.T) string {
				return writeStore(t, filesWithEntry(storeFiles, "packages/a=b.a", "a package"))
			},
			check: checkStore, want: `"packages/a=b.a" is no path of a package`,
		},
		"a store whose list is a symlink": {
			folder: func(t *testing.T) string {
				folder := writeStore(t, storeFiles)
				file := filepath.Join(folder, "store.json")
				if err := errors.Join(os.Rename(file, file+".moved"), os.Symlink("store.json.moved", file)); err != nil {
					t.Fatal(err)
				}
				return folder
			},
			check: checkStore, want: "store.json: it is not a regular file",
		},
		"a manifest that names code the plugin does not hold": {
			folder: func(t *testing.T) string {
				manifest := strings.Replace(pluginFiles["plugin.json"], "example.com/hello", "example.com/other", 1)
				return writePlugin(t, filesWithEntry(pluginFiles, "plugin.json", manifest), pluginWithoutFiles())
			},
			check: checkPlugin, want: `compiled-plugin.json names no package "example.com/other"`,
		},
		"a manifest that names no code": {
			folder: func(t *testing.T) string {
				manifest := `{"id": "hello", "name": "Hello", "version": "0.1.0", "frontend": "@example/hello"}`
				return writePlugin(t, filesWithEntry(pluginFiles, "plugin.json", manifest), pluginWithoutFiles())
			},
			check: checkPlugin, want: `compiled-plugin.json names no package ""`,
		},
		"a manifest with no name": {
			folder: func(t *testing.T) string {
				return writePlugin(t, filesWithEntry(pluginFiles, "plugin.json", `{"id": "hello"}`), pluginWithoutFiles())
			},
			check: checkPlugin, want: "plugin.json: name is required",
		},
		"a manifest whose version would break a line": {
			folder: func(t *testing.T) string {
				manifest := `{"id": "hello", "name": "Hello", "version": "0.1.0 or so", "backend": "example.com/hello"}`
				return writePlugin(t, filesWithEntry(pluginFiles, "plugin.json", manifest), pluginWithoutFiles())
			},
			check: checkPlugin, want: `"0.1.0 or so" is no version`,
		},
		"a store whose version would break a line": {
			folder: func(t *testing.T) string {
				folder := writeStore(t, storeFiles)
				replaceInFile(t, folder, "store.json", `"1.4.0"`, `"1.4.0\nplugin feed"`)
				return folder
			},
			check: checkStore, want: `"1.4.0\nplugin feed" is no version`,
		},
		"a module that would add a line to the build info": {
			folder: func(t *testing.T) string {
				plugin := pluginWithoutFiles()
				plugin.Modules[0].Version = "v0.1.0\nbuild\t-tags=x"
				return writePlugin(t, pluginFiles, plugin)
			},
			check: checkPlugin, want: "is no module",
		},
		"a module whose sum would add a line to the build info": {
			folder: func(t *testing.T) string {
				plugin := pluginWithoutFiles()
				plugin.Modules[0].Sum += "\nbuild\t-tags=x"
				return writePlugin(t, pluginFiles, plugin)
			},
			check: checkPlugin, want: "is no module",
		},
		"a module whose path holds a control character": {
			folder: func(t *testing.T) string {
				plugin := pluginWithoutFiles()
				plugin.Modules[0].Path = "example.com/hello\x1b[2J"
				return writePlugin(t, pluginFiles, plugin)
			},
			check: checkPlugin, want: "is no module",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := tc.check(tc.folder(t))

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("the check answered %v, want an error with %q", err, tc.want)
			}
		})
	}
}

// checkStore returns why ReadStore rejects the store in folder.
func checkStore(folder string) error {
	_, err := filelist.ReadStore(folder)
	return err
}

// checkPlugin returns why ReadPlugin rejects the compiled plugin in folder.
func checkPlugin(folder string) error {
	_, err := filelist.ReadPlugin(folder)
	return err
}

func TestAFolderWithNoListIsNoStoreAndNoPlugin(t *testing.T) {
	emptyFolder := t.TempDir()
	for _, folder := range []string{emptyFolder, filepath.Join(emptyFolder, "missing")} {
		if err := checkStore(folder); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ReadStore(%q) = %v, want %v", folder, err, fs.ErrNotExist)
		}
		if err := checkPlugin(folder); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ReadPlugin(%q) = %v, want %v", folder, err, fs.ErrNotExist)
		}
	}
}

func TestAFileIsNoStoreAndNoPlugin(t *testing.T) {
	file := filepath.Join(t.TempDir(), "store.json")
	if err := os.WriteFile(file, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{checkStore(file), checkPlugin(file)} {
		if err == nil || !strings.Contains(err.Error(), file) {
			t.Errorf("a file was read as a folder with %v, want an error with %s named", err, file)
		}
	}
}

func TestAWriterTakesOnlyANewFolder(t *testing.T) {
	folder := t.TempDir()
	olderFile := filepath.Join(folder, "older")
	if err := os.WriteFile(olderFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := filelist.NewWriter(folder); !errors.Is(err, fs.ErrExist) {
		t.Errorf("NewWriter() = %v, want %v", err, fs.ErrExist)
	}
	if _, err := os.Stat(olderFile); err != nil {
		t.Errorf("the file of the older folder is gone: %v", err)
	}
}

func TestAWriterThatFailedLeavesNoFolder(t *testing.T) {
	errDiskFull := errors.New("the disk is full")
	tests := map[string]struct {
		writeFiles func(writer *filelist.Writer)
		wantErr    error
	}{
		"the file fails": {
			writeFiles: func(writer *filelist.Writer) {
				writer.WriteFile("packages/fmt.a", func(string) error { return errDiskFull })
			},
			wantErr: errDiskFull,
		},
		"the file was never written": {
			writeFiles: func(writer *filelist.Writer) {
				writer.WriteFile("packages/fmt.a", func(string) error { return nil })
			},
			wantErr: fs.ErrNotExist,
		},
		"the copied file is missing": {
			writeFiles: func(writer *filelist.Writer) {
				writer.Copy("packages/fmt.a", filepath.Join(t.TempDir(), "missing"), 0o644)
			},
			wantErr: fs.ErrNotExist,
		},
		"a file stands where its folder should": {
			writeFiles: func(writer *filelist.Writer) {
				writer.WriteFile("packages", textWriter("a file"))
				writer.WriteFile("packages/fmt.a", textWriter("the package fmt"))
			},
			wantErr: syscall.ENOTDIR,
		},
		"a failure before it": {
			writeFiles: func(writer *filelist.Writer) {
				writer.WriteFile("packages/fmt.a", func(string) error { return errDiskFull })
				writer.WriteFile("packages/io.a", textWriter("the package io"))
			},
			wantErr: errDiskFull,
		},
		"the list has no room": {
			writeFiles: func(writer *filelist.Writer) { writer.WriteFile("store.json/x", textWriter("a file")) },
			wantErr:    syscall.EISDIR,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			writer, folder := newWriter(t, nil)
			tc.writeFiles(writer)

			err := writer.FinishStore(storeWithoutFiles())

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("FinishStore() = %v, want %v", err, tc.wantErr)
			}
			if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the folder is still there: %v", err)
			}
		})
	}
}

func TestAWriterCopiesAFileWithTheAskedMode(t *testing.T) {
	sourceFile := filepath.Join(t.TempDir(), "compile")
	if err := os.WriteFile(sourceFile, []byte("the compiler"), 0o444); err != nil {
		t.Fatal(err)
	}
	modes := map[string]fs.FileMode{"tools/compile": 0o700, "tools/link": 0o600}
	writer, folder := newWriter(t, nil)
	for path, mode := range modes {
		writer.Copy(path, sourceFile, mode)
	}
	if err := writer.FinishStore(storeWithoutFiles()); err != nil {
		t.Fatal(err)
	}

	for path, mode := range modes {
		file := filepath.Join(folder, filepath.FromSlash(path))
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "the compiler" || info.Mode().Perm() != mode {
			t.Errorf("%s holds %q with the mode %v, want a copy with the mode %v", path, data, info.Mode(), mode)
		}
	}
	if err := checkStore(folder); err != nil {
		t.Errorf("the store with the copies is rejected: %v", err)
	}
}

func TestACopiedToolRunsWhileOtherProcessesStart(t *testing.T) {
	sourceFile := filepath.Join(t.TempDir(), "tool")
	if err := textWriter("#!/bin/sh\nexit 0\n" + strings.Repeat("\n", 1<<18))(sourceFile); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		go func() {
			for t.Context().Err() == nil {
				_ = exec.Command("true").Run()
			}
		}()
	}
	writer, folder := newWriter(t, nil)

	for i := range 50 {
		path := "tools/" + strconv.Itoa(i)
		writer.Copy(path, sourceFile, 0o755)
		if err := exec.Command(filepath.Join(folder, path)).Run(); err != nil {
			t.Fatalf("the copy %s does not run: %v", path, err)
		}
	}
}
