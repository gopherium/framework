// SPDX-License-Identifier: Apache-2.0

package filelist

import (
	"fmt"
	"io/fs"
	"path"
	"slices"

	"github.com/gopherium/framework/pluginkit/wire"
)

// BackendWiring returns wiring for the Go files alone, its paths clean, or rejects a path outside the program's source.
func BackendWiring(wiring wire.Config) (wire.Config, error) {
	wiring.TSWiringPath, wiring.TSLicense, wiring.TSScreensPath, wiring.PackageJSONPath = "../unused.ts", "", "", ""
	wiring.Roots = slices.Clone(wiring.Roots)
	if len(wiring.Roots) == 0 {
		wiring.Roots = []string{"plugins"}
	}
	paths := []*string{&wiring.GoWiringPath, &wiring.ManifestIndexPath, &wiring.GoRegistryPath}
	for i := range wiring.Roots {
		paths = append(paths, &wiring.Roots[i])
	}
	for _, wiringPath := range paths {
		if *wiringPath == "" {
			continue
		}
		cleanPath := path.Clean(*wiringPath)
		if !fs.ValidPath(cleanPath) {
			return wire.Config{}, fmt.Errorf("the path %q of the wiring has to stay in the source of the program", *wiringPath)
		}
		*wiringPath = cleanPath
	}
	return wiring, nil
}

// GeneratedFiles returns the slash paths of the files of a program a link writes again with wiring.
func GeneratedFiles(wiring wire.Config) []string {
	files := []string{wiring.GoWiringPath, wiring.ManifestIndexPath, wiring.GoRegistryPath}
	return slices.DeleteFunc(files, func(file string) bool { return file == "" })
}
