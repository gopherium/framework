// SPDX-License-Identifier: Apache-2.0

package link_test

import (
	"cmp"
	"context"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/linktest"
)

// releaseOptions are the options that link a program with the variables of the released one.
var releaseOptions = link.Options{MaxProcs: 1, Variables: linktest.Variables}

// optionsWithBuildName returns options that give a program name as its build name.
func optionsWithBuildName(name string) link.Options {
	return link.Options{MaxProcs: 1, Variables: []link.Variable{
		{Name: "main.buildName", Value: name}, {Name: "main.commit", Value: "0123abcd"},
	}}
}

// checksumOfFile returns the SHA-256 of file in hex.
func checksumOfFile(t *testing.T, file string) string {
	t.Helper()
	checksum, err := filelist.Checksum(file)
	if err != nil {
		t.Fatal(err)
	}
	return checksum
}

// checkFolderIsEmpty reports a failure when folder holds anything.
func checkFolderIsEmpty(t *testing.T, folder string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 0 {
		t.Errorf("the folder %s holds %v, %v, want nothing", folder, entries, err)
	}
}

func TestALinkedProgramRunsItsPlugins(t *testing.T) {
	t.Parallel()
	inputs := newInputs(t, readStore(t),
		readPlugin(t, "songs", "v0.1.0"), readPlugin(t, "poems", "v0.3.0"), readPlugin(t, "hello", "v0.1.0"))
	opts := optionsWithBuildName("1.4.0-plugins-3fa9c1d2e4b7")
	folder := t.TempDir()

	if _, err := link.WriteProgram(t.Context(), inputs, filepath.Join(folder, "greeter"), opts); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(filepath.Join(folder, "greeter")).Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"greeter build 1.4.0-plugins-3fa9c1d2e4b7\n", `"id": "songs"`,
		"welcome says: Hello, Maria Perez, with words 0.2.0.\nhello says: Hello, Maria Perez, with words 0.2.0.\n" +
			"poems says: Roses are red, says verses 0.2.0. Violets are blue, says the embedded file.\n" +
			"songs says: La la la. Roses are red, says verses 0.2.0.\n",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the program printed %q, want %q in it", out, want)
		}
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 2 {
		t.Errorf("the folder of the program holds %v, %v, want the program and its record alone", entries, err)
	}
}

func TestALinkedProgramIsTheOneTheGoCommandBuilds(t *testing.T) {
	t.Parallel()
	sourceFolder, builtFile := t.TempDir(), filepath.Join(t.TempDir(), "greeter")
	err := linktest.BuildGreeterWithPlugins(sourceFolder, builtFile, "hello@v0.1.0", "letters@v0.1.0", "poems@v0.3.0")
	if err != nil {
		t.Fatal(err)
	}
	inputs := newInputs(t, readStore(t),
		readPlugin(t, "hello", "v0.1.0"), readPlugin(t, "letters", "v0.1.0"), readPlugin(t, "poems", "v0.3.0"))

	record, err := link.WriteProgram(t.Context(), inputs, filepath.Join(t.TempDir(), "greeter"), releaseOptions)

	if want := checksumOfFile(t, builtFile); err != nil || record.ProgramChecksum != want {
		t.Errorf("WriteProgram() = %+v, %v, want the program %s of the go command", record, err, want)
	}
}

func TestTheOrderOfTheVariablesChangesNothing(t *testing.T) {
	t.Parallel()
	opts := link.Options{MaxProcs: 1, Variables: slices.Clone(linktest.Variables)}
	slices.Reverse(opts.Variables)
	inputs := newInputs(t, readStore(t))

	record, err := link.WriteProgram(t.Context(), inputs, filepath.Join(t.TempDir(), "greeter"), opts)

	if want := checksumOfFile(t, linktest.ProgramFile()); err != nil || record.ProgramChecksum != want {
		t.Errorf("WriteProgram() = %+v, %v, want the released program %s", record, err, want)
	}
}

func TestRelativePathsGiveTheSameProgram(t *testing.T) {
	folder := t.TempDir()
	relativeStoreFolder, err := filepath.Rel(folder, storeFolder(t))
	if err != nil {
		t.Fatal(err)
	}
	want := checksumOfFile(t, linktest.ProgramFile())
	t.Chdir(folder)
	inputs := newInputs(t, readStoreIn(t, relativeStoreFolder))

	record, err := link.WriteProgram(t.Context(), inputs, "greeter", releaseOptions)

	if err != nil || record.ProgramChecksum != want {
		t.Errorf("WriteProgram() = %+v, %v, want the released program %s", record, err, want)
	}
	if got := checksumOfFile(t, "greeter"); got != want {
		t.Errorf("the program in the working folder has the checksum %s, want %s", got, want)
	}
}

func TestAPathBehindASymlinkGivesTheProgramAndItsRecordOneFolder(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	err := errors.Join(
		os.MkdirAll(filepath.Join(folder, "versions", "new"), 0o755),
		os.Symlink(filepath.Join("versions", "new"), filepath.Join(folder, "current")),
	)
	if err != nil {
		t.Fatal(err)
	}
	programFile := folder + "/current/../greeter"

	record, err := link.WriteProgram(t.Context(), newInputs(t, readStore(t)), programFile, releaseOptions)
	if err != nil {
		t.Fatal(err)
	}

	savedRecord, err := link.ReadRecord(programFile)
	if err != nil || savedRecord.ProgramChecksum != record.ProgramChecksum {
		t.Errorf("ReadRecord() = %+v, %v, want the record of the program %s", savedRecord, err, record.ProgramChecksum)
	}
	if got := checksumOfFile(t, programFile); got != record.ProgramChecksum {
		t.Errorf("the program has the checksum %s, want %s as in its record", got, record.ProgramChecksum)
	}
}

func TestALinkedProgramNamesEachModuleOfItsPluginsOnce(t *testing.T) {
	t.Parallel()
	inputs := newInputs(t, readStore(t), readPlugin(t, "letters", "v0.1.0"), readPlugin(t, "poems", "v0.3.0"))
	programFile := filepath.Join(t.TempDir(), "greeter")

	if _, err := link.WriteProgram(t.Context(), inputs, programFile, releaseOptions); err != nil {
		t.Fatal(err)
	}

	info, err := buildinfo.ReadFile(programFile)
	if err != nil {
		t.Fatal(err)
	}
	var modules []string
	for _, module := range info.Deps {
		modules = append(modules, module.Path+" "+module.Version)
	}
	want := []string{
		"example.com/greeter/sdk v0.4.0", "example.com/letters v0.1.0", "example.com/phrases v0.1.0",
		"example.com/poems v0.3.0", "example.com/verses v0.2.0", "example.com/words v0.2.0",
		"github.com/gopherium/framework/pluginkit v0.13.0",
	}
	if !slices.Equal(modules, want) {
		t.Errorf("the program names the modules %q, want %q", modules, want)
	}
}

func TestAProgramWithoutAnIndexOfItsPluginsIsLinked(t *testing.T) {
	t.Parallel()
	store := changedStore(t, func(_ map[string]string, list *filelist.Store) { list.Wiring.ManifestIndexPath = "" })
	programFile := filepath.Join(t.TempDir(), "greeter")

	if _, err := link.WriteProgram(t.Context(), newInputs(t, store), programFile, releaseOptions); err != nil {
		t.Errorf("WriteProgram() = %v for a program that keeps no index", err)
	}
}

func TestTheRecordSaysWhatAProgramWasLinkedFrom(t *testing.T) {
	t.Parallel()
	store, helloPlugin := readStore(t), readPlugin(t, "hello", "v0.1.0")
	inputs, opts := newInputs(t, store, helloPlugin), optionsWithBuildName("1.4.0 with hello")
	programFile := filepath.Join(t.TempDir(), "greeter")

	writtenRecord, err := link.WriteProgram(t.Context(), inputs, programFile, opts)
	if err != nil {
		t.Fatal(err)
	}

	savedRecord, err := link.ReadRecord(programFile)
	if err != nil || !reflect.DeepEqual(savedRecord, writtenRecord) {
		t.Errorf("ReadRecord() = %+v, %v, want %+v", savedRecord, err, writtenRecord)
	}
	inputsChecksum := inputs.Checksum()
	want := link.Record{
		Format: 1, Recipe: 1, Version: "1.4.0", Commit: "0123abcd", Platform: store.Platform,
		StoreChecksum:  store.Checksum,
		Plugins:        []link.LinkedPlugin{{ID: "hello", Version: "0.1.0", Checksum: helloPlugin.Checksum}},
		InputsChecksum: hex.EncodeToString(inputsChecksum[:]),
		Variables:      opts.Variables, ProgramChecksum: checksumOfFile(t, programFile),
	}
	if !reflect.DeepEqual(writtenRecord, want) {
		t.Errorf("WriteProgram() = %+v, want %+v", writtenRecord, want)
	}
}

func TestEachProgramOfAFolderHasItsOwnRecord(t *testing.T) {
	t.Parallel()
	folder, store := t.TempDir(), readStore(t)
	inputsByName := map[string]*link.Inputs{
		"greeter": newInputs(t, store), "greeter-hello": newInputs(t, store, readPlugin(t, "hello", "v0.1.0")),
	}
	var err error
	for name, inputs := range inputsByName {
		_, linkErr := link.WriteProgram(t.Context(), inputs, filepath.Join(folder, name), releaseOptions)
		err = errors.Join(err, linkErr)
	}
	if err != nil {
		t.Fatal(err)
	}

	for name, inputs := range inputsByName {
		record, err := link.ReadRecord(filepath.Join(folder, name))

		inputsChecksum := inputs.Checksum()
		if want := hex.EncodeToString(inputsChecksum[:]); err != nil || record.InputsChecksum != want {
			t.Errorf("ReadRecord() = %+v, %v for %s, want the record of the inputs %s", record, err, name, want)
		}
	}
}

func TestReadRecordNamesARecordItCannotRead(t *testing.T) {
	programFile := filepath.Join(t.TempDir(), "greeter")
	recordFile := programFile + ".link-record.json"

	if _, err := link.ReadRecord(programFile); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadRecord() = %v with no record, want %v", err, fs.ErrNotExist)
	}
	for text, want := range map[string]string{
		"[]": recordFile, `{"format": 2}`: "the format 2", "": recordFile + " is empty",
	} {
		if err := os.WriteFile(recordFile, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := link.ReadRecord(programFile); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ReadRecord() = %v for %s, want an error with %q", err, text, want)
		}
	}
}

// checkLinkFails checks that a link of inputs with opts leaves no file and fails with an error that has each of texts.
func checkLinkFails(t *testing.T, inputs *link.Inputs, opts link.Options, texts []string) {
	t.Helper()
	folder := t.TempDir()

	_, err := link.WriteProgram(t.Context(), inputs, filepath.Join(folder, "greeter"), opts)

	checkErrorMentions(t, err, append(texts, "link: ")...)
	checkFolderIsEmpty(t, folder)
}

func TestALinkWithOptionsThatDoNotFitLeavesNothing(t *testing.T) {
	t.Parallel()
	inputs, buildName, commit := newInputs(t, readStore(t)), linktest.Variables[0], linktest.Variables[1]
	tests := map[string]struct {
		opts      link.Options
		wantTexts []string
	}{
		"no processor": {
			opts: link.Options{Variables: linktest.Variables}, wantTexts: []string{"MaxProcs"},
		},
		"a variable with no value": {
			opts:      link.Options{MaxProcs: 1, Variables: []link.Variable{buildName}},
			wantTexts: []string{`["main.buildName"]`, `["main.buildName" "main.commit"]`},
		},
		"a variable with two values": {
			opts:      link.Options{MaxProcs: 1, Variables: []link.Variable{buildName, commit, buildName}},
			wantTexts: []string{`["main.buildName" "main.commit" "main.buildName"]`},
		},
		"a value for a variable the release did not set": {
			opts:      link.Options{MaxProcs: 1, Variables: []link.Variable{buildName, commit, {Name: "main.author"}}},
			wantTexts: []string{"main.author"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkLinkFails(t, inputs, tc.opts, tc.wantTexts)
		})
	}
}

func TestALinkWithAStoreThatDoesNotFitLeavesNothing(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		change    func(files map[string]string, list *filelist.Store)
		wantTexts []string
	}{
		"a store for another platform": {
			change: func(_ map[string]string, list *filelist.Store) {
				list.BuildInfo.Settings = []debug.BuildSetting{{Key: "GOARCH", Value: "sparc64"}, {Key: "GOOS", Value: "linux"}}
			},
			wantTexts: []string{"linux/sparc64"},
		},
		"a store another generator wrote": {
			change: func(files map[string]string, _ *filelist.Store) {
				files["source/cmd/greeter/plugins_gen.go"] = newTextFile(t, "package main\n")
			},
			wantTexts: []string{"cmd/greeter/plugins_gen.go", "1.4.0"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkLinkFails(t, newInputs(t, changedStore(t, tc.change)), releaseOptions, tc.wantTexts)
		})
	}
}

func TestALinkWithAPluginThatDoesNotFitLeavesNothing(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	tests := map[string]struct {
		change    func(files map[string]string, list *filelist.Plugin)
		wantTexts []string
	}{
		"a plugin under a reserved id": {
			change: func(files map[string]string, _ *filelist.Plugin) {
				files["plugin.json"] = newTextFile(t, linktest.PluginManifest("account", "0.3.0", "example.com/poems"))
			},
			wantTexts: []string{"account", "reserved"},
		},
		"a plugin whose code registers nothing": {
			change: func(files map[string]string, _ *filelist.Plugin) {
				files["plugin.json"] = newTextFile(t, linktest.PluginManifest("poems", "0.3.0", "example.com/verses"))
			},
			wantTexts: []string{"compile", "plugins_gen.go", "undefined: poems.Register"},
		},
		"a plugin that lacks a package": {
			change: func(files map[string]string, _ *filelist.Plugin) {
				delete(files, "packages/example.com/verses.a")
			},
			wantTexts: []string{"the link tool of Go failed", "example.com/verses"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inputs := newInputs(t, store, changedPlugin(t, "poems", "v0.3.0", tc.change))
			checkLinkFails(t, inputs, releaseOptions, tc.wantTexts)
		})
	}
}

func TestAProgramNeedsAnExistingFolderWithNoSemicolon(t *testing.T) {
	t.Parallel()
	inputs, folder := newInputs(t, readStore(t)), filepath.Join(t.TempDir(), "one;two")

	_, err := link.WriteProgram(t.Context(), inputs, filepath.Join(folder, "greeter"), releaseOptions)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), folder) {
		t.Errorf("WriteProgram() = %v into a missing folder, want %v with %s named", err, fs.ErrNotExist, folder)
	}
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = link.WriteProgram(t.Context(), inputs, filepath.Join(folder, "greeter"), releaseOptions)
	if err == nil || !strings.Contains(err.Error(), "semicolon") {
		t.Errorf("WriteProgram() = %v, want an error about the semicolon in %s", err, folder)
	}
	checkFolderIsEmpty(t, folder)
}

func TestAnOlderProgramAndItsRecordStay(t *testing.T) {
	inputs := newInputs(t, readStore(t))
	for _, name := range []string{"greeter", "greeter.link-record.json"} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			olderFile := filepath.Join(folder, name)
			if err := os.WriteFile(olderFile, []byte("older"), 0o644); err != nil {
				t.Fatal(err)
			}

			_, err := link.WriteProgram(t.Context(), inputs, filepath.Join(folder, "greeter"), releaseOptions)

			if !errors.Is(err, fs.ErrExist) || !strings.Contains(err.Error(), olderFile) {
				t.Errorf("WriteProgram() = %v, want %v with %s named", err, fs.ErrExist, olderFile)
			}
			if data, err := os.ReadFile(olderFile); string(data) != "older" {
				t.Errorf("the older file holds %q, %v, want it as it was", data, err)
			}
		})
	}
}

func TestAFolderIsNoProgramFile(t *testing.T) {
	t.Parallel()
	inputs, folder := newInputs(t, readStore(t)), t.TempDir()

	for _, path := range []string{folder, folder + "/"} {
		if _, err := link.WriteProgram(t.Context(), inputs, path, releaseOptions); !errors.Is(err, fs.ErrExist) {
			t.Errorf("WriteProgram() = %v into %s, want %v", err, path, fs.ErrExist)
		}
	}
	checkFolderIsEmpty(t, folder)
}

func TestAnotherProgramStaysWhenTheSymlinkToTheFolderOfTheNewOneIsSwitched(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	newFolder, olderFolder := filepath.Join(folder, "new"), filepath.Join(folder, "older")
	currentFolder, olderFile := filepath.Join(folder, "current"), filepath.Join(olderFolder, "greeter")
	err := errors.Join(os.Mkdir(newFolder, 0o755), os.Mkdir(olderFolder, 0o755), os.Symlink("new", currentFolder),
		os.WriteFile(olderFile, []byte("older"), 0o755))
	if err != nil {
		t.Fatal(err)
	}
	store := changedStore(t, func(files map[string]string, _ *filelist.Store) {
		files["tools/compile"] = newTextFile(t, "#!/bin/sh\n/bin/ln -sfn older "+shellQuote(currentFolder)+"\nexit 1\n")
	})

	_, err = link.WriteProgram(t.Context(), newInputs(t, store), filepath.Join(currentFolder, "greeter"), releaseOptions)

	if err == nil || !strings.Contains(err.Error(), "compile") {
		t.Errorf("WriteProgram() = %v, want the error of the compiler", err)
	}
	if target, err := os.Readlink(currentFolder); target != "older" {
		t.Errorf("the symlink leads to %q, %v, want older after the switch", target, err)
	}
	if data, err := os.ReadFile(olderFile); string(data) != "older" {
		t.Errorf("the older program holds %q, %v, want it as it was", data, err)
	}
	checkFolderIsEmpty(t, newFolder)
}

func TestALinkWhoseFilesChangeWhileItRunsLeavesNothing(t *testing.T) {
	t.Parallel()
	for name, changedPath := range map[string]string{
		"a file of the store": "packages/fmt.a", "a file of a plugin": "packages/example.com/hello.a",
		"the list of the store": "store.json", "the list of a plugin": "compiled-plugin.json",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			changeScript, folder := filepath.Join(t.TempDir(), "change"), t.TempDir()
			storeCopyFolder := copyStore(t, func(files map[string]string, _ *filelist.Store) {
				files["tools/link"] = newTextFile(t,
					"#!/bin/sh\n"+shellQuote(files["tools/link"])+` "$@" && . `+shellQuote(changeScript)+"\n")
			})
			store := readStoreIn(t, storeCopyFolder)
			pluginCopyFolder := copyPlugin(t, "hello", "v0.1.0", func(_ map[string]string, list *filelist.Plugin) {
				list.StoreChecksum = store.Checksum
			})
			inputs := newInputs(t, store, readPluginIn(t, pluginCopyFolder))
			script := "for folder in " + shellQuote(storeCopyFolder) + " " + shellQuote(pluginCopyFolder) + "; do\n" +
				"\ttest ! -f \"$folder/" + changedPath + "\" || echo changed >> \"$folder/" + changedPath + "\"\ndone\n"
			if err := os.WriteFile(changeScript, []byte(script), 0o644); err != nil {
				t.Fatal(err)
			}

			_, err := link.WriteProgram(t.Context(), inputs, filepath.Join(folder, "greeter"), releaseOptions)

			if !errors.Is(err, link.ErrFileDamaged) || !strings.Contains(err.Error(), changedPath) {
				t.Errorf("WriteProgram() = %v, want %v with %s named", err, link.ErrFileDamaged, changedPath)
			}
			checkFolderIsEmpty(t, folder)
		})
	}
}

func TestAProgramCannotTakeTheNameOfARecord(t *testing.T) {
	t.Parallel()
	inputs, folder := newInputs(t, readStore(t)), t.TempDir()

	_, err := link.WriteProgram(t.Context(), inputs, filepath.Join(folder, "greeter.link-record.json"), releaseOptions)

	if err == nil || !strings.Contains(err.Error(), "greeter.link-record.json is the name of a record") {
		t.Errorf("WriteProgram() = %v, want an error about the name of a record", err)
	}
	checkFolderIsEmpty(t, folder)
}

func TestOnlyOneOfTwoLinksIntoAFileSucceeds(t *testing.T) {
	t.Parallel()
	inputs, programFile := newInputs(t, readStore(t)), filepath.Join(t.TempDir(), "greeter")
	results := make(chan error)
	for range 2 {
		go func() {
			_, err := link.WriteProgram(t.Context(), inputs, programFile, releaseOptions)
			results <- err
		}()
	}

	firstErr, secondErr := <-results, <-results

	if (firstErr == nil) == (secondErr == nil) || !errors.Is(cmp.Or(firstErr, secondErr), fs.ErrExist) {
		t.Errorf("WriteProgram() = %v and %v, want one success and %v", firstErr, secondErr, fs.ErrExist)
	}
	record, err := link.ReadRecord(programFile)
	if want := checksumOfFile(t, programFile); err != nil || record.ProgramChecksum != want {
		t.Errorf("ReadRecord() = %+v, %v, want the record of the program %s", record, err, want)
	}
}

func TestAStoppedLinkAnswersTheReasonOfTheStop(t *testing.T) {
	folder := t.TempDir()
	errStop := errors.New("the administrator stopped it")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(errStop)

	_, err := link.WriteProgram(ctx, newInputs(t, readStore(t)), filepath.Join(folder, "greeter"), releaseOptions)

	if !errors.Is(err, errStop) {
		t.Errorf("WriteProgram() = %v, want %v", err, errStop)
	}
	checkFolderIsEmpty(t, folder)
}

// contextEndingAfterLink is a context that ends the second time its error is asked for with programFile linked.
type contextEndingAfterLink struct {
	context.Context
	end         func()
	programFile string
	isLinked    bool
}

// Err returns why the context ended.
func (c *contextEndingAfterLink) Err() error {
	if c.isLinked {
		c.end()
	}
	_, err := os.Stat(c.programFile)
	c.isLinked = err == nil
	return c.Context.Err()
}

func TestALinkStoppedAfterTheLinkerLeavesNothing(t *testing.T) {
	t.Parallel()
	folder, errStop := t.TempDir(), errors.New("the administrator stopped it")
	programFile := filepath.Join(folder, "greeter")
	parentCtx, cancel := context.WithCancelCause(t.Context())
	ctx := &contextEndingAfterLink{Context: parentCtx, end: func() { cancel(errStop) }, programFile: programFile}

	_, err := link.WriteProgram(ctx, newInputs(t, readStore(t)), programFile, releaseOptions)

	if !errors.Is(err, errStop) || !ctx.isLinked {
		t.Errorf("WriteProgram() = %v with the program linked: %v, want %v after the link", err, ctx.isLinked, errStop)
	}
	checkFolderIsEmpty(t, folder)
}
