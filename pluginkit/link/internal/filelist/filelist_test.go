// SPDX-License-Identifier: Apache-2.0

package filelist_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/wire"
)

// storeFiles are the files of a small store, by slash path.
var storeFiles = map[string]string{
	"tools/compile":                         "the compiler",
	"tools/link":                            "the linker",
	"packages/fmt.a":                        "the package fmt",
	"packages/example.com/words.a":          "the package words",
	"source/cmd/greeter/main.go":            "package main",
	"source/cmd/greeter/plugins_index.json": "[]",
	"source/plugins/hi/plugin.json":         "{}",
	"packages/vendor/golang.org/x.a":        "a package of the standard library",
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
			SDKImport: "example.com/greeter/sdk", GoWiringPath: "cmd/greeter/plugins_gen.go", TSWiringPath: "../unused.ts",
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

// readStore returns the store in folder.
func readStore(t *testing.T, folder string) *filelist.Store {
	t.Helper()
	store, err := filelist.ReadStore(folder)
	if err != nil {
		t.Fatal(err)
	}
	return store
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

// checksumOf returns the SHA-256 of text in hex.
func checksumOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// readText returns what file holds.
func readText(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// replaceInFile replaces the first oldText in file with newText.
func replaceInFile(t *testing.T, file, oldText, newText string) {
	t.Helper()
	text := readText(t, file)
	if !strings.Contains(text, oldText) {
		t.Fatalf("%s holds no %q: %s", file, oldText, text)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(text, oldText, newText, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAStoreIsReadAsItWasWritten(t *testing.T) {
	folder := writeStore(t, storeFiles)

	store := readStore(t, folder)

	got, want := *store, storeWithoutFiles()
	got.List = filelist.List{}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadStore() = %+v, want %+v", got, want)
	}
	if store.Folder != folder || store.Platform() != "linux/amd64" {
		t.Errorf("the store is in %q for %s, want %q for linux/amd64", store.Folder, store.Platform(), folder)
	}
	if want := checksumOf(readText(t, filepath.Join(folder, "store.json"))); store.Checksum != want {
		t.Errorf("Checksum = %q, want %q, the one of store.json", store.Checksum, want)
	}
	if value := store.Setting("-tags"); value != "" {
		t.Errorf("Setting(-tags) = %q, want nothing, for the program was built with no tags", value)
	}
}

func TestAStoreNamesTheArchiveOfEachPackage(t *testing.T) {
	folder := writeStore(t, storeFiles)

	store := readStore(t, folder)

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
			store := readStore(t, path)

			if want := filepath.Join(folder, "packages/fmt.a"); store.Folder != folder || store.Archives["fmt"] != want {
				t.Errorf("the store is in %q and fmt in %q, want %q and %q", store.Folder, store.Archives["fmt"], folder, want)
			}
		})
	}
}

func TestAPluginIsReadAsItWasWritten(t *testing.T) {
	folder := writePlugin(t, pluginFiles, pluginWithoutFiles())

	plugin, err := filelist.ReadPlugin(folder)
	if err != nil {
		t.Fatal(err)
	}

	got, want := *plugin, pluginWithoutFiles()
	got.List = filelist.List{}
	want.Manifest = wire.Manifest{ID: "hello", Name: "Hello", Version: "0.1.0", Backend: "example.com/hello"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadPlugin() = %+v, want %+v", got, want)
	}
	if plugin.Folder != folder {
		t.Errorf("the plugin is in %q, want %q", plugin.Folder, folder)
	}
	wantArchives := map[string]string{"example.com/hello": filepath.Join(folder, "packages/example.com/hello.a")}
	if !maps.Equal(plugin.Archives, wantArchives) {
		t.Errorf("Archives = %v, want %v", plugin.Archives, wantArchives)
	}
	if want := checksumOf(readText(t, filepath.Join(folder, "compiled-plugin.json"))); plugin.Checksum != want {
		t.Errorf("Checksum = %q, want %q, the one of compiled-plugin.json", plugin.Checksum, want)
	}
}

func TestTheSameFilesGiveTheSameList(t *testing.T) {
	firstStore, secondStore := readStore(t, writeStore(t, storeFiles)), readStore(t, writeStore(t, storeFiles))

	if firstStore.Checksum != secondStore.Checksum {
		t.Errorf("two stores of the same files have the checksums %s and %s", firstStore.Checksum, secondStore.Checksum)
	}
}

// checkDamageError reports a failure when err is no ErrFileDamaged that names path.
func checkDamageError(t *testing.T, err error, path string) {
	t.Helper()
	if !errors.Is(err, filelist.ErrFileDamaged) || !strings.Contains(err.Error(), path) {
		t.Errorf("the error is %v, want %v with %s named", err, filelist.ErrFileDamaged, path)
	}
}

func TestReadStoreNamesADamagedFile(t *testing.T) {
	tests := map[string]func(folder, file string) error{
		"changed":  func(_, file string) error { return os.WriteFile(file, []byte("The package fmt"), 0o644) },
		"missing":  func(_, file string) error { return os.Remove(file) },
		"a folder": func(_, file string) error { return errors.Join(os.Remove(file), os.Mkdir(file, 0o755)) },
		"a symlink to the same content": func(_, file string) error {
			return errors.Join(os.Rename(file, file+".moved"), os.Symlink("fmt.a.moved", file))
		},
		"followed by another damaged file": func(folder, file string) error {
			return errors.Join(os.Remove(file), os.Remove(filepath.Join(folder, "tools", "link")))
		},
	}
	for name, damageFile := range tests {
		t.Run(name, func(t *testing.T) {
			folder := writeStore(t, storeFiles)
			if err := damageFile(folder, filepath.Join(folder, "packages", "fmt.a")); err != nil {
				t.Fatal(err)
			}

			checkDamageError(t, checkStore(folder), "packages/fmt.a")
		})
	}
}

func TestReadStoreNamesAnUnreadableFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	folder := writeStore(t, storeFiles)
	if err := os.Chmod(filepath.Join(folder, "packages", "fmt.a"), 0); err != nil {
		t.Fatal(err)
	}

	checkDamageError(t, checkStore(folder), "packages/fmt.a")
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

			checkDamageError(t, checkStore(folder), "store.json")
		})
	}
}

func TestReadPluginNamesADamagedFile(t *testing.T) {
	folder := writePlugin(t, pluginFiles, pluginWithoutFiles())
	replaceInFile(t, filepath.Join(folder, "plugin.json"), "Hello", "Goodbye")

	checkDamageError(t, checkPlugin(folder), "plugin.json")
}

func TestCheckFilesNamesAFileThatChangedSinceItsListWasRead(t *testing.T) {
	store := readStore(t, writeStore(t, storeFiles))
	if err := store.CheckFiles(t.Context()); err != nil {
		t.Fatal(err)
	}
	replaceInFile(t, filepath.Join(store.Folder, "tools", "link"), "the", "another")

	checkDamageError(t, store.CheckFiles(t.Context()), "tools/link")
}

func TestCheckFilesNamesAListThatChangedSinceItWasRead(t *testing.T) {
	store := readStore(t, writeStore(t, storeFiles))
	listFile := filepath.Join(store.Folder, "store.json")
	replaceInFile(t, listFile, "{", "{ ")

	checkDamageError(t, store.CheckFiles(t.Context()), "store.json")

	if err := os.Remove(listFile); err != nil {
		t.Fatal(err)
	}
	checkDamageError(t, store.CheckFiles(t.Context()), "store.json")
}

func TestAStoppedCheckAnswersTheReasonOfTheStopAtOnce(t *testing.T) {
	errStop := errors.New("the administrator stopped it")
	for name, changeStore := range map[string]func(store *filelist.Store) error{
		"before a file of a terabyte": func(store *filelist.Store) error {
			return os.Truncate(store.Archives["example.com/words"], 1<<40)
		},
		"before the list": func(store *filelist.Store) error {
			store.FileChecksums = nil
			return nil
		},
		"in a folder that is gone": func(store *filelist.Store) error { return os.RemoveAll(store.Folder) },
	} {
		t.Run(name, func(t *testing.T) {
			store := readStore(t, writeStore(t, storeFiles))
			if err := changeStore(store); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancelCause(t.Context())
			cancel(errStop)
			result := make(chan error, 1)

			go func() { result <- store.CheckFiles(ctx) }()

			select {
			case err := <-result:
				if !errors.Is(err, errStop) || errors.Is(err, filelist.ErrFileDamaged) {
					t.Errorf("CheckFiles() = %v, want %v alone", err, errStop)
				}
			case <-time.After(10 * time.Second):
				t.Error("CheckFiles() still reads a file 10 seconds after the stop")
			}
		})
	}
}

func TestCheckFilesNamesAFolderThatIsGone(t *testing.T) {
	store := readStore(t, writeStore(t, storeFiles))
	if err := os.RemoveAll(store.Folder); err != nil {
		t.Fatal(err)
	}

	err := store.CheckFiles(t.Context())

	checkDamageError(t, err, store.Folder)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("CheckFiles() = %v, want %v in it", err, fs.ErrNotExist)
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
			replaceInFile(t, filepath.Join(folder, "store.json"),
				`"source/cmd/greeter/main.go": "`+checksumOf("package main"), `"`+path+`": "`+checksumOf("the linker"))

			checkDamageError(t, checkStore(folder), path)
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

	checkDamageError(t, checkStore(folder), "tools/compile")
}
