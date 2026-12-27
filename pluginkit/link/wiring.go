// SPDX-License-Identifier: Apache-2.0

package link

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
	"github.com/gopherium/framework/pluginkit/link/internal/gotool"
	"github.com/gopherium/framework/pluginkit/wire"
)

// installedRoot is where the manifests of the plugins stand, beside the source of the program.
const installedRoot = "../installed"

// writeMainPackage writes the main package of the program with the plugins of inputs in its list into folder.
func writeMainPackage(inputs *Inputs, folder string) (gotool.PackageSource, error) {
	list, sourceFolder := inputs.store.list, filepath.Join(folder, "source")
	err := cmp.Or(copySource(list, sourceFolder), writeWiring(list.Wiring, sourceFolder))
	if err := cmp.Or(err, checkReleasedWiring(list, sourceFolder)); err != nil {
		return gotool.PackageSource{}, err
	}
	for _, plugin := range inputs.plugins {
		manifestFile := filepath.Join(plugin.list.Folder, filelist.ManifestFile)
		target := filepath.Join(sourceFolder, installedRoot, plugin.ID, filelist.ManifestFile)
		err = errors.Join(err, copyFile(manifestFile, target))
	}
	wiring := list.Wiring
	wiring.Roots = append(slices.Clone(wiring.Roots), installedRoot)
	return gotool.PackageSource{
		ImportPath: "main", Folder: filepath.Join(sourceFolder, filepath.FromSlash(path.Dir(wiring.GoWiringPath))),
		FolderInArchive: list.BuildInfo.Path, LanguageVersion: list.Main.LanguageVersion, GoFiles: list.Main.GoFiles,
		EmbedFilesByPattern: list.Main.EmbedFilesByPattern,
	}, cmp.Or(err, writeWiring(wiring, sourceFolder))
}

// copySource copies the source files of the store into folder.
func copySource(list *filelist.Store, folder string) error {
	var err error
	for file := range list.FileChecksums {
		if name, isSource := strings.CutPrefix(file, filelist.SourceFolder); isSource {
			err = errors.Join(err, copyFile(filepath.Join(list.Folder, file), filepath.Join(folder, name)))
		}
	}
	return err
}

// copyFile copies the file source to target and makes the folders target is in.
func copyFile(source, target string) error {
	data, err := os.ReadFile(source)
	return cmp.Or(err, os.MkdirAll(filepath.Dir(target), 0o755), os.WriteFile(target, data, 0o644))
}

// writeWiring writes the list of the plugins in the roots of wiring into the source of the program in folder.
func writeWiring(wiring wire.Config, folder string) error {
	var err error
	for _, root := range wiring.Roots {
		err = errors.Join(err, os.MkdirAll(filepath.Join(folder, root), 0o755))
	}
	return cmp.Or(err, wire.Run(folder, wiring))
}

// checkReleasedWiring rejects a list of built-in plugins in folder that differs from the released one.
func checkReleasedWiring(list *filelist.Store, folder string) error {
	for _, file := range filelist.GeneratedFiles(list.Wiring) {
		checksum, err := filelist.Checksum(filepath.Join(folder, filepath.FromSlash(file)))
		if err != nil || checksum != list.FileChecksums[filelist.SourceFolder+file] {
			return cmp.Or(err, fmt.Errorf("%s of version %s is not what this program generates from the wiring in the store, "+
				"so only that version can link it", file, list.Version))
		}
	}
	return nil
}
