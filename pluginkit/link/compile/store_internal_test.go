// SPDX-License-Identifier: Apache-2.0

package compile

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

// releaseSettings returns the settings of a program a store can give back.
func releaseSettings() []debug.BuildSetting {
	return []debug.BuildSetting{
		{Key: "-buildmode", Value: "exe"}, {Key: "-compiler", Value: "gc"}, {Key: "-gcflags", Value: "all=-dwarf=false"},
		{Key: "-tags", Value: "embedweb"}, {Key: "-trimpath", Value: "true"}, {Key: "DefaultGODEBUG", Value: "http2client=0"},
		{Key: "CGO_ENABLED", Value: "0"}, {Key: "GOARCH", Value: runtime.GOARCH}, {Key: "GOOS", Value: "linux"},
		{Key: archEnvKey(runtime.GOARCH), Value: "v1"}, {Key: "vcs", Value: "git"},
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

func TestArchEnvKeyIsTheOneTheGoCommandRecords(t *testing.T) {
	for goarch, want := range map[string]string{
		"386": "GO386", "amd64": "GOAMD64", "arm": "GOARM", "arm64": "GOARM64", "mips": "GOMIPS", "mipsle": "GOMIPS",
		"mips64": "GOMIPS64", "mips64le": "GOMIPS64", "ppc64": "GOPPC64", "ppc64le": "GOPPC64", "riscv64": "GORISCV64",
	} {
		if got := archEnvKey(goarch); got != want {
			t.Errorf("archEnvKey(%s) = %s, want %s", goarch, got, want)
		}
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
