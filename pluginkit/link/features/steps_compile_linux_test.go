// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/compile"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/linktest"
)

// wordsPath is the import path of the library the program shares with its plugins.
const wordsPath = "example.com/words"

// useSharedStore has the scenario use the store of greeter 1.4.0 all scenarios share.
func (w *world) useSharedStore() error {
	folder, err := linktest.StoreFolder()
	w.storeFolder = folder
	return err
}

// useModule has the scenario compile version of the plugin called name.
func (w *world) useModule(name, version string) {
	w.pluginSource = compile.PluginSource{
		StoreFolder: w.storeFolder, ModulePath: "example.com/" + name, Version: version,
	}
}

// useModuleWithVerses has the scenario compile the plugin called name that asks for version of the library verses.
func (w *world) useModuleWithVerses(name, version string) {
	w.errorTexts["both versions"] = append(w.errorTexts["both versions"], "v"+version)
	w.useModule(name, moduleVersions[name+" "+version])
}

// addModule serves files as version of the plugin called name and has the scenario compile it.
func (w *world) addModule(name, version string, files map[string]string) error {
	w.useModule(name, version)
	return linktest.AddModule("example.com/"+name, version, files)
}

// addPluginWithOlderSDK has the scenario compile a plugin that asks for version 0.3.0 of the SDK.
func (w *world) addPluginWithOlderSDK() error {
	const sdkPath = "example.com/greeter/sdk"
	files := linktest.PluginFiles("oldersdk", "strings", "strings.ToUpper(deps.Name)")
	files["go.mod"] = strings.Replace(files["go.mod"], sdkPath+" v0.4.0", sdkPath+" v0.3.0", 1)
	err := linktest.AddModule(sdkPath, "v0.3.0", map[string]string{
		"go.mod": "module " + sdkPath + "\n", "sdk.go": "package sdk\n",
	})
	return errors.Join(err, w.addModule("oldersdk", "v0.1.0", files))
}

// addPluginWithNewerLibrary has the scenario compile a plugin that needs words 0.3.0.
func (w *world) addPluginWithNewerLibrary() error {
	w.errorTexts["the library"], w.errorTexts["both versions"] = []string{wordsPath}, []string{"v0.2.0", "v0.3.0"}
	return w.addModule("newerlibrary", "v0.1.0",
		linktest.PluginFiles("newerlibrary", wordsPath, "words.Farewell(deps.Name)", wordsPath+" v0.3.0"))
}

// addPluginWithNewerIndirectLibrary has the scenario compile a plugin that needs words 0.3.0 only through phrases.
func (w *world) addPluginWithNewerIndirectLibrary() error {
	w.errorTexts["the library"], w.errorTexts["both versions"] = []string{wordsPath}, []string{"v0.2.0", "v0.3.0"}
	return w.addModule("newerindirect", "v0.1.0", linktest.PluginFiles("newerindirect", "example.com/phrases",
		"phrases.Welcome(deps.Name)", "example.com/phrases v0.1.0", wordsPath+" v0.3.0"))
}

// addPluginWhoseLibraryNeedsNewerLibrary has the scenario compile a plugin whose own library needs words 0.3.0.
func (w *world) addPluginWhoseLibraryNeedsNewerLibrary() error {
	w.errorTexts["the library"], w.errorTexts["both versions"] = []string{wordsPath}, []string{"v0.2.0", "v0.3.0"}
	const libraryPath = "example.com/sayings"
	err := linktest.AddModule(libraryPath, "v0.1.0", map[string]string{
		"go.mod":     "module " + libraryPath + "\n\ngo 1.27\n\nrequire " + wordsPath + " v0.3.0\n",
		"sayings.go": "package sayings\n\nimport \"" + wordsPath + "\"\n\nvar Text = words.Greeting\n",
	})
	return errors.Join(err, w.addModule("newerforlibrary", "v0.1.0",
		linktest.PluginFiles("newerforlibrary", libraryPath, "sayings.Text(deps.Name)", libraryPath+" v0.1.0")))
}

// addPluginWithoutRequirement has the scenario compile a plugin that imports a library no go.mod requires.
func (w *world) addPluginWithoutRequirement() error {
	const libraryPath = "example.com/verses"
	w.errorTexts["the library"] = []string{libraryPath}
	return w.addModule("norequirement", "v0.1.0", linktest.PluginFiles("norequirement", libraryPath, "verses.First()"))
}

// addPluginWithSystemLibrary has the scenario compile a plugin whose program starts only beside the file library.
func (w *world) addPluginWithSystemLibrary(library string) error {
	files := linktest.PluginFiles("needslibrary", "strings", "strings.ToUpper(deps.Name)")
	files["library.go"] = linktest.SourceNeedingSystemLibrary("needslibrary", library)
	return w.addModule("needslibrary", "v0.1.0", files)
}

// addPluginWithInternalImport has the scenario compile a plugin that imports an internal package of greeter.
func (w *world) addPluginWithInternalImport() error {
	const importPath = "example.com/greeter/internal/doorbell"
	w.errorTexts["the package"] = []string{importPath}
	return w.addModule("importsinternal", "v0.1.0",
		linktest.PluginFiles("importsinternal", importPath, "doorbell.Sound", "example.com/greeter v1.4.0"))
}

// addPluginWithProgramImport has the scenario compile a plugin that greets with the built-in plugin called name.
func (w *world) addPluginWithProgramImport(name string) error {
	importPath := "example.com/greeter/plugins/" + name
	w.errorTexts["the package"] = []string{importPath}
	greetingExpr := "func() string { plugin, _ := " + name + ".Register(deps); return plugin.Greeting() }()"
	return w.addModule("importsprogram", "v0.1.0",
		linktest.PluginFiles("importsprogram", importPath, greetingExpr, "example.com/greeter v1.4.0"))
}

// addPluginWithLinkname has the scenario compile a plugin that greets with a private variable of greeter.
func (w *world) addPluginWithLinkname() error {
	const variable = "example.com/greeter/internal/doorbell.doorCode"
	w.errorTexts["the package"], w.errorTexts["the variable"] = []string{"example.com/readsprivate"}, []string{variable}
	w.errorTexts["the file"], w.errorTexts["the line"] = []string{"text.go"}, []string{":5:"}
	files := linktest.PluginFiles("readsprivate", "strings", "strings.ToUpper(text)")
	files["text.go"] = linktest.SourceWithLinkname("readsprivate", variable)
	return w.addModule("readsprivate", "v0.1.0", files)
}

// addPluginWithAssembly has the scenario compile a plugin with a package written in assembly.
func (w *world) addPluginWithAssembly() error {
	const importPath = "example.com/assembly/sums"
	w.errorTexts["the package"] = []string{importPath}
	files := linktest.PluginFiles("assembly", importPath, "string(rune(sums.Seven()))")
	files["sums/sums.go"] = "package sums\n\nfunc Seven() int64\n"
	files["sums/seven.s"] = "TEXT ·Seven(SB), $0-8\n\tMOVQ $7, ret+0(FP)\n\tRET\n"
	return w.addModule("assembly", "v0.1.0", files)
}

// addPluginCallingUnknownFunction has the scenario compile a plugin that calls a function the SDK does not have.
func (w *world) addPluginCallingUnknownFunction() error {
	w.errorTexts["the file"], w.errorTexts["the line"] = []string{"compileerror.go"}, []string{":9:"}
	w.errorTexts["the function"] = []string{"sdk.Greting"}
	return w.addModule("compileerror", "v0.1.0",
		linktest.PluginFiles("compileerror", "strings", "sdk.Greting(strings.ToUpper(deps.Name))"))
}

// addPluginWithFrontend has the scenario compile a plugin whose manifest names a frontend beside its backend.
func (w *world) addPluginWithFrontend() error {
	files := linktest.PluginFiles("colors", "strings", "strings.ToUpper(deps.Name)")
	files["plugin.json"] = strings.Replace(files["plugin.json"], "{", `{"frontend": "@example/colors", `, 1)
	return w.addModule("colors", "v0.1.0", files)
}

// addPluginWithoutRegister has the scenario compile a plugin with no function Register.
func (w *world) addPluginWithoutRegister() error {
	w.errorTexts["the function"] = []string{"noregister.Register"}
	files := linktest.PluginFiles("noregister", "strings", "")
	files["noregister.go"] = "package noregister\n"
	return w.addModule("noregister", "v0.1.0", files)
}

// addPluginWithID has the scenario compile a plugin whose manifest gives it id.
func (w *world) addPluginWithID(id string) error {
	files := linktest.PluginFiles("builtinid", "strings", "strings.ToUpper(deps.Name)")
	files["plugin.json"] = linktest.PluginManifest(id, "0.1.0", "example.com/builtinid")
	return w.addModule("builtinid", "v0.1.0", files)
}

// addPluginWithOtherVersion has the scenario compile version of a plugin whose manifest names manifestVersion.
func (w *world) addPluginWithOtherVersion(version, manifestVersion string) error {
	w.errorTexts["both versions"] = []string{version, manifestVersion}
	files := linktest.PluginFiles("oldmanifest", "strings", "strings.ToUpper(deps.Name)")
	files["plugin.json"] = linktest.PluginManifest("oldmanifest", manifestVersion, "example.com/oldmanifest")
	return w.addModule("oldmanifest", "v"+version, files)
}

// compilePlugin compiles the plugin of the scenario and keeps its checksum.
func (w *world) compilePlugin(ctx context.Context) {
	folder := w.newPath("plugin")
	w.err = compile.WritePlugin(ctx, w.pluginSource, folder)
	if plugin, err := link.ReadPlugin(folder); err == nil {
		w.pluginFolders[plugin.ID], w.checksums = folder, append(w.checksums, plugin.Checksum)
	}
}

// compilePluginBeside compiles the plugin of the scenario with the library versions of the plugin called name.
func (w *world) compilePluginBeside(ctx context.Context, name string) error {
	plugin, err := link.ReadPlugin(w.pluginFolders[name])
	if err != nil {
		return err
	}
	w.pluginSource.LibraryVersions = plugin.ModuleVersions()
	w.compilePlugin(ctx)
	return nil
}

// compilePluginTwice compiles the plugin of the scenario into two folders.
func (w *world) compilePluginTwice(ctx context.Context) {
	w.compilePlugin(ctx)
	if w.err == nil {
		w.compilePlugin(ctx)
	}
}

// checkPoemsPackages checks that the compiled plugin poems holds its two packages and its library.
func (w *world) checkPoemsPackages() error {
	if w.err != nil {
		return w.err
	}
	plugin, err := filelist.ReadPlugin(w.pluginFolders["poems"])
	if err != nil {
		return err
	}
	got := slices.Sorted(maps.Keys(plugin.Archives))
	if want := []string{"example.com/poems", "example.com/poems/lines", "example.com/verses"}; !slices.Equal(got, want) {
		return fmt.Errorf("the plugin holds the packages %q, want %q", got, want)
	}
	return nil
}

// checkCompiledPluginPrints checks that a program linked with the plugin the scenario compiled prints text.
func (w *world) checkCompiledPluginPrints(ctx context.Context, text string) error {
	if w.err != nil {
		return w.err
	}
	w.linkPlugins(ctx, linktest.Variables, slices.Collect(maps.Keys(w.pluginFolders))...)
	return w.checkProgramPrints(text)
}

// checkBothPluginsUseVerses checks that one program greets with poems and songs, both with version of verses.
func (w *world) checkBothPluginsUseVerses(ctx context.Context, version string) error {
	if w.err != nil {
		return w.err
	}
	w.linkPlugins(ctx, linktest.Variables, "poems", "songs")
	verse := "Roses are red, says verses " + version + "."
	return w.checkProgramPrints("poems says: "+verse, "songs says: La la la. "+verse)
}

// bindCompileSteps binds the steps that compile a plugin.
func bindCompileSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the store of the program "greeter" 1\.4\.0$`, w.useSharedStore)
	sc.Step(`^the module of the plugin "poems"(?:, with all three)?$`, func() { w.useModule("poems", "v0.3.0") })
	sc.Step(`^the module of the plugin "([^"]*)", which asks for version ([0-9.]+) of it$`, w.useModuleWithVerses)
	sc.Step(`^a plugin that asks for an older version of a library the program uses$`,
		func() { w.useModule("hello", "v0.1.0") })
	sc.Step(`^a plugin that asks for an older version of the SDK$`, w.addPluginWithOlderSDK)
	sc.Step(`^a plugin that uses such a package$`, func() { w.useModule("letters", "v0.1.0") })
	sc.Step(`^a plugin that asks for a newer version of a library the program uses$`, w.addPluginWithNewerLibrary)
	sc.Step(`^a plugin that asks for a newer version of a library that only a library of the program uses$`,
		w.addPluginWithNewerIndirectLibrary)
	sc.Step(`^a plugin with a library that asks for a newer version of a library the program uses$`,
		w.addPluginWhoseLibraryNeedsNewerLibrary)
	sc.Step(`^a plugin that imports a library no go\.mod requires$`, w.addPluginWithoutRequirement)
	sc.Step(`^a plugin that needs "([^"]*)" on the machine the program runs on$`, w.addPluginWithSystemLibrary)
	sc.Step(`^a plugin that imports an internal package of the program$`, w.addPluginWithInternalImport)
	sc.Step(`^a plugin that imports the package of the built-in plugin "([^"]*)"$`, w.addPluginWithProgramImport)
	sc.Step(`^a plugin with a linkname line for a private variable of the program$`, w.addPluginWithLinkname)
	sc.Step(`^a plugin with an assembly file$`, w.addPluginWithAssembly)
	sc.Step(`^a plugin that calls a function the SDK does not have$`, w.addPluginCallingUnknownFunction)
	sc.Step(`^a plugin whose manifest names a frontend$`, w.addPluginWithFrontend)
	sc.Step(`^a plugin without the function "Register"$`, w.addPluginWithoutRegister)
	sc.Step(`^a plugin with the id of the built-in plugin "([^"]*)"$`, w.addPluginWithID)
	sc.Step(`^version ([0-9.]+) of a plugin whose manifest says ([0-9.]+)$`, w.addPluginWithOtherVersion)
	sc.Step(`^it is compiled against the store$`, w.compilePlugin)
	sc.Step(`^it is compiled against the store with the library versions of "([^"]*)"$`, w.compilePluginBeside)
	sc.Step(`^it is compiled against the store twice$`, w.compilePluginTwice)
	sc.Step(`^the compiled plugin holds its two packages and the library$`, w.checkPoemsPackages)
	sc.Step(`^a program linked with both greets with version ([0-9.]+) of the library$`, w.checkBothPluginsUseVerses)
	sc.Step(`^a program linked with it greets with the text of the embedded file$`,
		func(ctx context.Context) error { return w.checkCompiledPluginPrints(ctx, greetings["poems"]) })
	sc.Step(`^a program linked with it uses the program's version$`,
		func(ctx context.Context) error { return w.checkCompiledPluginPrints(ctx, greetings["hello"]) })
	sc.Step(`^a program linked with it greets with the text of the plugin$`,
		func(ctx context.Context) error { return w.checkCompiledPluginPrints(ctx, greetings["oldersdk"]) })
	sc.Step(`^a program linked with it greets with the text of that package$`,
		func(ctx context.Context) error { return w.checkCompiledPluginPrints(ctx, greetings["letters"]) })
}
