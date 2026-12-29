// SPDX-License-Identifier: Apache-2.0

package link

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"path"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/gopherium/framework/pluginkit/link/internal/filelist"
)

// recipeVersion is the version of the steps from inputs to a program, raised when they would give another program.
const recipeVersion = 1

// Inputs are a store and the plugins that fit into one program with it.
type Inputs struct {
	store *Store
	// plugins are sorted by id.
	plugins []*Plugin
}

// NewInputs returns what a program with store and plugins is linked from, or why they do not fit into one program.
func NewInputs(store *Store, plugins ...*Plugin) (*Inputs, error) {
	inputs := &Inputs{store: store, plugins: slices.Clone(plugins)}
	slices.SortFunc(inputs.plugins, func(a, b *Plugin) int { return strings.Compare(a.ID, b.ID) })
	for i, plugin := range inputs.plugins {
		if err := cmp.Or(store.checkPlugin(plugin), checkPluginPairs(inputs.plugins[:i], plugin)); err != nil {
			return nil, err
		}
	}
	return inputs, nil
}

// Checksum returns the SHA-256 of all a program is linked from but its variables, whatever the order of the plugins.
func (i *Inputs) Checksum() [sha256.Size]byte {
	return InputsChecksum(i.store.Version, i.store.Platform, i.store.Checksum, i.linkedPlugins()...)
}

// InputsChecksum returns what Inputs.Checksum returns for a store and plugins, from what a list says of them alone.
func InputsChecksum(version, platform, storeChecksum string, plugins ...LinkedPlugin) [sha256.Size]byte {
	var lines strings.Builder
	fmt.Fprintf(&lines, "core %s\nplatform %s\nstore sha256:%s\nrecipe %d\n",
		version, platform, storeChecksum, recipeVersion)
	sortedPlugins := slices.SortedFunc(slices.Values(plugins),
		func(a, b LinkedPlugin) int { return strings.Compare(a.ID, b.ID) })
	for _, plugin := range sortedPlugins {
		fmt.Fprintf(&lines, "plugin %s %s sha256:%s\n", plugin.ID, plugin.Version, plugin.Checksum)
	}
	return sha256.Sum256([]byte(lines.String()))
}

// linkedPlugins returns the plugins as the record of the program names them.
func (i *Inputs) linkedPlugins() []LinkedPlugin {
	var linkedPlugins []LinkedPlugin
	for _, plugin := range i.plugins {
		linkedPlugins = append(linkedPlugins,
			LinkedPlugin{ID: plugin.ID, Version: plugin.Version, Checksum: plugin.Checksum})
	}
	return linkedPlugins
}

// checkPlugin rejects a plugin for another store, with the id of a built-in plugin or with a package of the store.
func (s *Store) checkPlugin(plugin *Plugin) error {
	if plugin.list.StoreChecksum != s.Checksum {
		return fmt.Errorf("%w: %s %s is for %s in the store %.12s, and this is %s in the store %.12s",
			ErrPluginForOtherStore, plugin.ID, plugin.Version, plugin.list.ProgramVersion, plugin.list.StoreChecksum,
			s.Version, s.Checksum)
	}
	return cmp.Or(s.checkPluginID(plugin.ID), s.checkPluginPackages(plugin))
}

// checkPluginID rejects the id of a built-in plugin.
func (s *Store) checkPluginID(id string) error {
	for _, root := range s.list.Wiring.Roots {
		if s.list.FileChecksums[filelist.SourceFolder+path.Join(root, id, filelist.ManifestFile)] != "" {
			return fmt.Errorf("%w: the program has a built-in plugin %s, so no other plugin can take that id",
				ErrPluginConflict, id)
		}
	}
	return nil
}

// checkPluginPackages rejects a plugin with a package of the store.
func (s *Store) checkPluginPackages(plugin *Plugin) error {
	for _, importPath := range slices.Sorted(maps.Keys(plugin.list.Archives)) {
		if s.list.Archives[importPath] != "" {
			return fmt.Errorf("%w: %s brings %s, which the store holds", ErrPluginConflict, plugin.ID, importPath)
		}
	}
	return nil
}

// checkPluginPairs rejects a plugin with the id of one of plugins, or that differs in a module or package both hold.
func checkPluginPairs(plugins []*Plugin, otherPlugin *Plugin) error {
	for _, plugin := range plugins {
		if plugin.ID == otherPlugin.ID {
			return fmt.Errorf("%w: the plugin %s is there twice", ErrPluginConflict, plugin.ID)
		}
		if err := cmp.Or(checkModuleVersions(plugin, otherPlugin), checkPackageCopies(plugin, otherPlugin)); err != nil {
			return err
		}
	}
	return nil
}

// checkModuleVersions rejects two plugins with one module at two versions.
func checkModuleVersions(plugin, otherPlugin *Plugin) error {
	otherModules := otherPlugin.list.Modules
	for _, module := range plugin.list.Modules {
		i := slices.IndexFunc(otherModules, func(m filelist.Module) bool { return m.Path == module.Path })
		if i >= 0 && otherModules[i].Version != module.Version {
			return fmt.Errorf("%w: %s uses %s %s, and %s uses %s", ErrPluginConflict,
				plugin.ID, module.Path, module.Version, otherPlugin.ID, otherModules[i].Version)
		}
	}
	return nil
}

// checkPackageCopies rejects two plugins with one package in two copies.
func checkPackageCopies(plugin, otherPlugin *Plugin) error {
	for _, importPath := range slices.Sorted(maps.Keys(plugin.list.Archives)) {
		archivePath := filelist.ArchivePath(importPath)
		otherChecksum := otherPlugin.list.FileChecksums[archivePath]
		if otherChecksum != "" && otherChecksum != plugin.list.FileChecksums[archivePath] {
			return fmt.Errorf("%w: %s and %s bring different copies of %s", ErrPluginConflict,
				plugin.ID, otherPlugin.ID, importPath)
		}
	}
	return nil
}

// checkFiles rejects a file of the store or of a plugin that changed since it was read.
func (i *Inputs) checkFiles(ctx context.Context) error {
	lists := []filelist.List{i.store.list.List}
	for _, plugin := range i.plugins {
		lists = append(lists, plugin.list.List)
	}
	for _, list := range lists {
		if err := list.CheckFiles(ctx); err != nil {
			return fmt.Errorf("the folder %s, checked again after the link: %w", list.Folder, err)
		}
	}
	return nil
}

// archives returns the file of every package but main by import path.
func (i *Inputs) archives() map[string]string {
	archives := maps.Clone(i.store.list.Archives)
	for _, plugin := range i.plugins {
		maps.Copy(archives, plugin.list.Archives)
	}
	return archives
}

// buildInfo returns what the program answers about itself, the modules of its plugins beside the released ones.
func (i *Inputs) buildInfo() debug.BuildInfo {
	modules := map[string]*debug.Module{}
	for _, plugin := range i.plugins {
		for _, module := range plugin.list.Modules {
			modules[module.Path] = &debug.Module{Path: module.Path, Version: module.Version, Sum: module.Sum}
		}
	}
	info := i.store.list.BuildInfo
	for _, module := range info.Deps {
		modules[module.Path] = module
	}
	info.Deps = nil
	for _, modulePath := range slices.Sorted(maps.Keys(modules)) {
		info.Deps = append(info.Deps, modules[modulePath])
	}
	return info
}
