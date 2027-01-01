// SPDX-License-Identifier: Apache-2.0

package compile

import (
	"errors"
	"io/fs"
	"runtime/debug"
	"slices"
	"testing"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
)

func TestALinknameLineReachesTheStandardLibraryAndItsOwnModule(t *testing.T) {
	compiler := pluginCompiler{store: &filelist.Store{
		BuildInfo: debug.BuildInfo{
			Main: debug.Module{Path: "greeter"},
			Deps: []*debug.Module{
				{Path: "example.com/words"}, {Path: "example.com/verses.v2"}, {Path: "example.com/hello.v2/shared"},
			},
		},
		List: filelist.List{Archives: map[string]string{
			"runtime": "runtime.a", "net/http": "http.a", "greeter/internal/doorbell": "doorbell.a",
			"example.com/words": "words.a", "example.com/words/more/texts": "texts.a",
			"example.com/verses.v2": "verses.a", "example.com/hello.v2/shared": "shared.a",
		}},
	}}
	const ownPath, nestedPath = "example.com/hello.v2", "example.com/words/more"
	tests := map[string]struct {
		target, modulePath string
		want               bool
	}{
		"the standard library":                        {"runtime.nanotime", ownPath, true},
		"a method of the standard library":            {"net/http.(*Server).serve", ownPath, true},
		"a test package of the standard library":      {"net/http_test.newServer", ownPath, true},
		"a test package of a library of the program":  {"example.com/words_test.first", ownPath, false},
		"a package Go does not have":                  {"net/telnet.newServer", ownPath, false},
		"the own package":                             {"example.com/hello%2ev2.first", ownPath, true},
		"another package of the own module":           {ownPath + "/texts.first", ownPath, true},
		"a generic function of the own module":        {ownPath + "/texts.first[net/http.Header]", ownPath, true},
		"an own type with the name of a Go package":   {ownPath + "/texts.runtime.first", ownPath, true},
		"the own module below one of the program":     {nestedPath + ".first", nestedPath, true},
		"the own module, which the program holds":     {"example.com/words.first", "example.com/words", true},
		"a module of the program above the own one":   {"example.com/words.first", nestedPath, false},
		"a module of the program below the own one":   {ownPath + "/shared.first", ownPath, false},
		"a package of the program below the own path": {nestedPath + "/texts.first", nestedPath, false},
		"a generic function of the program below the own path": {
			nestedPath + "/texts.first[net/http.Header]", nestedPath, false,
		},
		"a method an own type gets from the own module": {
			ownPath + "/texts.Title.example.com/hello.v2/lines.first", ownPath, true,
		},
		"a method an own type gets from the program": {
			ownPath + "/texts.Title.example.com/words.first", ownPath, false,
		},
		"a method an own pointer gets from the program": {
			ownPath + "/texts.(*Title).example.com/words.first", ownPath, false,
		},
		"a method an own generic type gets from the program": {
			ownPath + "/texts.(*Title[go.shape.int]).example.com/words.first", ownPath, false,
		},
		"a method an own type gets from a package of the program with a dot in its name": {
			ownPath + "/texts.Title.example.com/verses%2ev2.first", ownPath, false,
		},
		"a library of the program":                    {"example.com/words.first", ownPath, false},
		"a program whose path has no dot":             {"greeter/internal/doorbell.doorCode", ownPath, false},
		"the main package of the program":             {"main.commit", ownPath, false},
		"another module":                              {"example.com/other.first", ownPath, false},
		"another module whose path starts as the own": {"example.com/hello%2ev2tools.first", ownPath, false},
		"a name with no package":                      {"first", ownPath, false},
		"a name with an empty package":                {".first", ownPath, false},
		"a name only the linker gives":                {"go:main.inittasks", ownPath, false},
		"a package with a broken escape":              {"example.com/hello%2.first", ownPath, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := compiler.isLinknameAllowed(tc.target, tc.modulePath); got != tc.want {
				t.Errorf("isLinknameAllowed(%q, %q) = %v, want %v", tc.target, tc.modulePath, got, tc.want)
			}
		})
	}
}

func TestLinknamesInHasEachLineTheCompilerTakes(t *testing.T) {
	text := "package hello\n" +
		"//go:linkname first runtime.first\n" +
		"\t//go:linknamestd second runtime.second\r\n" +
		"var third int //go:linkname third runtime.third\n" +
		"//line other.go:100\n" +
		"//go:linkname fourth runtime.fourth\n" +
		"//go:linkname fifth\rruntime.fifth\n" +
		"//go:linkname onename\n" +
		"/*go:linkname block runtime.block*/\n" +
		"const quoted = `\n//go:linkname quoted runtime.quoted\n`\n" +
		"a line that is no Go: '\n" +
		"//go:linkname last runtime.last"
	want := []string{
		"hello.go:2:1 runtime.first", "hello.go:3:2 runtime.second", "hello.go:4:15 runtime.third",
		"hello.go:6:1 runtime.fourth", "hello.go:7:1 runtime.fifth", "hello.go:14:1 runtime.last",
	}

	var got []string
	for _, line := range linknamesIn("hello.go", []byte(text)) {
		got = append(got, line.position.String()+" "+line.target)
	}

	if !slices.Equal(got, want) {
		t.Errorf("linknamesIn() = %q, want %q", got, want)
	}
}

func TestAPackageWithAFileThatCannotBeReadIsRejected(t *testing.T) {
	pkg := listedPackage{ImportPath: "example.com/hello", Dir: t.TempDir(), GoFiles: []string{"missing.go"}}

	if err := (pluginCompiler{}).checkLinknames(pkg); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("checkLinknames() = %v, want %v", err, fs.ErrNotExist)
	}
}
