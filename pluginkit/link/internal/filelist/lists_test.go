// SPDX-License-Identifier: Apache-2.0

package filelist_test

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
)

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

// checkErrorMentions reports a failure when err does not hold text.
func checkErrorMentions(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Errorf("the error is %v, want %q in it", err, text)
	}
}

func TestAStoreWithAListThatDoesNotFitIsRejected(t *testing.T) {
	for name, tc := range map[string]struct{ oldText, newText, want string }{
		"another format": {
			oldText: `"format": 1`, newText: `"format": 2`,
			want: "store.json has the format 2, and this version reads the format 1",
		},
		"no JSON": {oldText: "{", newText: "[", want: "store.json"},
		"a version that would break a line": {
			oldText: `"1.4.0"`, newText: `"1.4.0\nplugin feed"`, want: `"1.4.0\nplugin feed" is no version`,
		},
		"a wiring that leaves the source of the program": {
			oldText: `"cmd/greeter/plugins_gen.go"`, newText: `"../../plugins_gen.go"`,
			want: `store.json: the path "../../plugins_gen.go" of the wiring`,
		},
		"a Go file outside the source of the program": {
			oldText: `"main.go"`, newText: `"../../../tools/link"`,
			want: "store.json: the main package needs source/../tools/link",
		},
		"a setting that has the compiler write a file": {
			oldText: `"GOOS"`, newText: `"GOSSADIR"`, want: "store.json: the build setting GOSSADIR=linux",
		},
	} {
		t.Run(name, func(t *testing.T) {
			folder := writeStore(t, storeFiles)
			replaceInFile(t, filepath.Join(folder, "store.json"), tc.oldText, tc.newText)

			checkErrorMentions(t, checkStore(folder), tc.want)
		})
	}
}

func TestAStoreWithFilesThatDoNotFitIsRejected(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"no linker": {files: filesWithoutEntry(storeFiles, "tools/link"), want: "store.json names no tools/link"},
		"no compiler": {
			files: filesWithoutEntry(storeFiles, "tools/compile"), want: "store.json names no tools/compile",
		},
		"a package whose path would break a line": {
			files: filesWithEntry(storeFiles, "packages/a=b.a", "a package"),
			want:  `"packages/a=b.a" is no path of a package`,
		},
		"no Go file of the main package": {
			files: filesWithoutEntry(storeFiles, "source/cmd/greeter/main.go"),
			want:  "store.json: the main package needs source/cmd/greeter/main.go",
		},
		"no embedded file of the main package": {
			files: filesWithoutEntry(storeFiles, "source/cmd/greeter/plugins_index.json"),
			want:  "store.json: the main package needs source/cmd/greeter/plugins_index.json",
		},
	} {
		t.Run(name, func(t *testing.T) {
			checkErrorMentions(t, checkStore(writeStore(t, tc.files)), tc.want)
		})
	}
}

func TestAStoreKeepsTheSettingsOfItsPlatform(t *testing.T) {
	store := storeWithoutFiles()
	store.BuildInfo.Settings = []debug.BuildSetting{
		{Key: "-tags", Value: "embedweb"}, {Key: "GOARCH", Value: "ppc64le"}, {Key: "GOOS", Value: "linux"},
		{Key: "GOPPC64", Value: "power9"},
	}
	writer, folder := newWriter(t, storeFiles)
	if err := writer.FinishStore(store); err != nil {
		t.Fatal(err)
	}

	if settings := readStore(t, folder).BuildInfo.Settings; !slices.Equal(settings, store.BuildInfo.Settings) {
		t.Errorf("the settings are %v, want %v", settings, store.BuildInfo.Settings)
	}
}

func TestArchEnvKeyIsTheOneTheGoCommandRecords(t *testing.T) {
	for goarch, want := range map[string]string{
		"386": "GO386", "amd64": "GOAMD64", "arm": "GOARM", "arm64": "GOARM64", "mips": "GOMIPS", "mipsle": "GOMIPS",
		"mips64": "GOMIPS64", "mips64le": "GOMIPS64", "ppc64": "GOPPC64", "ppc64le": "GOPPC64", "riscv64": "GORISCV64",
	} {
		if got := filelist.ArchEnvKey(goarch); got != want {
			t.Errorf("ArchEnvKey(%s) = %s, want %s", goarch, got, want)
		}
	}
}

func TestAStoreWhoseListIsASymlinkIsRejected(t *testing.T) {
	folder := writeStore(t, storeFiles)
	file := filepath.Join(folder, "store.json")
	if err := errors.Join(os.Rename(file, file+".moved"), os.Symlink("store.json.moved", file)); err != nil {
		t.Fatal(err)
	}

	checkErrorMentions(t, checkStore(folder), "store.json: it is not a regular file")
}

func TestAPluginOfAnotherFormatIsRejected(t *testing.T) {
	folder := writePlugin(t, pluginFiles, pluginWithoutFiles())
	replaceInFile(t, filepath.Join(folder, "compiled-plugin.json"), `"format": 1`, `"format": 2`)

	want := "compiled-plugin.json has the format 2, and this version reads the format 1"
	checkErrorMentions(t, checkPlugin(folder), want)
}

func TestAPluginWithNoManifestIsRejected(t *testing.T) {
	folder := writePlugin(t, filesWithoutEntry(pluginFiles, "plugin.json"), pluginWithoutFiles())

	checkErrorMentions(t, checkPlugin(folder), "compiled-plugin.json names no plugin.json")
}

func TestAPluginWithAManifestThatDoesNotFitIsRejected(t *testing.T) {
	for name, tc := range map[string]struct{ manifest, want string }{
		"it names code the plugin does not hold": {
			manifest: strings.Replace(pluginFiles["plugin.json"], "example.com/hello", "example.com/other", 1),
			want:     `compiled-plugin.json names no package "example.com/other"`,
		},
		"it names no code": {
			manifest: `{"id": "hello", "name": "Hello", "version": "0.1.0", "frontend": "@example/hello"}`,
			want:     `compiled-plugin.json names no package ""`,
		},
		"it has no name": {manifest: `{"id": "hello"}`, want: "plugin.json: name is required"},
		"its version would break a line": {
			manifest: `{"id": "hello", "name": "Hello", "version": "0.1.0 or so", "backend": "example.com/hello"}`,
			want:     `"0.1.0 or so" is no version`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			folder := writePlugin(t, filesWithEntry(pluginFiles, "plugin.json", tc.manifest), pluginWithoutFiles())

			checkErrorMentions(t, checkPlugin(folder), tc.want)
		})
	}
}

func TestAPluginWithAModuleThatDoesNotFitIsRejected(t *testing.T) {
	for name, change := range map[string]func(module *filelist.Module){
		"its version would add a line to the build info": func(module *filelist.Module) {
			module.Version = "v0.1.0\nbuild\t-tags=x"
		},
		"its sum would add a line to the build info": func(module *filelist.Module) { module.Sum += "\nbuild\t-tags=x" },
		"its path holds a control character": func(module *filelist.Module) {
			module.Path = "example.com/hello\x1b[2J"
		},
	} {
		t.Run(name, func(t *testing.T) {
			plugin := pluginWithoutFiles()
			change(&plugin.Modules[0])

			checkErrorMentions(t, checkPlugin(writePlugin(t, pluginFiles, plugin)), "is no module")
		})
	}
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

	checkErrorMentions(t, checkStore(file), file)
	checkErrorMentions(t, checkPlugin(file), file)
}
