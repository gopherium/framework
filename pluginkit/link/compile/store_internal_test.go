// SPDX-License-Identifier: Apache-2.0

package compile

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/gopherium/framework/pluginkit/wire"
)

// releaseSettings returns the settings of a program a store can give back.
func releaseSettings() []debug.BuildSetting {
	return []debug.BuildSetting{
		{Key: "-buildmode", Value: "exe"}, {Key: "-compiler", Value: "gc"}, {Key: "-gcflags", Value: "all=-dwarf=false"},
		{Key: "-tags", Value: "embedweb"}, {Key: "-trimpath", Value: "true"}, {Key: "DefaultGODEBUG", Value: "http2client=0"},
		{Key: "CGO_ENABLED", Value: "0"}, {Key: "GOARCH", Value: runtime.GOARCH}, {Key: "GOOS", Value: "linux"},
		{Key: "GO" + strings.ToUpper(runtime.GOARCH), Value: "v1"}, {Key: "vcs", Value: "git"},
		{Key: "vcs.revision", Value: "0123abcd"}, {Key: "vcs.time", Value: "2026-12-27T10:00:00Z"},
		{Key: "vcs.modified", Value: "false"},
	}
}

func TestSettingsAStoreRepeatsPass(t *testing.T) {
	if err := checkSettings(releaseSettings()); err != nil {
		t.Errorf("checkSettings() = %v, want no error", err)
	}
}

func TestCheckSettingsNamesEachSettingAStoreCannotRepeat(t *testing.T) {
	tests := map[string]struct {
		change func(settings []debug.BuildSetting) []debug.BuildSetting
		want   string
	}{
		"another architecture": {
			change: settingChange("GOARCH", "sparc64"),
			want:   "GOARCH=sparc64, and a store made on this machine needs GOARCH=" + runtime.GOARCH,
		},
		"another architecture with a setting of its own": {
			change: func(settings []debug.BuildSetting) []debug.BuildSetting {
				settings = settingChange("GOARCH", "sparc64")(settings)
				return slices.Insert(settings, 0, debug.BuildSetting{Key: "GOSPARC64", Value: "v9"})
			},
			want: "GOARCH=sparc64, and a store made on this machine needs GOARCH=" + runtime.GOARCH,
		},
		"another system":     {change: settingChange("GOOS", "plan9"), want: "GOOS=plan9"},
		"cgo":                {change: settingChange("CGO_ENABLED", "1"), want: "CGO_ENABLED=1"},
		"another compiler":   {change: settingChange("-compiler", "gccgo"), want: "-compiler=gccgo"},
		"another build mode": {change: settingChange("-buildmode", "pie"), want: "-buildmode=pie"},
		"no trimmed paths": {
			change: func(settings []debug.BuildSetting) []debug.BuildSetting {
				return slices.DeleteFunc(settings, func(s debug.BuildSetting) bool { return s.Key == "-trimpath" })
			},
			want: "-trimpath",
		},
		"the race detector": {change: settingChange("-race", "true"), want: "-race=true"},
		"a profile":         {change: settingChange("-pgo", "default.pgo"), want: "-pgo=default.pgo"},
		"an experiment":     {change: settingChange("GOEXPERIMENT", "arenas"), want: "GOEXPERIMENT=arenas"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := checkSettings(tc.change(releaseSettings()))

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("checkSettings() = %v, want an error with %q", err, tc.want)
			}
		})
	}
}

// settingChange returns a function that answers settings with value for key.
func settingChange(key, value string) func(settings []debug.BuildSetting) []debug.BuildSetting {
	return func(settings []debug.BuildSetting) []debug.BuildSetting {
		settings = slices.DeleteFunc(settings, func(s debug.BuildSetting) bool { return s.Key == key })
		return append(settings, debug.BuildSetting{Key: key, Value: value})
	}
}

func TestTheWiringOfAStoreNamesNoFilesForTheBrowser(t *testing.T) {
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

	if got := wiringWithoutFrontend(wiring); !reflect.DeepEqual(got, want) {
		t.Errorf("wiringWithoutFrontend() = %+v, want %+v", got, want)
	}

	wiring.Roots = []string{"plugins", "more"}
	if got := wiringWithoutFrontend(wiring); !slices.Equal(got.Roots, wiring.Roots) {
		t.Errorf("wiringWithoutFrontend() has the roots %q, want %q", got.Roots, wiring.Roots)
	}
}

func TestAFileThatIsNoProgramIsRejected(t *testing.T) {
	file := filepath.Join(t.TempDir(), "program")
	if err := os.WriteFile(file, []byte("a text that is no program"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := checkStaticallyLinked(file); err == nil {
		t.Error("checkStaticallyLinked() answered no error for a text")
	}
}

func TestHasPathPrefixComparesWholeNames(t *testing.T) {
	const sdkImport = "example.com/greeter/sdk"
	for importPath, want := range map[string]bool{
		sdkImport: true, sdkImport + "/letters": true, sdkImport + "tools": false, "example.com/greeter": false,
	} {
		if got := hasPathPrefix(importPath, sdkImport); got != want {
			t.Errorf("hasPathPrefix(%s, %s) = %v, want %v", importPath, sdkImport, got, want)
		}
	}
}

func TestFilesByPatternHasTheFilesEachPatternMatches(t *testing.T) {
	files := []string{
		".top", "notes.txt", "web/.hidden", "web/_draft/page.html", "web/index.html", "web/static/logo.svg", "words.txt",
	}
	want := map[string][]string{
		"*.txt":     {"notes.txt", "words.txt"},
		"web":       {"web/index.html", "web/static/logo.svg"},
		"all:web":   {"web/.hidden", "web/_draft/page.html", "web/index.html", "web/static/logo.svg"},
		"web/*":     {"web/.hidden", "web/_draft/page.html", "web/index.html", "web/static/logo.svg"},
		"web/st*":   {"web/static/logo.svg"},
		".top":      {".top"},
		"words.txt": {"words.txt"},
	}

	got := filesByPattern(slices.Collect(maps.Keys(want)), files)

	if len(got) != len(want) {
		t.Errorf("filesByPattern() has %d patterns, want %d", len(got), len(want))
	}
	for pattern, wantFiles := range want {
		if !slices.Equal(got[pattern], wantFiles) {
			t.Errorf("the pattern %s matches %q, want %q", pattern, got[pattern], wantFiles)
		}
	}
}
