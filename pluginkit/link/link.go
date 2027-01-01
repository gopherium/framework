// SPDX-License-Identifier: Apache-2.0

// Package link links compiled plugins into a program on a machine without Go.
package link

import (
	"errors"
	"fmt"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
)

// ErrFileDamaged reports a file of a store or of a plugin that is missing or changed, the list of its files included.
var ErrFileDamaged = filelist.ErrFileDamaged

// ErrPluginForOtherStore reports a plugin that was compiled against another store.
var ErrPluginForOtherStore = errors.New("link: a plugin was compiled for another store")

// ErrPluginConflict reports two plugins, or a plugin and the program, that cannot be in one program.
var ErrPluginConflict = errors.New("link: the plugins do not fit into one program")

// Store is the compiled packages of one version of a program, with the compiler and the linker that made them.
type Store struct {
	// Version and Commit are those of the program, and Platform is what it runs on, such as linux/amd64.
	Version, Commit, Platform string
	// Checksum is the SHA-256 in hex of store.json, the list of the store's files.
	Checksum string

	list *filelist.Store
}

// ReadStore reads the list of the store in folder and checks every file it names.
func ReadStore(folder string) (*Store, error) {
	list, err := filelist.ReadStore(folder)
	if err != nil {
		return nil, fmt.Errorf("link: the store in %s: %w", folder, err)
	}
	return &Store{
		Version: list.Version, Commit: list.Commit, Platform: list.Platform(), Checksum: list.Checksum, list: list,
	}, nil
}

// Plugin is a plugin compiled against one store.
type Plugin struct {
	// ID and Version are those of the plugin's manifest.
	ID, Version string
	// Checksum is the SHA-256 in hex of compiled-plugin.json, the list of the plugin's files.
	Checksum string

	list *filelist.Plugin
}

// ReadPlugin reads the list of the compiled plugin in folder and checks every file it names.
func ReadPlugin(folder string) (*Plugin, error) {
	list, err := filelist.ReadPlugin(folder)
	if err != nil {
		return nil, fmt.Errorf("link: the plugin in %s: %w", folder, err)
	}
	return &Plugin{ID: list.Manifest.ID, Version: list.Manifest.Version, Checksum: list.Checksum, list: list}, nil
}

// ModuleVersions returns the version, such as v0.1.0, of each module the plugin brings packages of, by module path.
func (p *Plugin) ModuleVersions() map[string]string {
	versions := map[string]string{}
	for _, module := range p.list.Modules {
		versions[module.Path] = module.Version
	}
	return versions
}
