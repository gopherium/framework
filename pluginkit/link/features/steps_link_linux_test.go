// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"syscall"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/compile"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/linktest"
)

// moduleVersions are the versions of the modules of the plugins, by name and the version of verses they use, if any.
var moduleVersions = map[string]string{
	"hello": "v0.1.0", "poems": "v0.3.0", "poems 0.2.0": "v0.3.0", "songs 0.2.0": "v0.1.0", "songs 0.3.0": "v0.2.0",
}

// greetings are what greeter prints for each plugin.
var greetings = map[string]string{
	"hello":    "hello says: Hello, Maria Perez, with words 0.2.0.\n",
	"letters":  "letters says: A letter for Maria Perez.\n",
	"oldersdk": "oldersdk says: MARIA PEREZ\n",
	"poems":    "poems says: Roses are red, says verses 0.2.0. Violets are blue, says the embedded file.\n",
	"songs":    "songs says: La la la. Roses are red, says verses 0.2.0.\n",
}

// errStop is why the scenario stops a link.
var errStop = errors.New("the scenario stopped the link")

// quotedNamePattern matches one name in quotes.
var quotedNamePattern = regexp.MustCompile(`"([^"]*)"`)

// quotedNames returns the names in quotes in list.
func quotedNames(list string) []string {
	var names []string
	for _, match := range quotedNamePattern.FindAllStringSubmatch(list, -1) {
		names = append(names, match[1])
	}
	return names
}

// setEnv sets each of variables in this process and returns a function that gives back the previous values.
func setEnv(variables map[string]string) func() {
	previousValues := map[string]string{}
	for name, value := range variables {
		if previousValue, isSet := os.LookupEnv(name); isSet {
			previousValues[name] = previousValue
		}
		_ = os.Setenv(name, value)
	}
	return func() {
		for name := range variables {
			_ = os.Unsetenv(name)
		}
		for name, previousValue := range previousValues {
			_ = os.Setenv(name, previousValue)
		}
	}
}

// usePlugins has the scenario use the plugins in list, compiled against the store all scenarios share.
func (w *world) usePlugins(list string) error {
	var err error
	for _, name := range quotedNames(list) {
		err = errors.Join(err, w.usePlugin(name, moduleVersions[name]))
	}
	return err
}

// usePlugin has the scenario use version of the plugin called name, compiled against the store all scenarios share.
func (w *world) usePlugin(name, version string) error {
	folder, err := linktest.PluginFolder(name, version)
	w.pluginFolders[name], w.pluginVersions[name] = folder, version
	return err
}

// usePluginsWithVerses has the scenario use the plugins in list that need version of the library verses.
func (w *world) usePluginsWithVerses(list, version string) error {
	w.errorTexts["the library"] = []string{"example.com/verses"}
	w.errorTexts["both versions"] = append(w.errorTexts["both versions"], "v"+version)
	var err error
	for _, name := range quotedNames(list) {
		err = errors.Join(err, w.usePlugin(name, moduleVersions[name+" "+version]))
	}
	return err
}

// compilePluginForOtherVersion compiles the plugin called name against a store of version of greeter.
func (w *world) compilePluginForOtherVersion(ctx context.Context, name, version string) error {
	source, err := linktest.NewStoreSource(w.t.TempDir(), version)
	if err != nil {
		return err
	}
	storeFolder := w.newPath("store")
	w.pluginFolders[name] = w.newPath(name)
	pluginSource := compile.PluginSource{
		StoreFolder: storeFolder, ModulePath: "example.com/" + name, Version: moduleVersions[name],
	}
	return errors.Join(
		compile.WriteStore(ctx, source, storeFolder), compile.WritePlugin(ctx, pluginSource, w.pluginFolders[name]),
	)
}

// useStoreCopy has the scenario use a copy of its store.
func (w *world) useStoreCopy() error {
	folder := w.newPath("store")
	err := os.CopyFS(folder, os.DirFS(w.storeFolder))
	w.storeFolder = folder
	return err
}

// changeStoreFile has the scenario use a copy of the store in which change changed the file at path.
func (w *world) changeStoreFile(path string, change func(file string) error) error {
	err := w.useStoreCopy()
	return errors.Join(err, change(filepath.Join(w.storeFolder, path)))
}

// changeManifest has the scenario use a copy of the plugin hello with another last byte in the file at path.
func (w *world) changeManifest(path string) error {
	folder := w.newPath("hello")
	err := os.CopyFS(folder, os.DirFS(w.pluginFolders["hello"]))
	w.pluginFolders["hello"] = folder
	return errors.Join(err, changeLastByte(filepath.Join(folder, path)))
}

// changeLastByte changes the last byte of file.
func changeLastByte(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	data[len(data)-1]++
	return os.WriteFile(file, data, 0o644)
}

// linkInBothOrders links the plugins called firstName and secondName in that order and in the other one.
func (w *world) linkInBothOrders(ctx context.Context, firstName, secondName string) {
	w.linkPlugins(ctx, linktest.Variables, firstName, secondName)
	if w.err == nil {
		w.linkPlugins(ctx, linktest.Variables, secondName, firstName)
	}
}

// linkWithoutVariable links the program with a value for each of its variables but the one called name.
func (w *world) linkWithoutVariable(ctx context.Context, name string) {
	variables := slices.DeleteFunc(slices.Clone(linktest.Variables), func(v link.Variable) bool { return v.Name == name })
	w.linkPlugins(ctx, variables)
}

// stopLink stops a link with the plugin called name when the linker opens a package, which is a named pipe here.
func (w *world) stopLink(ctx context.Context, name string) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	program := linkedProgram{file: filepath.Join(w.t.TempDir(), "greeter")}
	copyErr := w.useStoreCopy()
	inputs, inputsErr := w.readInputs([]string{name})
	packageFile := filepath.Join(w.storeFolder, "packages/internal/goos.a")
	err := errors.Join(copyErr, inputsErr, os.Remove(packageFile), syscall.Mkfifo(packageFile, 0o600))
	if err == nil {
		go func() {
			pipe, _ := os.OpenFile(packageFile, os.O_WRONLY, 0)
			cancel(errStop)
			_ = pipe.Close()
		}()
		_, err = link.WriteProgram(ctx, inputs, program.file, link.Options{MaxProcs: 1, Variables: linktest.Variables})
	}
	w.programs, w.err = append(w.programs, program), err
}

// checkNoProgram checks that a stopped link says why it stopped and left nothing where the program would be.
func (w *world) checkNoProgram() error {
	if !errors.Is(w.err, errStop) {
		return fmt.Errorf("the link ended with %w, want %w", w.err, errStop)
	}
	entries, err := os.ReadDir(filepath.Dir(w.programs[0].file))
	if err != nil || len(entries) != 0 {
		return fmt.Errorf("the folder of the program holds %v, %w, want nothing", entries, err)
	}
	return nil
}

// checkGreetings checks that the program prints the greeting of each plugin in list.
func (w *world) checkGreetings(list string) error {
	var texts []string
	for _, name := range quotedNames(list) {
		texts = append(texts, greetings[name])
	}
	return w.checkProgramPrints(texts...)
}

// checkSameBytes checks that the last linked program holds the bytes of the one in file.
func (w *world) checkSameBytes(file string) error {
	if w.err != nil {
		return w.err
	}
	want, err := filelist.Checksum(file)
	if err != nil {
		return err
	}
	if got := w.programs[len(w.programs)-1].record.ProgramChecksum; got != want {
		return fmt.Errorf("the program has the checksum %s, want %s of %s", got, want, file)
	}
	return nil
}

// checkSameBytesAsGoCommand checks that the linked program holds the bytes of the one the go command builds.
func (w *world) checkSameBytesAsGoCommand() error {
	var plugins []string
	for name, version := range w.pluginVersions {
		plugins = append(plugins, name+"@"+version)
	}
	file := w.newPath("greeter")
	return errors.Join(linktest.BuildGreeterWithPlugins(w.t.TempDir(), file, plugins...), w.checkSameBytes(file))
}

// checkSameBytesOnOtherMachine checks that a machine that sets no variable links the same bytes.
func (w *world) checkSameBytesOnOtherMachine(ctx context.Context) error {
	if w.err != nil {
		return w.err
	}
	w.machineEnv = nil
	w.linkPlugins(ctx, linktest.Variables, "hello")
	return w.checkSameBytes(w.programs[0].file)
}

// checkSameInputs checks that both linked programs name one checksum of their inputs.
func (w *world) checkSameInputs() error {
	firstChecksum, secondChecksum := w.programs[0].record.InputsChecksum, w.programs[1].record.InputsChecksum
	if firstChecksum == "" || firstChecksum != secondChecksum {
		return fmt.Errorf("the checksums of the inputs are %q and %q, want the same one", firstChecksum, secondChecksum)
	}
	return nil
}

// checkInputsChecksumWithoutFiles checks that what the record names gives the checksum of the inputs of the program.
func (w *world) checkInputsChecksumWithoutFiles() error {
	if w.err != nil {
		return w.err
	}
	record := w.programs[0].record
	checksum := link.InputsChecksum(record.Version, record.Platform, record.StoreChecksum, record.Plugins...)
	if got := hex.EncodeToString(checksum[:]); got != record.InputsChecksum {
		return fmt.Errorf("the checksum of the inputs is %q without the files, want %q", got, record.InputsChecksum)
	}
	return nil
}

// checkRecord checks that the record beside the program names the store, the plugin called name and the program.
func (w *world) checkRecord(name string) error {
	if w.err != nil {
		return w.err
	}
	record, recordErr := link.ReadRecord(w.programs[0].file)
	store, storeErr := link.ReadStore(w.storeFolder)
	plugin, pluginErr := link.ReadPlugin(w.pluginFolders[name])
	programChecksum, checksumErr := filelist.Checksum(w.programs[0].file)
	if err := errors.Join(recordErr, storeErr, pluginErr, checksumErr); err != nil {
		return err
	}
	got := []string{record.StoreChecksum, record.Plugins[0].ID, record.Plugins[0].Version, record.ProgramChecksum}
	want := []string{store.Checksum, name, plugin.Version, programChecksum}
	if !slices.Equal(got, want) {
		return fmt.Errorf("the record names %q, want %q", got, want)
	}
	return nil
}

// checkModuleList checks that the module list inside the program names the module of the plugin called name.
func (w *world) checkModuleList(name string) error {
	if w.err != nil {
		return w.err
	}
	info, err := buildinfo.ReadFile(w.programs[0].file)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(info.Deps, func(m *debug.Module) bool { return m.Path == "example.com/"+name }) {
		return fmt.Errorf("the program names %v, want the module of %s among them", info, name)
	}
	return nil
}

// bindLinkSteps binds the steps that link a program.
func bindLinkSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the plugins? ((?:"[^"]*"(?: and )?)+) compiled against the store$`, w.usePlugins)
	sc.Step(`^the plugins? ((?:"[^"]*"(?: and )?)+), which (?:both use|uses) version ([0-9.]+) of the library "verses"$`,
		w.usePluginsWithVerses)
	sc.Step(`^the plugin "([^"]*)" compiled against the store of "greeter" ([0-9.]+)$`, w.compilePluginForOtherVersion)
	sc.Step(`^the machine finds no go command$`, func() { w.machineEnv = map[string]string{"PATH": ""} })
	sc.Step(`^the machine sets GOROOT, GOFLAGS and GOEXPERIMENT$`, func() {
		w.machineEnv = map[string]string{"GOROOT": "/missing", "GOFLAGS": "-race", "GOEXPERIMENT": "arenas"}
	})
	sc.Step(`^one byte of "([^"]*)" in the store changed$`,
		func(path string) error { return w.changeStoreFile(path, changeLastByte) })
	sc.Step(`^"([^"]*)" is gone from the store$`, func(path string) error { return w.changeStoreFile(path, os.Remove) })
	sc.Step(`^its "(plugin\.json)" was edited afterwards$`, w.changeManifest)
	sc.Step(`^the store is read$`, func() { _, w.err = link.ReadStore(w.storeFolder) })
	sc.Step(`^the plugin is read$`, func() { _, w.err = link.ReadPlugin(w.pluginFolders["hello"]) })
	sc.Step(`^the program is linked with ((?:"[^"]*"(?: and )?)+)$`,
		func(ctx context.Context, list string) { w.linkPlugins(ctx, linktest.Variables, quotedNames(list)...) })
	sc.Step(`^the program is linked with no plugin$`, func(ctx context.Context) { w.linkPlugins(ctx, linktest.Variables) })
	sc.Step(`^the program is linked with no value for its variable "([^"]*)"$`, w.linkWithoutVariable)
	sc.Step(`^the program is linked with "([^"]*)" then "([^"]*)", and again with "[^"]*" then "[^"]*"$`,
		w.linkInBothOrders)
	sc.Step(`^the program is linked with its build name set to "([^"]*)"$`, func(ctx context.Context, name string) {
		w.linkPlugins(ctx, []link.Variable{{Name: "main.buildName", Value: name}, {Name: "main.commit", Value: "0123abcd"}})
	})
	sc.Step(`^the link with "([^"]*)" is stopped before it ends$`, w.stopLink)
	sc.Step(`^the program greets with ((?:"[^"]*"(?: and )?)+)$`, w.checkGreetings)
	sc.Step(`^it holds the same bytes as the program the go command builds with both$`, w.checkSameBytesAsGoCommand)
	sc.Step(`^it holds the same bytes as the program the store was made from$`,
		func() error { return w.checkSameBytes(linktest.ProgramFile()) })
	sc.Step(`^it holds the same bytes as on a machine that sets none of them$`, w.checkSameBytesOnOtherMachine)
	sc.Step(`^both programs hold the same bytes$`, func() error { return w.checkSameBytes(w.programs[0].file) })
	sc.Step(`^both have the same checksum of their inputs$`, w.checkSameInputs)
	sc.Step(`^the checksums of the store and of both plugins alone give the checksum of its inputs$`,
		w.checkInputsChecksumWithoutFiles)
	sc.Step(`^the record names the store, "([^"]*)" with its version and the checksum of the program$`, w.checkRecord)
	sc.Step(`^the module list inside the program names the module of "([^"]*)"$`, w.checkModuleList)
	sc.Step(`^the program says it is the build "([^"]*)"$`,
		func(name string) error { return w.checkProgramPrints("greeter build " + name + "\n") })
	sc.Step(`^there is no program and no record$`, w.checkNoProgram)
}
