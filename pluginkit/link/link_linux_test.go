// SPDX-License-Identifier: Apache-2.0

package link_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/linktest"
)

func TestMain(m *testing.M) {
	os.Exit(linktest.Run(m.Run))
}

// storeFolder returns the folder of the store of greeter 1.4.0 the tests share.
func storeFolder(t *testing.T) string {
	t.Helper()
	folder, err := linktest.StoreFolder()
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

// pluginFolder returns the folder of version of the plugin called name, compiled against the store the tests share.
func pluginFolder(t *testing.T, name, version string) string {
	t.Helper()
	folder, err := linktest.PluginFolder(name, version)
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

// readStore returns the store the tests share.
func readStore(t *testing.T) *link.Store {
	t.Helper()
	return readStoreIn(t, storeFolder(t))
}

// readStoreIn returns the store in folder.
func readStoreIn(t *testing.T, folder string) *link.Store {
	t.Helper()
	store, err := link.ReadStore(folder)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// readPlugin returns version of the plugin called name, compiled against the store the tests share.
func readPlugin(t *testing.T, name, version string) *link.Plugin {
	t.Helper()
	return readPluginIn(t, pluginFolder(t, name, version))
}

// readPluginIn returns the compiled plugin in folder.
func readPluginIn(t *testing.T, folder string) *link.Plugin {
	t.Helper()
	plugin, err := link.ReadPlugin(folder)
	if err != nil {
		t.Fatal(err)
	}
	return plugin
}

// newInputs returns the inputs of a program with store and plugins.
func newInputs(t *testing.T, store *link.Store, plugins ...*link.Plugin) *link.Inputs {
	t.Helper()
	inputs, err := link.NewInputs(store, plugins...)
	if err != nil {
		t.Fatal(err)
	}
	return inputs
}

// changedPlugin returns a copy of the plugin readPlugin returns after change changed its files and its list.
func changedPlugin(
	t *testing.T, name, version string, change func(files map[string]string, list *filelist.Plugin),
) *link.Plugin {
	t.Helper()
	return readPluginIn(t, copyPlugin(t, name, version, change))
}

// copyPlugin copies the plugin readPlugin returns, after change changed its files and its list, and returns the folder.
func copyPlugin(
	t *testing.T, name, version string, change func(files map[string]string, list *filelist.Plugin),
) string {
	t.Helper()
	list, err := filelist.ReadPlugin(pluginFolder(t, name, version))
	if err != nil {
		t.Fatal(err)
	}
	files := listedFiles(list.List)
	change(files, list)
	return copyFiles(t, files, func(writer *filelist.Writer) error { return writer.FinishPlugin(*list) })
}

// changedStore returns a copy of the store the tests share after change changed its files and its list.
func changedStore(t *testing.T, change func(files map[string]string, list *filelist.Store)) *link.Store {
	t.Helper()
	return readStoreIn(t, copyStore(t, change))
}

// copyStore copies the store the tests share, after change changed its files and its list, and returns the folder.
func copyStore(t *testing.T, change func(files map[string]string, list *filelist.Store)) string {
	t.Helper()
	list, err := filelist.ReadStore(storeFolder(t))
	if err != nil {
		t.Fatal(err)
	}
	files := listedFiles(list.List)
	change(files, list)
	return copyFiles(t, files, func(writer *filelist.Writer) error { return writer.FinishStore(*list) })
}

// listedFiles returns where the files of list are, by slash path.
func listedFiles(list filelist.List) map[string]string {
	files := map[string]string{}
	for path := range list.FileChecksums {
		files[path] = filepath.Join(list.Folder, filepath.FromSlash(path))
	}
	return files
}

// copyFiles copies files, by slash path, into a new folder, which finish completes, and returns the folder.
func copyFiles(t *testing.T, files map[string]string, finish func(writer *filelist.Writer) error) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "copy")
	writer, err := filelist.NewWriter(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		writer.Copy(path, files[path], 0o755)
	}
	if err := finish(writer); err != nil {
		t.Fatal(err)
	}
	return folder
}

// newTextFile writes text into a new file and returns the file.
func newTextFile(t *testing.T, text string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "text")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// shellQuote returns text as one word of a shell script.
func shellQuote(text string) string { return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'" }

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

func TestAStoreAndAPluginHaveTheirVersionAndChecksum(t *testing.T) {
	t.Parallel()
	store, plugin := readStore(t), readPlugin(t, "hello", "v0.1.0")

	if store.Version != "1.4.0" || store.Commit != "0123abcd" {
		t.Errorf("the store is %s %s, want 1.4.0 0123abcd", store.Version, store.Commit)
	}
	if !strings.HasPrefix(store.Platform, "linux/") {
		t.Errorf("the store is for %s, want linux", store.Platform)
	}
	if plugin.ID != "hello" || plugin.Version != "0.1.0" {
		t.Errorf("the plugin is %s %s, want hello 0.1.0", plugin.ID, plugin.Version)
	}
	if len(store.Checksum) != 64 || len(plugin.Checksum) != 64 {
		t.Errorf("the checksums are %q and %q, want 64 digits each", store.Checksum, plugin.Checksum)
	}
}

func TestModuleVersionsHasEachModuleAPluginBrings(t *testing.T) {
	t.Parallel()
	plugin := readPlugin(t, "poems", "v0.3.0")

	got := plugin.ModuleVersions()

	if want := map[string]string{"example.com/poems": "v0.3.0", "example.com/verses": "v0.2.0"}; !maps.Equal(got, want) {
		t.Errorf("ModuleVersions() = %v, want %v", got, want)
	}
}

func TestReadStoreAndReadPluginNameTheFolderTheyReject(t *testing.T) {
	t.Parallel()
	emptyFolder := t.TempDir()
	_, err := link.ReadStore(emptyFolder)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), emptyFolder) {
		t.Errorf("ReadStore() = %v, want %v with %s named", err, fs.ErrNotExist, emptyFolder)
	}
	damagedFolder := filepath.Join(t.TempDir(), "hello")
	if err := os.CopyFS(damagedFolder, os.DirFS(pluginFolder(t, "hello", "v0.1.0"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(damagedFolder, "plugin.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = link.ReadPlugin(damagedFolder)

	if !errors.Is(err, link.ErrFileDamaged) || !strings.Contains(err.Error(), damagedFolder) {
		t.Errorf("ReadPlugin() = %v, want %v with %s named", err, link.ErrFileDamaged, damagedFolder)
	}
}

func TestTheChecksumCoversEveryInputByLine(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	helloPlugin, poemsPlugin := readPlugin(t, "hello", "v0.1.0"), readPlugin(t, "poems", "v0.3.0")
	want := sha256.Sum256([]byte("core 1.4.0\nplatform " + store.Platform + "\nstore sha256:" + store.Checksum +
		"\nrecipe 1\nplugin hello 0.1.0 sha256:" + helloPlugin.Checksum +
		"\nplugin poems 0.3.0 sha256:" + poemsPlugin.Checksum + "\n"))

	for _, plugins := range [][]*link.Plugin{{helloPlugin, poemsPlugin}, {poemsPlugin, helloPlugin}} {
		if got := newInputs(t, store, plugins...).Checksum(); got != want {
			t.Errorf("Checksum() = %s, want %s", hex.EncodeToString(got[:]), hex.EncodeToString(want[:]))
		}
	}
}

func TestInputsChecksumNeedsNoFiles(t *testing.T) {
	t.Parallel()
	storeChecksum := strings.Repeat("a", 64)
	hello := link.LinkedPlugin{ID: "hello", Version: "0.1.0", Checksum: strings.Repeat("b", 64)}
	poems := link.LinkedPlugin{ID: "poems", Version: "0.3.0", Checksum: strings.Repeat("c", 64)}
	storeLines := "core 1.4.0\nplatform linux/amd64\nstore sha256:" + storeChecksum + "\nrecipe 1\n"
	pluginLines := "plugin hello 0.1.0 sha256:" + hello.Checksum + "\nplugin poems 0.3.0 sha256:" + poems.Checksum + "\n"
	tests := map[string]struct {
		plugins   []link.LinkedPlugin
		wantLines string
	}{
		"no plugin":                {wantLines: storeLines},
		"plugins sorted by id":     {plugins: []link.LinkedPlugin{hello, poems}, wantLines: storeLines + pluginLines},
		"plugins in another order": {plugins: []link.LinkedPlugin{poems, hello}, wantLines: storeLines + pluginLines},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			plugins := slices.Clone(tc.plugins)

			got := link.InputsChecksum("1.4.0", "linux/amd64", storeChecksum, plugins...)

			if want := sha256.Sum256([]byte(tc.wantLines)); got != want {
				t.Errorf("InputsChecksum() = %x, want %x", got, want)
			}
			if !slices.Equal(plugins, tc.plugins) {
				t.Errorf("InputsChecksum() left the plugins as %v, want %v", plugins, tc.plugins)
			}
		})
	}
}

func TestInputsThatDoNotFitTogetherAreRejected(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	helloPlugin, poemsPlugin := readPlugin(t, "hello", "v0.1.0"), readPlugin(t, "poems", "v0.3.0")
	tests := map[string]struct {
		plugins   []*link.Plugin
		wantErr   error
		wantTexts []string
	}{
		"a plugin for another store": {
			plugins: []*link.Plugin{changedPlugin(t, "hello", "v0.1.0", func(_ map[string]string, list *filelist.Plugin) {
				list.ProgramVersion, list.StoreChecksum = "1.3.0", strings.Repeat("0", 64)
			})},
			wantErr:   link.ErrPluginForOtherStore,
			wantTexts: []string{"hello", "1.3.0", "1.4.0", "the store 000000000000", store.Checksum[:12]},
		},
		"one plugin twice": {
			plugins: []*link.Plugin{helloPlugin, helloPlugin},
			wantErr: link.ErrPluginConflict, wantTexts: []string{"hello"},
		},
		"a plugin with the id of a built-in one": {
			plugins: []*link.Plugin{changedPlugin(t, "hello", "v0.1.0", func(files map[string]string, _ *filelist.Plugin) {
				files["plugin.json"] = newTextFile(t, linktest.PluginManifest("welcome", "0.1.0", "example.com/hello"))
			})},
			wantErr: link.ErrPluginConflict, wantTexts: []string{"welcome"},
		},
		"two versions of one library": {
			plugins: []*link.Plugin{
				poemsPlugin,
				changedPlugin(t, "hello", "v0.1.0", func(files map[string]string, _ *filelist.Plugin) {
					files["plugin.json"] = newTextFile(t, linktest.PluginManifest("rhymes", "0.1.0", "example.com/hello"))
				}),
				readPlugin(t, "songs", "v0.2.0"),
			},
			wantErr: link.ErrPluginConflict, wantTexts: []string{"poems", "songs", "example.com/verses", "v0.2.0", "v0.3.0"},
		},
		"two copies of one package": {
			plugins: []*link.Plugin{
				poemsPlugin,
				changedPlugin(t, "poems", "v0.3.0", func(files map[string]string, _ *filelist.Plugin) {
					files["plugin.json"] = newTextFile(t, linktest.PluginManifest("poemscopy", "0.3.0", "example.com/poems"))
					files["packages/example.com/verses.a"] = newTextFile(t, "another copy")
				}),
			},
			wantErr: link.ErrPluginConflict, wantTexts: []string{"poems", "poemscopy", "example.com/verses"},
		},
		"a package of the store": {
			plugins: []*link.Plugin{changedPlugin(t, "hello", "v0.1.0", func(files map[string]string, _ *filelist.Plugin) {
				files["packages/fmt.a"] = newTextFile(t, "another fmt")
			})},
			wantErr: link.ErrPluginConflict, wantTexts: []string{"hello", "fmt", "store"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := link.NewInputs(store, tc.plugins...)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("NewInputs() = %v, want %v", err, tc.wantErr)
			}
			checkErrorMentions(t, err, tc.wantTexts...)
		})
	}
}
