// SPDX-License-Identifier: Apache-2.0

package filelist_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/wire"
)

func TestTheGeneratedFilesAreThoseTheWiringNames(t *testing.T) {
	wiring := wire.Config{
		GoWiringPath: "cmd/greeter/plugins_gen.go", TSWiringPath: "../unused.ts", GoRegistryPath: "cmd/greeter/registry.go",
	}

	got := filelist.GeneratedFiles(wiring)

	if want := []string{"cmd/greeter/plugins_gen.go", "cmd/greeter/registry.go"}; !slices.Equal(got, want) {
		t.Errorf("GeneratedFiles() = %q, want %q", got, want)
	}
}

func TestBackendWiringNamesNoFilesForTheBrowser(t *testing.T) {
	wiring := wire.Config{
		SDKImport: "example.com/greeter/sdk", FrontendSDK: "example-sdk", License: "Apache-2.0", TSLicense: "MIT",
		GoWiringPath: "cmd/greeter/plugins_gen.go", TSWiringPath: "web/plugins.ts", TSScreensPath: "web/screens.ts",
		PackageJSONPath: "web/package.json", RegistrationList: true, Reserved: []string{"account"},
	}
	want := wire.Config{
		SDKImport: "example.com/greeter/sdk", FrontendSDK: "example-sdk", License: "Apache-2.0",
		GoWiringPath: "cmd/greeter/plugins_gen.go", TSWiringPath: "../unused.ts", Roots: []string{"plugins"},
		RegistrationList: true, Reserved: []string{"account"},
	}

	got, err := filelist.BackendWiring(wiring)

	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("BackendWiring() = %+v, %v, want %+v", got, err, want)
	}
}

func TestBackendWiringCleansItsPaths(t *testing.T) {
	roots := []string{"./plugins", "more/"}
	wiring := wire.Config{
		GoWiringPath: "./cmd/greeter/plugins_gen.go", ManifestIndexPath: "cmd//greeter/plugins_index.json",
		GoRegistryPath: "cmd/sdk/../greeter/registry.go", Roots: roots,
	}

	got, err := filelist.BackendWiring(wiring)
	if err != nil {
		t.Fatal(err)
	}

	wantFiles := []string{"cmd/greeter/plugins_gen.go", "cmd/greeter/plugins_index.json", "cmd/greeter/registry.go"}
	if files := filelist.GeneratedFiles(got); !slices.Equal(files, wantFiles) {
		t.Errorf("the generated files are %q, want %q", files, wantFiles)
	}
	if want := []string{"plugins", "more"}; !slices.Equal(got.Roots, want) {
		t.Errorf("Roots = %q, want %q", got.Roots, want)
	}
	if want := []string{"./plugins", "more/"}; !slices.Equal(roots, want) {
		t.Errorf("the roots of the caller are %q, want %q as before", roots, want)
	}
}

func TestBackendWiringRejectsAPathOutsideTheSource(t *testing.T) {
	const wiringPath = "cmd/greeter/plugins_gen.go"
	for name, wiring := range map[string]wire.Config{
		"a list of plugins":        {GoWiringPath: "../plugins_gen.go"},
		"an index of plugins":      {GoWiringPath: wiringPath, ManifestIndexPath: "cmd/../../index.json"},
		"a registry of plugins":    {GoWiringPath: wiringPath, GoRegistryPath: "/registry.go"},
		"a folder of plugins":      {GoWiringPath: wiringPath, Roots: []string{"plugins", "../../shared"}},
		"the parent of the source": {GoWiringPath: wiringPath, Roots: []string{".."}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := filelist.BackendWiring(wiring)

			if err == nil || !strings.Contains(err.Error(), "has to stay in the source of the program") {
				t.Errorf("BackendWiring() = %v, want an error about a path outside the source", err)
			}
		})
	}
}
