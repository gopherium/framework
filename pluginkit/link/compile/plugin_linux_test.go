// SPDX-License-Identifier: Apache-2.0

package compile_test

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/link"
	"github.com/gopherium/framework/pluginkit/link/compile"
	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/linktest"
)

// readStore returns the store of greeter 1.4.0 the tests of plugins share.
func readStore(t *testing.T) *filelist.Store {
	t.Helper()
	folder, err := linktest.StoreFolder()
	if err != nil {
		t.Fatal(err)
	}
	store, err := filelist.ReadStore(folder)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// writePlugin compiles version of the plugin module path against store into a new folder and returns the plugin.
func writePlugin(t *testing.T, store *filelist.Store, path, version string) *filelist.Plugin {
	t.Helper()
	return writePluginOf(t, compile.PluginSource{StoreFolder: store.Folder, ModulePath: path, Version: version})
}

// writePluginOf compiles the plugin of source into a new folder and returns the plugin.
func writePluginOf(t *testing.T, source compile.PluginSource) *filelist.Plugin {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "plugin")
	if err := compile.WritePlugin(t.Context(), source, folder); err != nil {
		t.Fatal(err)
	}
	plugin, err := filelist.ReadPlugin(folder)
	if err != nil {
		t.Fatal(err)
	}
	return plugin
}

// modulesOf returns each module the plugin brings with its version, by path.
func modulesOf(plugin *filelist.Plugin) []string {
	var modules []string
	for _, module := range plugin.Modules {
		modules = append(modules, module.Path+" "+module.Version)
	}
	return modules
}

func TestAPluginHoldsOnlyThePackagesItBrings(t *testing.T) {
	t.Parallel()
	store := readStore(t)

	plugin := writePlugin(t, store, "example.com/poems", "v0.3.0")

	packages := slices.Sorted(maps.Keys(plugin.Archives))
	wantPackages := []string{"example.com/poems", "example.com/poems/lines", "example.com/verses"}
	if !slices.Equal(packages, wantPackages) {
		t.Errorf("the plugin holds the packages %q, want %q", packages, wantPackages)
	}
	got := []string{plugin.ProgramVersion, plugin.StoreChecksum, plugin.Manifest.ID, plugin.Manifest.Version}
	if want := []string{"1.4.0", store.Checksum, "poems", "0.3.0"}; !slices.Equal(got, want) {
		t.Errorf("the program, the store and the plugin are %q, want %q", got, want)
	}
}

func TestAPluginNamesTheModulesItBrings(t *testing.T) {
	t.Parallel()

	plugin := writePlugin(t, readStore(t), "example.com/poems", "v0.3.0")

	for _, module := range plugin.Modules {
		if !strings.HasPrefix(module.Sum, "h1:") {
			t.Errorf("the sum of %s is %q, want one of Go's", module.Path, module.Sum)
		}
	}
	got, want := modulesOf(plugin), []string{"example.com/poems v0.3.0", "example.com/verses v0.2.0"}
	if !slices.Equal(got, want) {
		t.Errorf("the plugin names the modules %q, want %q", got, want)
	}
}

func TestTheSamePluginGivesTheSameFiles(t *testing.T) {
	t.Parallel()
	store := readStore(t)

	firstPlugin := writePlugin(t, store, "example.com/poems", "v0.3.0")
	secondPlugin := writePlugin(t, store, "example.com/poems", "v0.3.0")

	if firstPlugin.Checksum != secondPlugin.Checksum {
		t.Errorf("one plugin compiled twice has the checksums %s and %s", firstPlugin.Checksum, secondPlugin.Checksum)
	}
}

// rejectedPlugin is a plugin that WritePlugin rejects, and what its error is and holds.
type rejectedPlugin struct {
	id, importPath, greetingExpr string
	modules                      []string
	// changedFiles replace files of a plugin that fits, and an empty text leaves the file out.
	changedFiles map[string]string
	// libraryVersions are the versions of the modules other plugins bring.
	libraryVersions map[string]string
	wantErr         error
	wantTexts       []string
}

// source returns what the plugin is compiled from against store, after its module is served.
func (p rejectedPlugin) source(t *testing.T, store *filelist.Store) compile.PluginSource {
	t.Helper()
	importPath, greetingExpr := cmp.Or(p.importPath, "strings"), cmp.Or(p.greetingExpr, "strings.ToUpper(deps.Name)")
	files := linktest.PluginFiles(p.id, importPath, greetingExpr, p.modules...)
	maps.Copy(files, p.changedFiles)
	maps.DeleteFunc(files, func(_, text string) bool { return text == "" })
	if err := linktest.AddModule("example.com/"+p.id, "v0.1.0", files); err != nil {
		t.Fatal(err)
	}
	return compile.PluginSource{
		StoreFolder: store.Folder, ModulePath: "example.com/" + p.id, Version: "v0.1.0", LibraryVersions: p.libraryVersions,
	}
}

// checkPluginsAreRejected checks that WritePlugin rejects each of plugins and leaves no folder.
func checkPluginsAreRejected(t *testing.T, plugins map[string]rejectedPlugin) {
	t.Helper()
	store := readStore(t)
	for name, plugin := range plugins {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source, folder := plugin.source(t, store), filepath.Join(t.TempDir(), "plugin")

			err := compile.WritePlugin(t.Context(), source, folder)

			checkErrorMentions(t, err, append(plugin.wantTexts, "compile: ")...)
			if plugin.wantErr != nil && !errors.Is(err, plugin.wantErr) {
				t.Errorf("WritePlugin() = %v, want %v", err, plugin.wantErr)
			}
			if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the folder of the plugin answers %v, want %v", err, fs.ErrNotExist)
			}
		})
	}
}

func TestAPluginThatNeedsANewerLibraryIsRejected(t *testing.T) {
	t.Parallel()
	err := errors.Join(
		linktest.AddModule("example.com/sayings", "v0.1.0", map[string]string{
			"go.mod": "module example.com/sayings\n\ngo 1.27\n\nrequire example.com/words v0.3.0\n",
			"sayings.go": "package sayings\n\nimport \"example.com/words\"\n\n" +
				"func Text(name string) string { return words.Greeting(name) }\n",
		}),
		linktest.AddModule("example.com/words", "v0.4.0", map[string]string{
			"go.mod": "module example.com/words\n", "letters/letters.go": "package letters\n",
		}),
		linktest.AddModule("example.com", "v0.1.0", map[string]string{
			"go.mod":         "module example.com\n",
			"words/words.go": "package words\n\nfunc Greeting(name string) string { return name }\n",
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"it needs a newer version of a library of the program": {
			id: "newerlibrary", importPath: "example.com/words", greetingExpr: "words.Farewell(deps.Name)",
			modules: []string{"example.com/words v0.3.0"},
			wantErr: compile.ErrNewerModuleNeeded, wantTexts: []string{"example.com/words", "v0.2.0", "v0.3.0"},
		},
		"it needs a newer version of a library only a library of the program uses": {
			id: "newerindirect", importPath: "example.com/phrases", greetingExpr: "phrases.Welcome(deps.Name)",
			modules: []string{"example.com/phrases v0.1.0", "example.com/words v0.3.0"},
			wantErr: compile.ErrNewerModuleNeeded, wantTexts: []string{"example.com/words", "v0.2.0", "v0.3.0"},
		},
		"a library it brings needs a newer version of a library of the program": {
			id: "newerforlibrary", importPath: "example.com/sayings", greetingExpr: "sayings.Text(deps.Name)",
			modules: []string{"example.com/sayings v0.1.0"},
			wantErr: compile.ErrNewerModuleNeeded, wantTexts: []string{"example.com/words", "v0.2.0", "v0.3.0"},
		},
		"it needs a package that moved to another module": {
			id: "movedpackage", importPath: "example.com/words", greetingExpr: "words.Greeting(deps.Name)",
			modules:   []string{"example.com v0.1.0", "example.com/words v0.4.0"},
			wantErr:   compile.ErrNewerModuleNeeded,
			wantTexts: []string{"example.com v0.1.0", "the package example.com/words from another module"},
		},
	})
}

func TestAPluginThatNeedsAnotherMachineIsRejected(t *testing.T) {
	t.Parallel()
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"it is written for a newer Go": {
			id: "newergo", changedFiles: map[string]string{
				"go.mod": "module example.com/newergo\n\ngo 1.99.0\n\nrequire example.com/greeter/sdk v0.4.0\n",
			},
			wantTexts: []string{"requires go >= 1.99", "GOTOOLCHAIN=go1."},
		},
		"it needs a library of the machine": {
			id: "needslibrary", changedFiles: map[string]string{
				"library.go": linktest.SourceNeedingSystemLibrary("needslibrary", "libexample.so.1"),
			},
			wantTexts: []string{"libexample.so.1"},
		},
		"it needs a function of the machine and names no library": {
			id: "needsloader", changedFiles: map[string]string{
				"loader.go": "package needsloader\n\nimport _ \"unsafe\"\n\n//go:cgo_import_dynamic puts puts \"\"\n",
			},
			wantTexts: []string{"the program needs the loader"},
		},
	})
}

func TestAPluginThatImportsAPackageOutOfItsReachIsRejected(t *testing.T) {
	t.Parallel()
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"it imports an internal package of the program": {
			id: "importsinternal", importPath: "example.com/greeter/internal/doorbell", greetingExpr: "doorbell.Sound",
			modules:   []string{"example.com/greeter v1.4.0"},
			wantTexts: []string{"internal", "example.com/greeter/internal/doorbell"},
		},
		"it imports a package of the program outside its SDK": {
			id: "importsprogram", importPath: "example.com/greeter/plugins/welcome", greetingExpr: welcomeGreetingExpr,
			modules:   []string{"example.com/greeter v1.4.0"},
			wantTexts: []string{"example.com/greeter/plugins/welcome", "SDK"},
		},
		"it imports a package of the SDK the store does not hold": {
			id: "importsletters", importPath: "example.com/greeter/sdk/letters", greetingExpr: "letters.First",
			wantTexts: []string{"example.com/greeter/sdk/letters", "store"},
		},
		"it imports a standard package the store does not hold": {
			id: "importsarchivetar", importPath: "archive/tar", greetingExpr: "tar.ErrHeader.Error()",
			wantTexts: []string{"archive/tar", "store"},
		},
	})
}

func TestAPluginWithALinknameLineOutOfItsReachIsRejected(t *testing.T) {
	t.Parallel()
	const doorCode = "example.com/greeter/internal/doorbell.doorCode"
	const welcomeText = "example.com/greeter/plugins/welcome.text"
	err := errors.Join(
		linktest.AddModule("example.com/doorcodes", "v0.0.9", map[string]string{
			"go.mod":  "module example.com/doorcodes\n\ngo 1.27\n",
			"text.go": "package doorcodes\n\nfunc First() string { return \"\" }\n",
		}),
		linktest.AddModule("example.com/doorcodes", "v0.1.0", map[string]string{
			"go.mod":  "module example.com/doorcodes\n\ngo 1.27\n",
			"text.go": linktest.SourceWithLinkname("doorcodes", doorCode) + "\nfunc First() string { return text }\n",
		}),
		linktest.AddModule("example.com/greeter/plugins", "v0.1.0", map[string]string{
			"go.mod":        "module example.com/greeter/plugins\n\ngo 1.27\n",
			"texts/text.go": linktest.SourceWithLinkname("texts", welcomeText) + "\nfunc First() string { return text }\n",
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"the plugin names a private variable of the program": {
			id: "readsprivate", changedFiles: map[string]string{
				"text.go": linktest.SourceWithLinkname("readsprivate", doorCode),
			},
			wantTexts: []string{"the package example.com/readsprivate", doorCode, "text.go:5:1"},
		},
		"the plugin names a private variable of the program after a carriage return": {
			id: "readsaftercr", changedFiles: map[string]string{
				"text.go": strings.Replace(linktest.SourceWithLinkname("readsaftercr", doorCode), " "+doorCode, "\r"+doorCode, 1),
			},
			wantTexts: []string{"the package example.com/readsaftercr", doorCode, "text.go:5:1"},
		},
		"a library the plugin brings names a private variable of the program": {
			id: "libraryreadsprivate", importPath: "example.com/doorcodes", greetingExpr: "doorcodes.First()",
			modules:   []string{"example.com/doorcodes v0.1.0"},
			wantTexts: []string{"the package example.com/doorcodes", doorCode, "text.go:5:1"},
		},
		"the version of a library other plugins bring names a private variable of the program": {
			id: "othersreadprivate", importPath: "example.com/doorcodes", greetingExpr: "doorcodes.First()",
			modules:         []string{"example.com/doorcodes v0.0.9"},
			libraryVersions: map[string]string{"example.com/doorcodes": "v0.1.0"},
			wantTexts:       []string{"the package example.com/doorcodes", doorCode, "text.go:5:1"},
		},
		"a library whose path lies below the program names a private variable of the program": {
			id: "nestedreadsprivate", importPath: "example.com/greeter/plugins/texts", greetingExpr: "texts.First()",
			modules:   []string{"example.com/greeter/plugins v0.1.0"},
			wantTexts: []string{"the package example.com/greeter/plugins/texts", welcomeText, "text.go:5:1"},
		},
	})
}

func TestAPluginWithLinknameLinesInItsReachStillFits(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	files := linktest.PluginFiles("linksitself", "example.com/linksitself/texts", "texts.Title + text")
	files["text.go"] = linktest.SourceWithLinkname("linksitself", "example.com/linksitself/texts.first")
	files["texts/texts.go"] = sourceWithLinknamesInReach
	if err := linktest.AddModule("example.com/linksitself", "v0.1.0", files); err != nil {
		t.Fatal(err)
	}

	plugin := writePlugin(t, store, "example.com/linksitself", "v0.1.0")

	got, want := len(plugin.Archives), 2
	if got != want {
		t.Errorf("the plugin holds %d packages, want %d", got, want)
	}
}

// sourceWithLinknamesInReach is a package that calls a function of the runtime and marks a variable for its own module.
const sourceWithLinknamesInReach = `package texts

import _ "unsafe"

const Title = "The first text: "

//go:linkname first
var first = "a line"

//go:linkname nanotime runtime.nanotime
func nanotime() int64

var startTime = nanotime()
`

func TestAPluginWithALibraryNoGoModRequiresIsRejected(t *testing.T) {
	t.Parallel()
	err := errors.Join(
		linktest.AddModule("example.com/unrequired", "v0.1.0", map[string]string{
			"go.mod": "module example.com/unrequired\n", "unrequired.go": "package unrequired\n\nconst Text = \"\"\n",
		}),
		linktest.AddModule("example.com/questions", "v0.1.0", map[string]string{
			"go.mod":       "module example.com/questions\n\ngo 1.27\n\nrequire example.com/answers v0.1.0\n",
			"questions.go": "package questions\n\nimport \"example.com/answers\"\n\nconst Text = answers.Text\n",
		}),
		linktest.AddModule("example.com/answers", "v0.1.0", map[string]string{
			"go.mod":     "module example.com/answers\n\ngo 1.27\n\nrequire example.com/questions v0.1.0\n",
			"answers.go": "package answers\n\nconst Text = \"\"\n",
		}),
		linktest.AddModule("example.com/ballads", "v0.1.0", map[string]string{
			"go.mod": "module example.com/ballads\n\ngo 1.27\n", "ballads.go": "package ballads\n\nconst Text = \"\"\n",
		}),
		linktest.AddModule("example.com/ballads", "v0.2.0", map[string]string{
			"go.mod":           "module example.com/ballads\n\ngo 1.27\n",
			"ballads.go":       "package ballads\n\nimport \"example.com/unrequired\"\n\nconst Text = unrequired.Text\n",
			"encore/encore.go": "package encore\n\nconst Text = \"\"\n",
		}),
		linktest.AddModule("example.com/concert", "v0.1.0", map[string]string{
			"go.mod":     "module example.com/concert\n\ngo 1.27\n\nrequire example.com/ballads v0.2.0\n",
			"concert.go": "package concert\n\nimport \"example.com/ballads\"\n\nconst Text = ballads.Text\n",
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"it imports a library its go.mod does not require": {
			id: "norequirement", importPath: "example.com/unrequired", greetingExpr: "unrequired.Text",
			wantTexts: []string{"that a go.mod requires", "package example.com/unrequired:"},
		},
		"it imports one of two libraries that require each other and requires neither": {
			id: "unrequiredpair", importPath: "example.com/questions", greetingExpr: "questions.Text",
			wantTexts: []string{"that a go.mod requires", "package example.com/questions:"},
		},
		"it imports a package only a newer version of its library has": {
			id: "laterpackage", importPath: "example.com/ballads/encore", greetingExpr: "encore.Text",
			modules:   []string{"example.com/ballads v0.1.0"},
			wantTexts: []string{"that a go.mod requires", "package example.com/ballads/encore:"},
		},
		"the version of a library it gets imports a library no go.mod requires": {
			id: "unrequiredindirect", importPath: "example.com/concert", greetingExpr: "concert.Text",
			modules:   []string{"example.com/concert v0.1.0", "example.com/ballads v0.1.0"},
			wantTexts: []string{"that a go.mod requires", "package example.com/unrequired:"},
		},
		"the version of a library other plugins bring imports a library no go.mod requires": {
			id: "unrequiredbyothers", importPath: "example.com/ballads", greetingExpr: "ballads.Text",
			modules:         []string{"example.com/ballads v0.1.0"},
			libraryVersions: map[string]string{"example.com/ballads": "v0.2.0"},
			wantTexts:       []string{"that a go.mod requires", "package example.com/unrequired:"},
		},
	})
}

func TestAPluginWithFilesThatDoNotFitIsRejected(t *testing.T) {
	t.Parallel()
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"it holds assembly": {
			id: "assembly", importPath: "example.com/assembly/sums", greetingExpr: "string(rune(sums.Seven()))",
			changedFiles: map[string]string{
				"sums/sums.go": "package sums\n\nfunc Seven() int64\n",
				"sums/seven.s": "TEXT ·Seven(SB), $0-8\n\tMOVQ $7, ret+0(FP)\n\tRET\n",
			},
			wantTexts: []string{"example.com/assembly/sums", "seven.s"},
		},
		"it holds a package of tests alone": {
			id: "onlytests", importPath: "example.com/onlytests/checks", greetingExpr: "checks.Text",
			changedFiles: map[string]string{"checks/checks_test.go": "package checks\n\nconst Text = \"\"\n"},
			wantTexts:    []string{"example.com/onlytests/checks", "no Go files but tests"},
		},
		"it holds a file with the name of a list of arguments": {
			id: "argumentfile", changedFiles: map[string]string{"@arguments.go": "package argumentfile\n"},
			wantTexts: []string{"invalid input file name", "@arguments.go"},
		},
		"it embeds a file outside its module": {
			id: "embedsoutside", changedFiles: map[string]string{"embedsoutside.go": sourceEmbeddingOutsideFile},
			wantTexts: []string{"../../outside.txt", "invalid pattern"},
		},
		"it holds an object file": {
			id: "objectfile", changedFiles: map[string]string{"data.syso": "an object file"},
			wantTexts: []string{"example.com/objectfile", "data.syso"},
		},
		"it is a program": {
			id: "mainpackage", changedFiles: map[string]string{"mainpackage.go": "package main\n\nfunc main() {}\n"},
			wantTexts: []string{"example.com/mainpackage", "program"},
		},
	})
}

func TestAPluginWithCodeThatDoesNotFitIsRejected(t *testing.T) {
	t.Parallel()
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"it does not compile": {
			id: "compileerror", importPath: "example.com/words", greetingExpr: "words.Greting(deps.Name)",
			modules:   []string{"example.com/words v0.2.0"},
			wantTexts: []string{"the package example.com/compileerror", "compileerror.go:9:39", "undefined: words.Greting"},
		},
		"it uses a function the program's version of a library no longer has": {
			id: "lostfunction", importPath: "example.com/words", greetingExpr: "words.OldGreeting(deps.Name)",
			modules:   []string{"example.com/words v0.1.0"},
			wantTexts: []string{"undefined: words.OldGreeting", "with the libraries it gets for version 1.4.0"},
		},
		"it declares a function with no body": {
			id: "missingbody", changedFiles: map[string]string{"sums.go": "package missingbody\n\nfunc sum() int\n"},
			wantTexts: []string{"sums.go:3:6", "missing function body"},
		},
		"it uses a function the runtime keeps to itself": {
			id: "usesruntime", changedFiles: map[string]string{"usesruntime.go": sourceCallingRuntime},
			wantTexts: []string{"version 1.4.0", "example.com/usesruntime", "runtime.schedtrace"},
		},
		"it registers nothing": {
			id: "noregister", changedFiles: map[string]string{"noregister.go": "package noregister\n"},
			wantTexts: []string{"version 1.4.0", "undefined: noregister.Register"},
		},
	})
}

func TestAPluginWithAManifestThatDoesNotFitIsRejected(t *testing.T) {
	t.Parallel()
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"it has no manifest": {
			id: "nomanifest", changedFiles: map[string]string{"plugin.json": ""}, wantTexts: []string{"plugin.json"},
		},
		"its manifest names another version": {
			id: "oldmanifest", changedFiles: map[string]string{
				"plugin.json": linktest.PluginManifest("oldmanifest", "0.0.9", "example.com/oldmanifest"),
			},
			wantTexts: []string{`"0.0.9"`, "v0.1.0"},
		},
		"its manifest names its version with a v": {
			id: "vversion", changedFiles: map[string]string{
				"plugin.json": linktest.PluginManifest("vversion", "v0.1.0", "example.com/vversion"),
			},
			wantTexts: []string{`"v0.1.0"`, `needs "0.1.0"`},
		},
		"its manifest names no code": {
			id: "nobackend", changedFiles: map[string]string{
				"plugin.json": `{"id": "nobackend", "name": "No code", "version": "0.1.0", "frontend": "@example/nobackend"}`,
			},
			wantTexts: []string{"it names no backend"},
		},
		"its manifest names code for the browser": {
			id: "withfrontend", changedFiles: map[string]string{
				"plugin.json": `{"id": "withfrontend", "name": "Colors", "version": "0.1.0",` +
					` "backend": "example.com/withfrontend", "frontend": "@example/withfrontend"}`,
			},
			wantTexts: []string{"a frontend", "only Go packages"},
		},
		"its manifest names screens": {
			id: "withscreens", changedFiles: map[string]string{
				"plugin.json": `{"id": "withscreens", "name": "Tables", "version": "0.1.0",` +
					` "backend": "example.com/withscreens", "screens": "@example/withscreens/screens"}`,
			},
			wantTexts: []string{"screens", "only Go packages"},
		},
		"its id is that of a built-in plugin": {
			id: "builtinid", changedFiles: map[string]string{
				"plugin.json": linktest.PluginManifest("welcome", "0.1.0", "example.com/builtinid"),
			},
			wantErr: link.ErrPluginConflict, wantTexts: []string{"welcome"},
		},
		"its id is reserved by the program": {
			id: "reservedid", changedFiles: map[string]string{
				"plugin.json": linktest.PluginManifest("account", "0.1.0", "example.com/reservedid"),
			},
			wantTexts: []string{"account", "reserved"},
		},
	})
}

func TestAPluginWhoseManifestNamesOtherCodeIsRejected(t *testing.T) {
	t.Parallel()
	err := linktest.AddModule("example.com/laterbackend", "v0.2.0", map[string]string{
		"go.mod": "module example.com/laterbackend\n", "plugin/plugin.go": "package plugin\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"its manifest names code of another module": {
			id: "otherbackend", modules: []string{"example.com/verses v0.2.0"}, changedFiles: map[string]string{
				"plugin.json": linktest.PluginManifest("otherbackend", "0.1.0", "example.com/verses"),
			},
			wantTexts: []string{"example.com/verses", "example.com/otherbackend"},
		},
		"its manifest names code only a newer version of the module has": {
			id: "laterbackend", changedFiles: map[string]string{
				"plugin.json": linktest.PluginManifest("laterbackend", "0.1.0", "example.com/laterbackend/plugin"),
			},
			wantTexts: []string{"example.com/laterbackend/plugin", "example.com/laterbackend@v0.1.0"},
		},
		"its manifest names an internal package as its code": {
			id: "internalbackend", changedFiles: map[string]string{
				"internal/internal.go": "package internal\n",
				"plugin.json":          linktest.PluginManifest("internalbackend", "0.1.0", "example.com/internalbackend/internal"),
			},
			wantTexts: []string{"use of internal package example.com/internalbackend/internal not allowed"},
		},
		"its manifest names a flag as its code": {
			id: "flagbackend", changedFiles: map[string]string{
				"plugin.json": linktest.PluginManifest("flagbackend", "0.1.0", "-toolexec=/bin/false"),
			},
			wantTexts: []string{"-toolexec=/bin/false", "invalid import path"},
		},
		"its manifest names every package of the module as its code": {
			id: "patternbackend", changedFiles: map[string]string{
				"plugin.json": linktest.PluginManifest("patternbackend", "0.1.0", "example.com/patternbackend/..."),
			},
			wantTexts: []string{"example.com/patternbackend/..."},
		},
	})
}

// welcomeGreetingExpr is a Go expression for the greeting of the built-in plugin of greeter.
const welcomeGreetingExpr = "func() string { plugin, _ := welcome.Register(deps); return plugin.Greeting() }()"

// sourceEmbeddingOutsideFile is a plugin that embeds a file from beside the folder of its module.
const sourceEmbeddingOutsideFile = `package embedsoutside

import _ "embed"

//go:embed ../../outside.txt
var text string
`

// sourceCallingRuntime is a plugin that calls a function of the runtime by its name in the program.
const sourceCallingRuntime = `package usesruntime

import (
	_ "unsafe"

	"example.com/greeter/sdk"
)

//go:linkname schedtrace runtime.schedtrace
func schedtrace(isDetailed bool)

func Register(deps sdk.Deps) (sdk.Plugin, error) {
	schedtrace(false)
	return sdk.New("usesruntime", deps.Name), nil
}
`

func TestAPluginThatOnlyNamesANewerVersionStillFits(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	files := linktest.PluginFiles("newerunused", "strings", "strings.ToUpper(deps.Name)", "example.com/words v0.3.0")
	if err := linktest.AddModule("example.com/newerunused", "v0.1.0", files); err != nil {
		t.Fatal(err)
	}

	plugin := writePlugin(t, store, "example.com/newerunused", "v0.1.0")

	if got := slices.Collect(maps.Keys(plugin.Archives)); !slices.Equal(got, []string{"example.com/newerunused"}) {
		t.Errorf("the plugin holds the packages %q, want example.com/newerunused alone", got)
	}
}

func TestAPluginMadeForAnOlderSDKStillFits(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	files := linktest.PluginFiles("oldersdk", "strings", "strings.ToUpper(deps.Name)")
	files["go.mod"] = strings.Replace(files["go.mod"], "sdk v0.4.0", "sdk v0.3.0", 1)
	err := errors.Join(
		linktest.AddModule("example.com/greeter/sdk", "v0.3.0", map[string]string{
			"go.mod": "module example.com/greeter/sdk\n", "sdk.go": "package sdk\n",
		}),
		linktest.AddModule("example.com/oldersdk", "v0.1.0", files),
	)
	if err != nil {
		t.Fatal(err)
	}

	plugin := writePlugin(t, store, "example.com/oldersdk", "v0.1.0")

	if got := slices.Collect(maps.Keys(plugin.Archives)); !slices.Equal(got, []string{"example.com/oldersdk"}) {
		t.Errorf("the plugin holds the packages %q, want example.com/oldersdk alone", got)
	}
}

func TestALibraryOfAPluginHasTheVersionItsOtherLibraryNeeds(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	files := linktest.PluginFiles("unevenlibraries", "example.com/recital", "recital.First()",
		"example.com/recital v0.1.0", "example.com/verses v0.2.0")
	err := errors.Join(
		linktest.AddModule("example.com/recital", "v0.1.0", map[string]string{
			"go.mod":     "module example.com/recital\n\ngo 1.27\n\nrequire example.com/verses v0.3.0\n",
			"recital.go": "package recital\n\nimport \"example.com/verses\"\n\nfunc First() string { return verses.First() }\n",
		}),
		linktest.AddModule("example.com/unevenlibraries", "v0.1.0", files),
	)
	if err != nil {
		t.Fatal(err)
	}

	plugin := writePlugin(t, store, "example.com/unevenlibraries", "v0.1.0")

	isNewerVerses := func(m filelist.Module) bool { return m.Path == "example.com/verses" && m.Version == "v0.3.0" }
	if !slices.ContainsFunc(plugin.Modules, isNewerVerses) {
		t.Errorf("the plugin names the modules %v, want example.com/verses v0.3.0 among them", plugin.Modules)
	}
}

func TestAPluginGetsTheLibraryVersionsOtherPluginsBring(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	err := errors.Join(
		addLibrary("tenors", "v0.1.0", ""),
		addLibrary("tenors", "v0.2.0", ""),
		addLibrary("altos", "v0.1.0", "example.com/tenors v0.2.0"),
		addLibrary("altos", "v0.2.0", ""),
		addLibrary("choir", "v0.1.0", "example.com/tenors v0.2.0"),
		addLibrary("choir", "v0.2.0", "example.com/altos v0.1.0"),
		linktest.AddModule("example.com/olderchoir", "v0.1.0",
			linktest.PluginFiles("olderchoir", "example.com/choir", "choir.Text", "example.com/choir v0.1.0")),
		linktest.AddModule("example.com/basses", "v0.1.0", map[string]string{
			"go.mod":    "module example.com/basses\n\ngo 1.27\n",
			"basses.go": "package basses\n\nconst Text = \"\"\n\nfunc seven() int64\n",
			"seven.s":   "TEXT ·seven(SB), $0-8\n\tMOVQ $7, ret+0(FP)\n\tRET\n",
		}),
		addLibrary("basses", "v0.2.0", ""),
		linktest.AddModule("example.com/olderbasses", "v0.1.0",
			linktest.PluginFiles("olderbasses", "example.com/basses", "basses.Text", "example.com/basses v0.1.0")),
		addLibrary("trios", "v0.1.0", ""),
		linktest.AddModule("example.com/trios", "v0.2.0", map[string]string{
			"go.mod":   "module example.com/trios\n\ngo 1.27\n\nrequire example.com/words v0.3.0\n",
			"trios.go": "package trios\n\nconst Text = \"\"\n",
		}),
		addLibrary("duets", "v0.1.0", "example.com/trios v0.1.0"),
		linktest.AddModule("example.com/duets", "v0.2.0", map[string]string{
			"go.mod":   "module example.com/duets\n\ngo 1.27\n\nrequire example.com/words v0.2.0\n",
			"duets.go": "package duets\n\nimport _ \"example.com/words\"\n\nconst Text = \"\"\n",
		}),
		addLibrary("solos", "v0.1.0", "example.com/duets v0.1.0"),
		linktest.AddModule("example.com/olderduets", "v0.1.0",
			linktest.PluginFiles("olderduets", "example.com/solos", "solos.Text", "example.com/solos v0.1.0")),
	)
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		modulePath, version string
		libraryVersions     map[string]string
		wantModules         []string
	}{
		"a newer version of its library": {
			modulePath: "example.com/poems", version: "v0.3.0",
			libraryVersions: map[string]string{"example.com/verses": "v0.3.0"},
			wantModules:     []string{"example.com/poems v0.3.0", "example.com/verses v0.3.0"},
		},
		"a newer version of its library, which needs other libraries": {
			modulePath: "example.com/olderchoir", version: "v0.1.0",
			libraryVersions: map[string]string{
				"example.com/altos": "v0.2.0", "example.com/choir": "v0.2.0", "example.com/tenors": "v0.1.0",
			},
			wantModules: []string{"example.com/altos v0.2.0", "example.com/choir v0.2.0", "example.com/olderchoir v0.1.0"},
		},
		"a newer version of its library, whose older version holds assembly": {
			modulePath: "example.com/olderbasses", version: "v0.1.0",
			libraryVersions: map[string]string{"example.com/basses": "v0.2.0"},
			wantModules:     []string{"example.com/basses v0.2.0", "example.com/olderbasses v0.1.0"},
		},
		"a newer version of its library, which no longer uses a library that needs a newer one of the program": {
			modulePath: "example.com/olderduets", version: "v0.1.0",
			libraryVersions: map[string]string{"example.com/duets": "v0.2.0", "example.com/trios": "v0.2.0"},
			wantModules:     []string{"example.com/duets v0.2.0", "example.com/olderduets v0.1.0", "example.com/solos v0.1.0"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			plugin := writePluginOf(t, compile.PluginSource{
				StoreFolder: store.Folder, ModulePath: tc.modulePath, Version: tc.version, LibraryVersions: tc.libraryVersions,
			})

			if got := modulesOf(plugin); !slices.Equal(got, tc.wantModules) {
				t.Errorf("the plugin names the modules %q, want %q", got, tc.wantModules)
			}
		})
	}
}

// addLibrary serves version of the library called name, which needs the module in requirement, if any, and its Text.
func addLibrary(name, version, requirement string) error {
	goMod, text := "module example.com/"+name+"\n\ngo 1.27\n", "package "+name+"\n\n"
	if requirement == "" {
		text += "const Text = \"" + version + "\"\n"
	} else {
		importPath, _, _ := strings.Cut(requirement, " ")
		goMod += "\nrequire " + requirement + "\n"
		text += "import \"" + importPath + "\"\n\nconst Text = " + path.Base(importPath) + ".Text\n"
	}
	return linktest.AddModule("example.com/"+name, version, map[string]string{"go.mod": goMod, name + ".go": text})
}

func TestLibraryVersionsAPluginCannotUseChangeNothing(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	err := linktest.AddModule("example.com/needsnewerwords", "v0.1.0", map[string]string{
		"go.mod": "module example.com/needsnewerwords\n\ngo 1.27\n\nrequire example.com/words v0.3.0\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	source := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/letters", Version: "v0.1.0"}
	want := writePluginOf(t, source).Checksum
	source.LibraryVersions = map[string]string{
		"example.com/letters": "v0.1.0", "example.com/words": "v0.3.0", "example.com/needsnewerwords": "v0.1.0",
	}

	if got := writePluginOf(t, source).Checksum; got != want {
		t.Errorf("the plugin has the checksum %s, want %s as without the versions", got, want)
	}
}

func TestAPluginThatCannotHaveTheVersionsOfOtherPluginsIsRejected(t *testing.T) {
	t.Parallel()
	err := errors.Join(
		addLibrary("sopranos", "v0.1.0", ""),
		addLibrary("sopranos", "v0.2.0", ""),
		addLibrary("arias", "v0.1.0", "example.com/sopranos v0.2.0"),
		addLibrary("hymns", "v0.1.0", ""),
		linktest.AddModule("example.com/hymns", "v0.2.0", map[string]string{
			"go.mod":   "module example.com/hymns\n\ngo 1.27\n\nrequire example.com/words v0.3.0\n",
			"hymns.go": "package hymns\n\nimport \"example.com/words\"\n\nvar Text = words.Greeting(\"\")\n",
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	checkPluginsAreRejected(t, map[string]rejectedPlugin{
		"it needs a newer version of a library": {
			id: "newerthanothers", importPath: "example.com/sopranos", greetingExpr: "sopranos.Text",
			modules:         []string{"example.com/sopranos v0.2.0"},
			libraryVersions: map[string]string{"example.com/sopranos": "v0.1.0"},
			wantErr:         compile.ErrLibraryConflict, wantTexts: []string{"example.com/sopranos", "v0.1.0", "v0.2.0"},
		},
		"its library needs a newer version of another library": {
			id: "libraryneedsnewer", importPath: "example.com/arias", greetingExpr: "arias.Text",
			modules:         []string{"example.com/arias v0.1.0"},
			libraryVersions: map[string]string{"example.com/arias": "v0.1.0", "example.com/sopranos": "v0.1.0"},
			wantErr:         compile.ErrLibraryConflict, wantTexts: []string{"example.com/sopranos", "v0.1.0", "v0.2.0"},
		},
		"other plugins bring an older version of it": {
			id: "olderasalibrary", libraryVersions: map[string]string{"example.com/olderasalibrary": "v0.0.9"},
			wantErr: compile.ErrLibraryConflict, wantTexts: []string{"example.com/olderasalibrary", "v0.1.0", "v0.0.9"},
		},
		"other plugins bring a newer version of it": {
			id: "newerasalibrary", libraryVersions: map[string]string{"example.com/newerasalibrary": "v0.2.0"},
			wantErr: compile.ErrLibraryConflict, wantTexts: []string{"example.com/newerasalibrary", "v0.1.0", "v0.2.0"},
		},
		"only other plugins require a library it imports": {
			id: "requiredbyothers", importPath: "example.com/sopranos", greetingExpr: "sopranos.Text",
			libraryVersions: map[string]string{"example.com/sopranos": "v0.1.0"},
			wantTexts:       []string{"that a go.mod requires", "package example.com/sopranos:"},
		},
		"its library needs a newer library of the program in the version they bring": {
			id: "newerwithothers", importPath: "example.com/hymns", greetingExpr: "hymns.Text",
			modules:         []string{"example.com/hymns v0.1.0"},
			libraryVersions: map[string]string{"example.com/hymns": "v0.2.0"},
			wantErr:         compile.ErrNewerModuleNeeded, wantTexts: []string{"example.com/words", "v0.2.0", "v0.3.0"},
		},
	})
}

func TestAPluginTheProgramHoldsAlreadyIsRejected(t *testing.T) {
	t.Parallel()
	source := newStoreSource(t)
	runGo(t, source.ModuleFolder, "get", "example.com/hello@v0.1.0")
	importingFile := filepath.Join(source.ModuleFolder, "plugins", "welcome", "hello.go")
	importingText := "package welcome\n\nimport _ \"example.com/hello\"\n"
	if err := os.WriteFile(importingFile, []byte(importingText), 0o644); err != nil {
		t.Fatal(err)
	}
	rebuildProgram(t, source, linktest.ReleaseFlags...)
	store := writeStore(t, source)
	pluginSource := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/hello", Version: "v0.1.0"}

	err := compile.WritePlugin(t.Context(), pluginSource, filepath.Join(t.TempDir(), "plugin"))

	if err == nil || !strings.Contains(err.Error(), "holds the package example.com/hello already") {
		t.Errorf("WritePlugin() = %v, want an error that says the program holds the plugin", err)
	}
}

func TestAPluginWithNoGoLineIsWrittenInGo116(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	files := linktest.PluginFiles("nogoline", "strings", "strings.ToUpper(same[string](deps.Name))")
	files["go.mod"] = "module example.com/nogoline\n\nrequire example.com/greeter/sdk v0.4.0\n"
	files["nogoline.go"] += "\nfunc same[T any](value T) T { return value }\n"
	if err := linktest.AddModule("example.com/nogoline", "v0.1.0", files); err != nil {
		t.Fatal(err)
	}
	source := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/nogoline", Version: "v0.1.0"}

	err := compile.WritePlugin(t.Context(), source, filepath.Join(t.TempDir(), "plugin"))

	if err == nil || !strings.Contains(err.Error(), "requires go1.18 or later") {
		t.Errorf("WritePlugin() = %v, want an error about the generic function", err)
	}
}

func TestAPluginNeedsAStoreAndAModuleAndANewFolder(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	source := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/hello", Version: "v0.1.0"}

	if err := compile.WritePlugin(t.Context(), source, t.TempDir()); !errors.Is(err, fs.ErrExist) {
		t.Errorf("WritePlugin() = %v into an older folder, want %v", err, fs.ErrExist)
	}
	sourceOfMissingVersion := source
	sourceOfMissingVersion.Version = "v0.0.7"
	err := compile.WritePlugin(t.Context(), sourceOfMissingVersion, filepath.Join(t.TempDir(), "plugin"))
	if err == nil || !strings.Contains(err.Error(), "example.com/hello@v0.0.7") {
		t.Errorf("WritePlugin() = %v for a missing version, want an error that names it", err)
	}
	sourceWithoutStore := source
	sourceWithoutStore.StoreFolder = t.TempDir()
	err = compile.WritePlugin(t.Context(), sourceWithoutStore, filepath.Join(t.TempDir(), "plugin"))
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), sourceWithoutStore.StoreFolder) {
		t.Errorf("WritePlugin() = %v with no store, want an error that names %s", err, sourceWithoutStore.StoreFolder)
	}
}

func TestAModuleChangedAfterItsDownloadIsRejected(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	const colorsText = "package colors\n\nconst First = \"red\"\n"
	err := errors.Join(
		linktest.AddModule("example.com/colors", "v0.1.0", map[string]string{
			"go.mod": "module example.com/colors\n", "colors.go": colorsText,
		}),
		linktest.AddModule("example.com/colors", "v0.2.0", map[string]string{
			"go.mod": "module example.com/colors\n", "colors.go": colorsText,
		}),
		linktest.AddModule("example.com/paintings", "v0.1.0", map[string]string{
			"go.mod":       "module example.com/paintings\n\ngo 1.27\n\nrequire example.com/colors v0.2.0\n",
			"paintings.go": "package paintings\n\nimport \"example.com/colors\"\n\nconst First = colors.First\n",
		}),
		linktest.AddModule("example.com/changedmodule", "v0.1.0", linktest.PluginFiles("changedmodule",
			"example.com/paintings", "paintings.First", "example.com/colors v0.1.0", "example.com/paintings v0.1.0")),
	)
	if err != nil {
		t.Fatal(err)
	}
	writePlugin(t, store, "example.com/changedmodule", "v0.1.0")
	file := filepath.Join(os.Getenv("GOMODCACHE"), "example.com", "colors@v0.2.0", "colors.go")
	writeModuleFile := func(text string) error {
		return errors.Join(os.Chmod(file, 0o644), os.WriteFile(file, []byte(text), 0o644))
	}
	if err := writeModuleFile(colorsText + "\n"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writeModuleFile(colorsText) })
	source := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/changedmodule", Version: "v0.1.0"}

	err = compile.WritePlugin(t.Context(), source, filepath.Join(t.TempDir(), "plugin"))

	if err == nil || !strings.Contains(err.Error(), "example.com/colors v0.2.0: dir has been modified") {
		t.Errorf("WritePlugin() = %v, want an error that names the changed module", err)
	}
}

// setMachineGoSettings gives this process the settings of a machine whose go command builds other programs.
func setMachineGoSettings(t *testing.T) {
	t.Helper()
	settingsFile := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(settingsFile, []byte("GOEXPERIMENT=arenas\nGOFLAGS=-race\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"GOENV": settingsFile, "GO111MODULE": "off", "GOROOT": "/missing", "GOFLAGS": "-tags=extra -toolexec=/bin/false",
		"GOARCH": "sparc64", "GOOS": "plan9", "CGO_ENABLED": "1", "GOTOOLCHAIN": "go1.99.0", "GOWORK": "/missing/go.work",
		"GOFIPS140": "v1.0.0",
	} {
		t.Setenv(name, value)
	}
}

func TestTheSettingsOfTheMachineChangeNoPlugin(t *testing.T) {
	store := readStore(t)
	want := writePlugin(t, store, "example.com/poems", "v0.3.0").Checksum
	setMachineGoSettings(t)

	if got := writePlugin(t, store, "example.com/poems", "v0.3.0").Checksum; got != want {
		t.Errorf("the plugin has the checksum %s, want %s as on a machine that sets nothing", got, want)
	}
}

func TestGitRunsForAPublicPluginOnlyWhenGOVCSAllowsIt(t *testing.T) {
	store := readStore(t)
	const missingPath = "example.com/missing.git"
	files := linktest.PluginFiles("gitlibrary", missingPath, "missing.Text", missingPath+" v0.1.0")
	if err := linktest.AddModule("example.com/gitlibrary", "v0.1.0", files); err != nil {
		t.Fatal(err)
	}
	source := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/gitlibrary", Version: "v0.1.0"}
	t.Setenv("GOPROXY", os.Getenv("GOPROXY")+",direct")
	for allowedTools, isGitAllowed := range map[string]bool{"": false, "public:git": true} {
		t.Run("GOVCS="+allowedTools, func(t *testing.T) {
			scriptFolder := t.TempDir()
			script := "#!/bin/sh\n: > '" + filepath.Join(scriptFolder, "run") + "'\nexit 1\n"
			if err := os.WriteFile(filepath.Join(scriptFolder, "git"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", scriptFolder+string(filepath.ListSeparator)+os.Getenv("PATH"))
			t.Setenv("GOVCS", allowedTools)

			err := compile.WritePlugin(t.Context(), source, filepath.Join(t.TempDir(), "plugin"))

			if err == nil || !strings.Contains(err.Error(), missingPath) {
				t.Errorf("WritePlugin() = %v, want an error that names the missing library", err)
			}
			if _, err := os.Stat(filepath.Join(scriptFolder, "run")); (err == nil) != isGitAllowed {
				t.Errorf("the trace of git answers %v, want it to run: %v", err, isGitAllowed)
			}
		})
	}
}

func TestAPrivateLibraryNoGoModRequiresIsRejected(t *testing.T) {
	store := readStore(t)
	const privateHost, libraryPath = "private.example.com", "private.example.com/library"
	err := errors.Join(
		linktest.AddModule(libraryPath, "v0.1.0", map[string]string{
			"go.mod": "module " + libraryPath + "\n", "library.go": "package library\n\nconst Text = \"\"\n",
		}),
		linktest.AddModule("example.com/privatelibrary", "v0.1.0",
			linktest.PluginFiles("privatelibrary", libraryPath, "library.Text")),
	)
	if err != nil {
		t.Fatal(err)
	}
	fileServer := http.FileServer(http.Dir(strings.TrimPrefix(os.Getenv("GOPROXY"), "file://")))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("go-get") == "" {
			fileServer.ServeHTTP(w, r)
			return
		}
		_, _ = io.WriteString(w, `<meta name="go-import" content="`+libraryPath+` mod http://`+privateHost+`">`)
	}))
	t.Cleanup(srv.Close)
	for name, value := range map[string]string{
		"GONOPROXY": privateHost, "GOINSECURE": privateHost, "HTTP_PROXY": srv.URL, "HTTPS_PROXY": srv.URL,
	} {
		t.Setenv(name, value)
	}
	source := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/privatelibrary", Version: "v0.1.0"}

	err = compile.WritePlugin(t.Context(), source, filepath.Join(t.TempDir(), "plugin"))

	if err == nil || !strings.Contains(err.Error(), "that a go.mod requires") {
		t.Errorf("WritePlugin() = %v, want an error about a library no go.mod requires", err)
	}
}

func TestAFailedDownloadSaysWhy(t *testing.T) {
	store := readStore(t)
	scriptFolder := t.TempDir()
	script := "#!/bin/sh\necho 'go: downloading go1.27.5' >&2\necho '{\"Error\": \"the proxy is closed\"}'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(scriptFolder, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", scriptFolder)
	source := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/hello", Version: "v0.1.0"}

	err := compile.WritePlugin(t.Context(), source, filepath.Join(t.TempDir(), "plugin"))

	if err == nil || !strings.Contains(err.Error(), "the proxy is closed") {
		t.Errorf("WritePlugin() = %v, want an error with the reason the go command gives", err)
	}
}

func TestAStoppedPluginAnswersTheReasonOfTheStop(t *testing.T) {
	t.Parallel()
	store := readStore(t)
	errStop := errors.New("the build was called off")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(errStop)
	source := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/hello", Version: "v0.1.0"}

	err := compile.WritePlugin(ctx, source, filepath.Join(t.TempDir(), "plugin"))

	if !errors.Is(err, errStop) {
		t.Errorf("WritePlugin() = %v, want %v", err, errStop)
	}
}

func TestAPluginNeedsATemporaryFolder(t *testing.T) {
	store := readStore(t)
	source := compile.PluginSource{StoreFolder: store.Folder, ModulePath: "example.com/hello", Version: "v0.1.0"}
	folder := filepath.Join(t.TempDir(), "plugin")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("GOTMPDIR", "")

	if err := compile.WritePlugin(t.Context(), source, folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("WritePlugin() = %v, want %v", err, fs.ErrNotExist)
	}
}
