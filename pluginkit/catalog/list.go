// SPDX-License-Identifier: Apache-2.0

// Package catalog reads, searches, checks and signs the list of compiled plugins a repository offers.
package catalog

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// ErrStoreNotListed reports a program whose store the list does not name.
var ErrStoreNotListed = errors.New("catalog: the list has no store for this program")

// ErrPluginNotListed reports a plugin the list does not name.
var ErrPluginNotListed = errors.New("catalog: the list has no such plugin")

// ErrPluginClosed reports a plugin that nobody can install any more.
var ErrPluginClosed = errors.New("catalog: the plugin was closed")

// ErrNoFittingVersion reports a plugin with no build for the store of a program.
var ErrNoFittingVersion = errors.New("catalog: no version of the plugin fits this program")

// List is what a repository offers: the stores of a program and the plugins compiled against them.
type List struct {
	// Serial is higher in every newer list.
	Serial  int64     `json:"serial"`
	Expires time.Time `json:"expires"`
	Stores  []Store   `json:"stores"`
	Plugins []Plugin  `json:"plugins"`
}

// Store is where to download the store of one version of a program for one platform.
type Store struct {
	Version string `json:"version"`
	// Platform is what the program runs on, such as linux/amd64.
	Platform string `json:"platform"`
	// Checksum is the SHA-256 in hex of store.json, the list of the store's files.
	Checksum string  `json:"checksum"`
	Archive  Archive `json:"archive"`
}

// Plugin is one plugin of a repository.
type Plugin struct {
	ID string `json:"id"`
	// DID is the decentralized identifier of the plugin, such as did:web:example.com, or empty. Once set it never changes.
	DID  string `json:"did"`
	Name string `json:"name"`
	// Description says in one plain text what the plugin does.
	Description      string            `json:"description"`
	Authors          []Author          `json:"authors"`
	SecurityContacts []SecurityContact `json:"security"`
	// License is the SPDX identifier of the license of the plugin, such as Apache-2.0.
	License string `json:"license"`
	// SourceURL is where the source of the plugin is.
	SourceURL string `json:"source_url"`
	// ClosedReason is why nobody can install the plugin any more, and is empty while they can.
	ClosedReason string `json:"closed_reason"`
	// Versions has the newest version first.
	Versions []PluginVersion `json:"versions"`
}

// Author is one of the people or teams who make a plugin, with the address of their website or none.
type Author struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// SecurityContact is where people report a security problem of a plugin.
type SecurityContact struct {
	// URL is the address of a page that says how to report one.
	URL string `json:"url"`
}

// PluginVersion is one version of a plugin, with a build for every store it fits.
type PluginVersion struct {
	Version string `json:"version"`
	// PublishedAt is when the version was first on the list of its repository.
	PublishedAt time.Time `json:"published_at"`
	// Source is the packed source of the version, or empty for none.
	Source Archive `json:"source,omitzero"`
	Builds []Build `json:"builds"`
}

// Build is where to download one version of a plugin compiled against one store.
type Build struct {
	StoreChecksum string `json:"store_checksum"`
	// Checksum is the SHA-256 in hex of compiled-plugin.json, the list of the plugin's files.
	Checksum string  `json:"checksum"`
	Archive  Archive `json:"archive"`
}

// Archive is a packed folder to download, with its size in bytes before and after unpacking.
type Archive struct {
	URL          string `json:"url"`
	Size         int64  `json:"size"`
	UnpackedSize int64  `json:"unpacked_size"`
	// Checksum is the SHA-256 in hex of the packed file.
	Checksum string `json:"checksum"`
}

// Store returns the store of version of the program for platform, such as linux/amd64.
func (l *List) Store(version, platform string) (Store, error) {
	index := slices.IndexFunc(l.Stores, func(store Store) bool {
		return store.Version == version && store.Platform == platform
	})
	if index < 0 {
		return Store{}, fmt.Errorf("%w: %s on %s", ErrStoreNotListed, version, platform)
	}
	return l.Stores[index], nil
}

// Plugin returns the plugin id of the list, a closed one too.
func (l *List) Plugin(id string) (Plugin, error) {
	index := slices.IndexFunc(l.Plugins, func(plugin Plugin) bool { return plugin.ID == id })
	if index < 0 {
		return Plugin{}, fmt.Errorf("%w: %s", ErrPluginNotListed, id)
	}
	return l.Plugins[index], nil
}

// NewestBuild returns the newest version of the plugin id that fits the store of storeChecksum, with its build.
func (l *List) NewestBuild(id, storeChecksum string) (version string, build Build, err error) {
	plugin, err := l.Plugin(id)
	if err != nil {
		return "", Build{}, err
	}
	if plugin.ClosedReason != "" {
		return "", Build{}, fmt.Errorf("%w: %s: %s", ErrPluginClosed, id, plugin.ClosedReason)
	}
	for _, candidate := range plugin.Versions {
		index := slices.IndexFunc(candidate.Builds, func(build Build) bool { return build.StoreChecksum == storeChecksum })
		if index >= 0 {
			return candidate.Version, candidate.Builds[index], nil
		}
	}
	return "", Build{}, fmt.Errorf("%w: %s has no build for the store %.12s", ErrNoFittingVersion, id, storeChecksum)
}
