// SPDX-License-Identifier: Apache-2.0

package linktest_test

import (
	"debug/buildinfo"
	"debug/elf"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/linktest"
)

func TestMain(m *testing.M) {
	os.Exit(linktest.Run(m.Run))
}

func TestAReleasedGreeterIsBuiltFromTheServedModules(t *testing.T) {
	folder, programFile := filepath.Join(t.TempDir(), "source"), filepath.Join(t.TempDir(), "greeter")
	if err := linktest.WriteGreeterSource(folder); err != nil {
		t.Fatal(err)
	}
	if err := linktest.BuildGreeter(folder, programFile, linktest.ReleaseFlags...); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(programFile).Output()
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"greeter build " + linktest.Variables[0].Value + "\n", "from the commit " + linktest.Variables[1].Value + "\n",
		`"id": "welcome"`, "welcome says: Hello, Maria Perez, with words 0.2.0.\n",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("greeter printed %q, want %q in it", out, want)
		}
	}
}

func TestTheStoreOfGreeterIsMadeOnce(t *testing.T) {
	folder, err := linktest.StoreFolder()
	if err != nil {
		t.Fatal(err)
	}
	store, err := filelist.ReadStore(folder)
	if err != nil {
		t.Fatal(err)
	}
	if store.Version != "1.4.0" {
		t.Errorf("the store is of version %s, want 1.4.0", store.Version)
	}

	if secondFolder, err := linktest.StoreFolder(); secondFolder != folder || err != nil {
		t.Errorf("StoreFolder() = %q, %v the second time, want %q", secondFolder, err, folder)
	}
}

func TestAPluginIsCompiledOnce(t *testing.T) {
	folder, err := linktest.PluginFolder("hello", "v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	plugin, err := filelist.ReadPlugin(folder)
	if err != nil {
		t.Fatal(err)
	}
	if plugin.Manifest.ID != "hello" || plugin.ProgramVersion != "1.4.0" {
		t.Errorf("the plugin is %s for %s, want hello for 1.4.0", plugin.Manifest.ID, plugin.ProgramVersion)
	}

	if secondFolder, err := linktest.PluginFolder("hello", "v0.1.0"); secondFolder != folder || err != nil {
		t.Errorf("PluginFolder() = %q, %v the second time, want %q", secondFolder, err, folder)
	}
}

func TestTheProgramOfTheStoreIsKept(t *testing.T) {
	folder, err := linktest.StoreFolder()
	if err != nil {
		t.Fatal(err)
	}
	store, err := filelist.ReadStore(folder)
	if err != nil {
		t.Fatal(err)
	}

	info, err := buildinfo.ReadFile(linktest.ProgramFile())

	if err != nil || info.Path != store.BuildInfo.Path {
		t.Errorf("the program is %v, %v, want one of %s", info, err, store.BuildInfo.Path)
	}
}

func TestABuildThatFailsSaysWhy(t *testing.T) {
	err := linktest.BuildGreeter(t.TempDir(), filepath.Join(t.TempDir(), "greeter"))

	if err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Errorf("BuildGreeter() = %v, want an error that says there is no go.mod", err)
	}
}

func TestGreeterIsBuiltWithPluginsFromTheirModules(t *testing.T) {
	const wordsPath = "example.com/words"
	files := linktest.PluginFiles("newerwords", wordsPath, "words.Farewell(deps.Name)", wordsPath+" v0.3.0")
	if err := linktest.AddModule("example.com/newerwords", "v0.1.0", files); err != nil {
		t.Fatal(err)
	}
	programFile := filepath.Join(t.TempDir(), "greeter")

	err := linktest.BuildGreeterWithPlugins(t.TempDir(), programFile, "newerwords@v0.1.0", "poems@v0.3.0")
	if err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(programFile).Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"welcome says: Hello, Maria Perez, with words 0.3.0.\n", "poems says: Roses are red, says verses 0.2.0.",
		"newerwords says: Goodbye, Maria Perez.\n",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("greeter printed %q, want %q in it", out, want)
		}
	}
}

func TestASourceNeedingASystemLibraryGivesAProgramThatNeedsIt(t *testing.T) {
	folder, programFile := filepath.Join(t.TempDir(), "source"), filepath.Join(t.TempDir(), "greeter")
	source := []byte(linktest.SourceNeedingSystemLibrary("main", "libexample.so.1"))
	err := errors.Join(
		linktest.WriteGreeterSource(folder),
		os.WriteFile(filepath.Join(folder, "cmd", "greeter", "library.go"), source, 0o644),
		linktest.BuildGreeter(folder, programFile, linktest.ReleaseFlags...),
	)
	if err != nil {
		t.Fatal(err)
	}
	program, err := elf.Open(programFile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = program.Close() }()

	libraries, err := program.ImportedLibraries()

	if err != nil || !slices.Equal(libraries, []string{"libexample.so.1"}) {
		t.Errorf("greeter needs the libraries %q, %v, want libexample.so.1", libraries, err)
	}
}

func TestASourceWithALinknameReadsAPrivateVariable(t *testing.T) {
	folder, programFile := filepath.Join(t.TempDir(), "source"), filepath.Join(t.TempDir(), "greeter")
	source := linktest.SourceWithLinkname("main", "example.com/greeter/internal/doorbell.doorCode") +
		"\nfunc init() { println(text) }\n"
	err := errors.Join(
		linktest.WriteGreeterSource(folder),
		os.WriteFile(filepath.Join(folder, "cmd", "greeter", "text.go"), []byte(source), 0o644),
		linktest.BuildGreeter(folder, programFile, linktest.ReleaseFlags...),
	)
	if err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(programFile).CombinedOutput()

	if err != nil || !strings.HasPrefix(string(out), "184467235\n") {
		t.Errorf("greeter printed %q, %v, want the code of the door first", out, err)
	}
}

func TestAnAddedModuleIsServed(t *testing.T) {
	files := map[string]string{"go.mod": "module example.com/added\n\ngo 1.27\n", "added.go": "package added\n"}
	if err := linktest.AddModule("example.com/added", "v0.1.0", files); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "mod", "download", "-json", "example.com/added@v0.1.0")
	cmd.Dir = t.TempDir()

	out, err := cmd.CombinedOutput()

	if err != nil || !strings.Contains(string(out), `"Version": "v0.1.0"`) {
		t.Errorf("go mod download = %s, %v, want version v0.1.0", out, err)
	}
}

// restoreGoSettingsAtEnd gives this process back, at the end of the test, the settings of the go command that Run sets.
func restoreGoSettingsAtEnd(t *testing.T) {
	t.Helper()
	for _, name := range []string{"GOENV", "GOPROXY", "GONOPROXY", "GOSUMDB", "GOMODCACHE"} {
		t.Setenv(name, os.Getenv(name))
	}
}

func TestRunReturnsTheCodeOfTheTestsAndLeavesNoFolder(t *testing.T) {
	parentFolder := t.TempDir()
	t.Setenv("TMPDIR", parentFolder)
	restoreGoSettingsAtEnd(t)
	programFile, readOnlyFolder := linktest.ProgramFile(), ""

	code := linktest.Run(func() int {
		readOnlyFolder = filepath.Join(os.Getenv("GOMODCACHE"), "example.com", "hello@v0.1.0")
		err := errors.Join(
			os.MkdirAll(readOnlyFolder, 0o755),
			os.WriteFile(filepath.Join(readOnlyFolder, "hello.go"), nil, 0o444),
			os.Chmod(readOnlyFolder, 0o555),
		)
		if err != nil {
			t.Error(err)
		}
		return 3
	})

	if code != 3 {
		t.Errorf("Run() = %d, want 3, the code of the tests", code)
	}
	if !strings.HasPrefix(readOnlyFolder, parentFolder) {
		t.Fatalf("GOMODCACHE lies at %q, want it under %q", readOnlyFolder, parentFolder)
	}
	entries, err := os.ReadDir(parentFolder)
	if err != nil || len(entries) != 0 {
		t.Errorf("Run() left %v, %v, want an empty folder", entries, err)
	}
	if got := linktest.ProgramFile(); got != programFile {
		t.Errorf("ProgramFile() = %q after a run inside this one, want %q", got, programFile)
	}
}

func TestSettingsSavedOnTheMachineReachNoTest(t *testing.T) {
	settingsFile := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(settingsFile, []byte("GOEXPERIMENT=arenas\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	restoreGoSettingsAtEnd(t)
	t.Setenv("GOENV", settingsFile)

	linktest.Run(func() int {
		out, err := exec.Command("go", "env", "GOEXPERIMENT").Output()
		if err != nil || strings.TrimSpace(string(out)) != "" {
			t.Errorf("the go command has the experiment %q, %v, want none", out, err)
		}
		return 0
	})
}

func TestRunNeedsATemporaryFolder(t *testing.T) {
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))

	code := linktest.Run(func() int {
		t.Error("the tests ran")
		return 0
	})

	if code != 1 {
		t.Errorf("Run() = %d, want 1", code)
	}
	if _, err := os.Stat(os.TempDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the temporary folder answers %v, want %v", err, fs.ErrNotExist)
	}
}
