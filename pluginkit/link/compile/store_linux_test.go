// SPDX-License-Identifier: Apache-2.0

package compile_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/compile"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/linktest"
)

func TestMain(m *testing.M) {
	os.Exit(linktest.Run(m.Run))
}

// newStoreSource returns what the store of greeter 1.4.0 is made from.
func newStoreSource(t *testing.T) compile.StoreSource {
	t.Helper()
	source, err := linktest.NewStoreSource(t.TempDir(), "1.4.0")
	if err != nil {
		t.Fatal(err)
	}
	return source
}

// writeStore writes the store of source into a new folder and returns it.
func writeStore(t *testing.T, source compile.StoreSource) *filelist.Store {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "store")
	if err := compile.WriteStore(t.Context(), source, folder); err != nil {
		t.Fatal(err)
	}
	store, err := filelist.ReadStore(folder)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestAStoreHoldsThePackagesOfTheProgramAndThoseForPlugins(t *testing.T) {
	t.Parallel()
	store := writeStore(t, newStoreSource(t))

	for _, importPath := range []string{
		"fmt", "embed", "strings", "example.com/words", "example.com/greeter/sdk", "example.com/greeter/plugins/welcome",
	} {
		if store.Archives[importPath] == "" {
			t.Errorf("the store holds no package %s", importPath)
		}
	}
	for _, importPath := range []string{"example.com/greeter/cmd/greeter", "unsafe"} {
		if archive := store.Archives[importPath]; archive != "" {
			t.Errorf("the store holds %s for %s, which no package can import or no file holds", archive, importPath)
		}
	}
	for _, tool := range []string{"compile", "link"} {
		info, err := os.Stat(filepath.Join(store.Folder, "tools", tool))
		if err != nil || info.Mode()&0o100 == 0 {
			t.Errorf("the tool %s answers %v, %v, want a file that runs", tool, info, err)
		}
	}
}

func TestAStoreLeavesOutThePackagesOfGoThatAreNotForPlugins(t *testing.T) {
	t.Parallel()
	source := newStoreSource(t)
	source.ExtraPackages = append(source.ExtraPackages, "crypto/ecdsa", "runtime/race", "testing/...")
	store := writeStore(t, source)

	for _, importPath := range []string{
		"crypto/ecdsa", "vendor/golang.org/x/crypto/cryptobyte", "crypto/internal/fips140/nistec/fiat",
		"testing/iotest", "internal/sysinfo",
	} {
		if store.Archives[importPath] == "" {
			t.Errorf("the store holds no package %s, which is for plugins or for a package it holds", importPath)
		}
	}
	for _, importPath := range []string{
		"runtime/race", "runtime/race/internal/amd64v1", "testing/internal/testdeps", "internal/fuzz",
	} {
		if archive := store.Archives[importPath]; archive != "" {
			t.Errorf("the store holds %s for %s, which neither the program nor a plugin needs", archive, importPath)
		}
	}
}

func TestAStoreHoldsWhatALinkCompilesAgain(t *testing.T) {
	t.Parallel()
	store := writeStore(t, newStoreSource(t))

	var sources []string
	for path := range store.FileChecksums {
		if strings.HasPrefix(path, filelist.SourceFolder) {
			sources = append(sources, path)
		}
	}
	slices.Sort(sources)
	wantSources := []string{
		"source/cmd/greeter/main.go", "source/cmd/greeter/plugins_gen.go", "source/cmd/greeter/plugins_index.json",
		"source/plugins/welcome/plugin.json",
	}
	if !slices.Equal(sources, wantSources) {
		t.Errorf("the store holds the sources %q, want %q", sources, wantSources)
	}
	wantMain := filelist.MainPackage{
		LanguageVersion: "go1.27", GoFiles: []string{"main.go", "plugins_gen.go"},
		EmbedFilesByPattern: map[string][]string{"plugins_index.json": {"plugins_index.json"}},
	}
	if !reflect.DeepEqual(store.Main, wantMain) {
		t.Errorf("Main = %+v, want %+v", store.Main, wantMain)
	}
	wantWiring := linktest.GreeterWiring()
	wantWiring.Roots, wantWiring.TSWiringPath = []string{"plugins"}, "../unused.ts"
	if !reflect.DeepEqual(store.Wiring, wantWiring) {
		t.Errorf("Wiring = %+v, want %+v", store.Wiring, wantWiring)
	}
}

func TestAStoreNamesItsProgram(t *testing.T) {
	t.Parallel()
	store := writeStore(t, newStoreSource(t))

	got := []string{store.Version, store.Commit, store.BuildInfo.Path, store.Setting("-gcflags")}
	want := []string{"1.4.0", "0123abcd", "example.com/greeter/cmd/greeter", "all=-dwarf=false"}
	if !slices.Equal(got, want) {
		t.Errorf("the store names %q, want %q", got, want)
	}
	if want := []string{"main.buildName", "main.commit"}; !slices.Equal(store.VariableNames, want) {
		t.Errorf("the store names the variables %q, want %q", store.VariableNames, want)
	}
}

func TestTheSameSourceGivesTheSameStore(t *testing.T) {
	t.Parallel()
	source := newStoreSource(t)

	firstStore, secondStore := writeStore(t, source), writeStore(t, source)

	if firstStore.Checksum != secondStore.Checksum {
		t.Errorf("two stores of one source have the checksums %s and %s", firstStore.Checksum, secondStore.Checksum)
	}
}

func TestTheSettingsOfTheMachineChangeNoStore(t *testing.T) {
	source := newStoreSource(t)
	source.ExtraPackages = append(source.ExtraPackages, "crypto/sha256", "os/user")
	t.Setenv("CGO_ENABLED", "0")
	want := writeStore(t, source).Checksum
	setMachineGoSettings(t)

	if got := writeStore(t, source).Checksum; got != want {
		t.Errorf("the store has the checksum %s, want %s as on a machine that sets nothing", got, want)
	}
}

// checkErrorMentions reports a failure for each of texts that err does not hold.
func checkErrorMentions(t *testing.T, err error, texts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("there is no error, want one with %q", texts)
	}
	for _, text := range texts {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("the error is %v, want %q in it", err, text)
		}
	}
}

// rejectedStore is the store of greeter 1.4.0 after change changed its source, and what its error holds.
type rejectedStore struct {
	change func(t *testing.T, source *compile.StoreSource)
	want   []string
}

// checkStoresAreRejected checks that WriteStore rejects each of stores and leaves no folder.
func checkStoresAreRejected(t *testing.T, stores map[string]rejectedStore) {
	t.Helper()
	for name, tc := range stores {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := newStoreSource(t)
			tc.change(t, &source)
			folder := filepath.Join(t.TempDir(), "store")

			err := compile.WriteStore(t.Context(), source, folder)

			checkErrorMentions(t, err, append(tc.want, "compile: ")...)
			if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the folder of the store answers %v, want %v", err, fs.ErrNotExist)
			}
		})
	}
}

func TestAStoreNeedsItsProgramAndItsSource(t *testing.T) {
	t.Parallel()
	checkStoresAreRejected(t, map[string]rejectedStore{
		"no program": {
			change: func(_ *testing.T, source *compile.StoreSource) { source.ProgramFile += ".missing" },
			want:   []string{"greeter.missing"},
		},
		"no source": {
			change: func(_ *testing.T, source *compile.StoreSource) { source.ModuleFolder += ".missing" },
			want:   []string{"source.missing"},
		},
		"only a folder of the source": {
			change: func(_ *testing.T, source *compile.StoreSource) {
				source.ModuleFolder = filepath.Join(source.ModuleFolder, "cmd")
			},
			want: []string{"cmd/go.mod"},
		},
	})
}

func TestAProgramALinkCannotRepeatHasNoStore(t *testing.T) {
	t.Parallel()
	checkStoresAreRejected(t, map[string]rejectedStore{
		"a program with debug information": {
			change: func(t *testing.T, source *compile.StoreSource) {
				rebuildProgram(t, *source, "-trimpath", "-buildvcs=false")
			},
			want: []string{"-gcflags", "all=-dwarf=false"},
		},
		"a program that counts what its tests cover": {
			change: func(t *testing.T, source *compile.StoreSource) {
				rebuildProgram(t, *source, append(slices.Clone(linktest.ReleaseFlags), "-cover")...)
			},
			want: []string{"-cover=true"},
		},
		"a program that needs a library of the machine": {
			change: func(t *testing.T, source *compile.StoreSource) {
				file := filepath.Join(source.ModuleFolder, "plugins", "welcome", "library.go")
				text := linktest.SourceNeedingSystemLibrary("welcome", "libexample.so.1")
				if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				rebuildProgram(t, *source, linktest.ReleaseFlags...)
			},
			want: []string{"the program needs the loader", "libexample.so.1"},
		},
	})
}

func TestAStoreOfAnotherProgramIsRejected(t *testing.T) {
	t.Parallel()
	checkStoresAreRejected(t, map[string]rejectedStore{
		"a program with an unlisted variable": {
			change: func(_ *testing.T, source *compile.StoreSource) { source.Variables = source.Variables[:1] },
			want:   []string{"greeter", "-buildid=", "Variables"},
		},
		"a variable with another value than the release gave it": {
			change: func(_ *testing.T, source *compile.StoreSource) { source.Variables[0].Value = "another build" },
			want:   []string{"greeter", "each variable it set and its value"},
		},
		"a wiring that gives another list of plugins": {
			change: func(_ *testing.T, source *compile.StoreSource) { source.Wiring.License = "MIT" },
			want:   []string{"plugins_gen.go", "from the wiring in the store"},
		},
		"variables in another order than the release gave them": {
			change: func(_ *testing.T, source *compile.StoreSource) { slices.Reverse(source.Variables) },
			want:   []string{"greeter", "Variables", "order"},
		},
		"a version with a v in front": {
			change: func(_ *testing.T, source *compile.StoreSource) { source.Version = "v1.4.0" },
			want:   []string{`"v1.4.0"`},
		},
	})
}

func TestAStoreOfPackagesTheProgramDoesNotHoldIsRejected(t *testing.T) {
	t.Parallel()
	checkStoresAreRejected(t, map[string]rejectedStore{
		"a source with another version of a library": {
			change: func(t *testing.T, source *compile.StoreSource) {
				runGo(t, source.ModuleFolder, "get", "example.com/words@v0.3.0")
			},
			want: []string{"example.com/words", "v0.2.0", "v0.3.0"},
		},
		"packages of a module the program does not hold": {
			change: func(t *testing.T, source *compile.StoreSource) {
				runGo(t, source.ModuleFolder, "get", "example.com/verses@v0.2.0")
				source.ExtraPackages = append(source.ExtraPackages, "example.com/verses")
			},
			want: []string{"example.com/verses", "v0.2.0"},
		},
		"packages that do not exist": {
			change: func(_ *testing.T, source *compile.StoreSource) {
				source.ExtraPackages = []string{"example.com/nothing"}
			},
			want: []string{"go list", "example.com/nothing"},
		},
	})
}

func TestAStoreWithAWiringThatDoesNotFitIsRejected(t *testing.T) {
	t.Parallel()
	checkStoresAreRejected(t, map[string]rejectedStore{
		"a registry of plugins in a package of its own": {
			change: func(_ *testing.T, source *compile.StoreSource) {
				source.Wiring.GoRegistryPath, source.Wiring.GoRegistryPackage = "registry/registry.go", "registry"
			},
			want: []string{"registry/registry.go is not in the main package"},
		},
		"a list of plugins outside the main package": {
			change: func(_ *testing.T, source *compile.StoreSource) { source.Wiring.GoWiringPath = "sdk/plugins_gen.go" },
			want:   []string{"sdk/plugins_gen.go is not in the main package"},
		},
		"an index of plugins the main package does not embed": {
			change: func(_ *testing.T, source *compile.StoreSource) { source.Wiring.ManifestIndexPath = "index.json" },
			want:   []string{"index.json is not in the main package"},
		},
		"a plugin under a reserved id": {
			change: func(_ *testing.T, source *compile.StoreSource) { source.Wiring.Reserved = []string{"welcome"} },
			want:   []string{"welcome", "reserved"},
		},
	})
}

// rebuildProgram builds the program of source again with flags.
func rebuildProgram(t *testing.T, source compile.StoreSource, flags ...string) {
	t.Helper()
	if err := linktest.BuildGreeter(source.ModuleFolder, source.ProgramFile, flags...); err != nil {
		t.Fatal(err)
	}
}

// runGo has the go command do what args say in folder.
func runGo(t *testing.T, folder string, args ...string) {
	t.Helper()
	if err := linktest.RunGo(folder, args...); err != nil {
		t.Fatal(err)
	}
}

func TestAProgramReleasedWithoutItsProfileHasAStore(t *testing.T) {
	t.Parallel()
	source := newStoreSource(t)
	profile := filepath.Join(source.ModuleFolder, "cmd", "greeter", "default.pgo")
	if err := os.WriteFile(profile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	rebuildProgram(t, source, append(slices.Clone(linktest.ReleaseFlags), "-pgo=off")...)

	writeStore(t, source)
}

func TestAStoreHoldsTheFilesTheTagsOfTheProgramSelect(t *testing.T) {
	t.Parallel()
	source := newStoreSource(t)
	file := filepath.Join(source.ModuleFolder, "cmd", "greeter", "tagged.go")
	text := "//go:build tagged\n\npackage main\n\nfunc init() { println(buildName) }\n"
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	rebuildProgram(t, source, append(slices.Clone(linktest.ReleaseFlags), "-tags=tagged")...)

	if store := writeStore(t, source); !slices.Contains(store.Main.GoFiles, "tagged.go") {
		t.Errorf("the store holds the main files %q, want tagged.go among them", store.Main.GoFiles)
	}
}

func TestAProgramWithAnEmptyFolderForPluginsHasAStore(t *testing.T) {
	t.Parallel()
	source := newStoreSource(t)
	source.Wiring.Roots = []string{"plugins", "more"}
	if err := os.Mkdir(filepath.Join(source.ModuleFolder, "more"), 0o755); err != nil {
		t.Fatal(err)
	}

	if store := writeStore(t, source); !slices.Equal(store.Wiring.Roots, source.Wiring.Roots) {
		t.Errorf("the store names the folders %q, want %q", store.Wiring.Roots, source.Wiring.Roots)
	}
}

func TestAnotherSpellingOfItsPathsGivesTheSameStore(t *testing.T) {
	t.Parallel()
	source := newStoreSource(t)
	want := writeStore(t, source).Checksum
	source.Wiring.GoWiringPath = "./" + source.Wiring.GoWiringPath
	source.Wiring.ManifestIndexPath = "cmd//greeter/plugins_index.json"
	source.Wiring.Roots = []string{"./plugins/"}

	if got := writeStore(t, source).Checksum; got != want {
		t.Errorf("the store has the checksum %s, want %s as with clean paths", got, want)
	}
}

func TestAStoreOfPluginsOutsideTheSourceIsRejectedAndChangesNoFile(t *testing.T) {
	t.Parallel()
	source, err := linktest.NewStoreSource(filepath.Join(t.TempDir(), "release"), "1.4.0")
	if err != nil {
		t.Fatal(err)
	}
	source.Wiring.Roots = []string{"../../shared"}
	outputFolder := t.TempDir()
	olderFile := filepath.Join(outputFolder, "shared", "welcome", "plugin.json")
	pluginFolder := filepath.Join(source.ModuleFolder, "../../shared/welcome")
	err = errors.Join(
		os.CopyFS(pluginFolder, os.DirFS(filepath.Join(source.ModuleFolder, "plugins", "welcome"))),
		os.MkdirAll(filepath.Dir(olderFile), 0o755), os.WriteFile(olderFile, []byte("older"), 0o644),
		os.Mkdir(filepath.Join(outputFolder, "stores"), 0o755),
	)
	if err != nil {
		t.Fatal(err)
	}

	err = compile.WriteStore(t.Context(), source, filepath.Join(outputFolder, "stores", "store"))

	checkErrorMentions(t, err, `the path "../../shared" of the wiring`)
	if data, err := os.ReadFile(olderFile); string(data) != "older" {
		t.Errorf("the file outside the store holds %q, %v, want it as it was", data, err)
	}
}

func TestAProgramThatGotAVariableTwiceHasAStore(t *testing.T) {
	t.Parallel()
	source := newStoreSource(t)
	source.Variables = []link.Variable{
		{Name: "main.buildName", Value: "candidate"}, {Name: "main.commit", Value: "0123abcd"},
		{Name: "main.buildName", Value: "official"},
	}
	rebuildProgram(t, source, append(slices.Clone(linktest.ReleaseFlags), "-ldflags=-s -w -buildid= "+
		"-X main.buildName=candidate -X main.commit=0123abcd -X main.buildName=official")...)

	store := writeStore(t, source)

	if want := []string{"main.buildName", "main.commit", "main.buildName"}; !slices.Equal(store.VariableNames, want) {
		t.Errorf("the store names the variables %q, want %q", store.VariableNames, want)
	}
}

func TestAStoreIsMadeInTheTemporaryFolderOfTheGoCommand(t *testing.T) {
	source, storeFolder := newStoreSource(t), filepath.Join(t.TempDir(), "store")
	t.Chdir(t.TempDir())
	t.Setenv("TMPDIR", "missing")
	t.Setenv("GOTMPDIR", ".")

	if err := compile.WriteStore(t.Context(), source, storeFolder); err != nil {
		t.Errorf("WriteStore() = %v with a relative GOTMPDIR, want no error", err)
	}
}

func TestAStoreIsWrittenOnlyIntoANewFolder(t *testing.T) {
	t.Parallel()
	if err := compile.WriteStore(t.Context(), newStoreSource(t), t.TempDir()); !errors.Is(err, fs.ErrExist) {
		t.Errorf("WriteStore() = %v, want %v", err, fs.ErrExist)
	}
}

func TestAStoppedStoreAnswersTheReasonOfTheStop(t *testing.T) {
	t.Parallel()
	errStop := errors.New("the release was called off")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(errStop)

	err := compile.WriteStore(ctx, newStoreSource(t), filepath.Join(t.TempDir(), "store"))

	if !errors.Is(err, errStop) {
		t.Errorf("WriteStore() = %v, want %v", err, errStop)
	}
}

func TestAStoreNeedsATemporaryFolder(t *testing.T) {
	source, folder := newStoreSource(t), filepath.Join(t.TempDir(), "store")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("GOTMPDIR", "")

	if err := compile.WriteStore(t.Context(), source, folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("WriteStore() = %v, want %v", err, fs.ErrNotExist)
	}
}

func TestAStoreNeedsTheGoCommand(t *testing.T) {
	source := newStoreSource(t)
	t.Setenv("PATH", t.TempDir())

	err := compile.WriteStore(t.Context(), source, filepath.Join(t.TempDir(), "store"))

	if err == nil || !strings.Contains(err.Error(), `"go"`) {
		t.Errorf("WriteStore() = %v, want an error that names go", err)
	}
}
