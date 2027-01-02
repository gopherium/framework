// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gopherium/framework/pluginkit/catalog"
	"github.com/gopherium/framework/pluginkit/catalog/catalogtest"
)

// checksumOf returns the SHA-256 of text in hex.
func checksumOf(text string) string {
	checksum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(checksum[:])
}

// newArchive returns the archive of the file called name.
func newArchive(name string) catalog.Archive {
	return catalog.Archive{
		URL: "https://example.com/" + name + ".tar.gz", Size: 71680, UnpackedSize: 217088, Checksum: checksumOf(name),
	}
}

// newStore returns the store of version of the program on platform.
func newStore(version, platform string) catalog.Store {
	name := "store of " + version + " on " + platform
	return catalog.Store{Version: version, Platform: platform, Checksum: checksumOf(name), Archive: newArchive("store")}
}

// newVersion returns version of the plugin id, listed since publishedAt, with a source and a build for each of stores.
func newVersion(id, version string, publishedAt time.Time, stores ...catalog.Store) catalog.PluginVersion {
	pluginVersion := catalog.PluginVersion{
		Version: version, PublishedAt: publishedAt, Source: newArchive("source of " + id + " " + version),
	}
	for _, store := range stores {
		pluginVersion.Builds = append(pluginVersion.Builds, catalog.Build{
			StoreChecksum: store.Checksum, Checksum: checksumOf(id + version + store.Checksum), Archive: newArchive(id),
		})
	}
	return pluginVersion
}

// newLastList returns the list 20 with two stores, the open plugin events and the closed plugin gallery.
func newLastList() catalog.List {
	store, armStore := newStore("0.22.0", "linux/amd64"), newStore("0.22.0", "linux/arm64")
	events := newPlugin("events", "Events")
	events.DID = "did:example:events"
	events.Versions = []catalog.PluginVersion{
		newVersion("events", "0.0.2", january(4), store, armStore), newVersion("events", "0.0.1", january(2), store),
	}
	gallery := newPlugin("gallery", "Gallery")
	gallery.ClosedReason = "it lets strangers read drafts"
	gallery.Versions = []catalog.PluginVersion{newVersion("gallery", "0.3.0", january(3), store)}
	return catalog.List{
		Serial: 20, Expires: january(31),
		Stores: []catalog.Store{store, armStore}, Plugins: []catalog.Plugin{events, gallery},
	}
}

// newNextList returns the list 30, which is otherwise the same as newLastList.
func newNextList() catalog.List {
	list := newLastList()
	list.Serial = 30
	return list
}

// newSigner returns a signer whose programs trust the list key, for lists that are valid for 40 days at most.
func newSigner() catalog.Signer {
	return catalog.Signer{ListKeys: publicKeys(listKey), MaxListSize: 1 << 20, MaxValidity: 40 * 24 * time.Hour}
}

// checkChangesCanBeSigned checks that the next list can be signed with each of changes.
func checkChangesCanBeSigned(t *testing.T, changes map[string]func(list *catalog.List)) {
	t.Helper()
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			lastFile := catalogtest.SignList(t, newLastList(), listKey)
			list := newNextList()
			change(&list)

			if err := newSigner().CheckList(list, lastFile, january(10)); err != nil {
				t.Errorf("CheckList() = %v, want nil", err)
			}
		})
	}
}

func TestAListThatFollowsTheLastOneCanBeSigned(t *testing.T) {
	t.Parallel()

	newestStore := newStore("0.23.0", "linux/amd64")
	checkChangesCanBeSigned(t, map[string]func(list *catalog.List){
		"nothing new":                func(*catalog.List) {},
		"the longest validity":       func(list *catalog.List) { list.Expires = january(10).Add(40 * 24 * time.Hour) },
		"the time of now as serial":  func(list *catalog.List) { list.Serial = january(10).Unix() },
		"a store of another version": func(list *catalog.List) { list.Stores = append(list.Stores, newestStore) },
		"stores of a pre-release and of builds": func(list *catalog.List) {
			for _, version := range []string{"0.23.0-rc.1", "0.22.0+build.7", "0.23.0-rc.1+build.7"} {
				list.Stores = append(list.Stores, newStore(version, "linux/amd64"))
			}
		},
		"a build for a new store": func(list *catalog.List) {
			list.Stores = append(list.Stores, newestStore)
			version := &list.Plugins[0].Versions[0]
			version.Builds = append(version.Builds, newVersion("events", "0.0.2", january(4), newestStore).Builds...)
		},
		"a store that was made again": func(list *catalog.List) {
			list.Stores[1].Checksum = checksumOf("made again")
			list.Plugins[0].Versions[0].Builds[1].StoreChecksum = checksumOf("made again")
			list.Plugins[0].Versions[0].Builds[1].Checksum = checksumOf("events made again")
		},
		"no store of an old platform": func(list *catalog.List) {
			list.Stores = list.Stores[:1]
			list.Plugins[0].Versions[0].Builds = list.Plugins[0].Versions[0].Builds[:1]
		},
		"a new version": func(list *catalog.List) {
			list.Plugins[0].Versions = append([]catalog.PluginVersion{
				newVersion("events", "0.0.3", january(10), list.Stores...),
			}, list.Plugins[0].Versions...)
		},
		"no build for any store": func(list *catalog.List) {
			list.Plugins[0].Versions = []catalog.PluginVersion{newVersion("events", "0.0.2", january(4))}
		},
		"no old version": func(list *catalog.List) { list.Plugins[0].Versions = list.Plugins[0].Versions[:1] },
		"a new plugin": func(list *catalog.List) {
			plugin := newPlugin("photos", "Photos")
			plugin.Versions = []catalog.PluginVersion{newVersion("photos", "0.0.1", january(10), list.Stores...)}
			list.Plugins = append(list.Plugins, plugin)
		},
		"a plugin that breaks the rules for texts": func(list *catalog.List) {
			plugin := catalog.Plugin{ID: "my--notes", Name: "Caf\u00e9\u3164", License: "GPL-2.0-only"}
			plugin.Versions = []catalog.PluginVersion{newVersion("my--notes", "0.0.1", january(10))}
			list.Plugins = append(list.Plugins, plugin)
		},
		"a plugin that closes": func(list *catalog.List) { list.Plugins[0].ClosedReason = "it sends mail to strangers" },
		"a closed plugin with nothing else": func(list *catalog.List) {
			list.Plugins[1] = catalog.Plugin{ID: "gallery", ClosedReason: "it lets strangers read drafts"}
		},
		"an archive that moved": func(list *catalog.List) {
			list.Plugins[0].Versions[0].Builds[0].Archive = newArchive("moved")
		},
	})
}

func TestAFirstDIDCanBeSigned(t *testing.T) {
	t.Parallel()

	checkChangesCanBeSigned(t, map[string]func(list *catalog.List){
		"a closed plugin": func(list *catalog.List) { list.Plugins[1].DID = "did:example:gallery" },
		"a new plugin": func(list *catalog.List) {
			plugin := newPlugin("photos", "Photos")
			plugin.DID = "did:example:photos"
			plugin.Versions = []catalog.PluginVersion{newVersion("photos", "0.0.1", january(10), list.Stores...)}
			list.Plugins = append(list.Plugins, plugin)
		},
	})
}

func TestAnEmptyMovedOrSharedSourceCanBeSigned(t *testing.T) {
	t.Parallel()

	checkChangesCanBeSigned(t, map[string]func(list *catalog.List){
		"two new versions without a source": func(list *catalog.List) {
			list.Plugins[0].Versions = append([]catalog.PluginVersion{
				{Version: "0.0.4", PublishedAt: january(10)}, {Version: "0.0.3", PublishedAt: january(10)},
			}, list.Plugins[0].Versions...)
		},
		"a source that moved": func(list *catalog.List) {
			list.Plugins[0].Versions[0].Source.URL = "https://example.com/moved.tar.gz"
		},
		"one source for two plugins": func(list *catalog.List) {
			plugin := newPlugin("photos", "Photos")
			plugin.Versions = []catalog.PluginVersion{newVersion("photos", "0.0.1", january(10), list.Stores...)}
			plugin.Versions[0].Source = list.Plugins[0].Versions[0].Source
			list.Plugins = append(list.Plugins, plugin)
		},
	})
}

// listMistake is a change that makes a mistake in the next list, and what the error names.
type listMistake struct {
	name   string
	change func(list *catalog.List)
	want   []string
}

// checkMistakesStopTheList checks that a list with one of mistakes is not signed, and that the error names it.
func checkMistakesStopTheList(t *testing.T, mistakes []listMistake) {
	t.Helper()
	for _, tc := range mistakes {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			list := newNextList()
			tc.change(&list)

			file, err := newSigner().SignList(list, catalogtest.SignList(t, newLastList(), listKey), january(10), listKey)

			checkErrorNames(t, err, append(tc.want, "catalog: the list cannot be signed:\n")...)
			if file != nil {
				t.Errorf("SignList() = %q, want no file", file)
			}
		})
	}
}

func TestAWrongSerialOrExpiryStopsTheList(t *testing.T) {
	t.Parallel()

	checkMistakesStopTheList(t, []listMistake{
		{"the serial of the last list", func(list *catalog.List) { list.Serial = 20 }, []string{"serial 20", "20"}},
		{"a serial in the future", func(list *catalog.List) { list.Serial = january(10).Unix() + 1 },
			[]string{"serial 1799539201", "1799539200"}},
		{"an expiry at this moment", func(list *catalog.List) { list.Expires = january(10) }, []string{"2027-01-10"}},
		{"an expiry too far ahead", func(list *catalog.List) {
			list.Expires = january(10).Add(40*24*time.Hour + time.Second)
		}, []string{"2027-02-19T00:00:01Z", "2027-02-19T00:00:00Z"}},
	})
}

func TestAWrongStoreStopsTheList(t *testing.T) {
	t.Parallel()

	checkMistakesStopTheList(t, []listMistake{
		{"a store there twice", func(list *catalog.List) {
			list.Stores = append(list.Stores, list.Stores[0])
			list.Stores[2].Checksum = checksumOf("another store")
		}, []string{`store "0.22.0" on "linux/amd64"`, "twice"}},
		{"two stores with one checksum", func(list *catalog.List) { list.Stores[1].Checksum = list.Stores[0].Checksum },
			[]string{`store "0.22.0" on "linux/arm64"`, "twice"}},
		{"a store that gets another version", func(list *catalog.List) { list.Stores[0].Version = "0.23.0" },
			[]string{`store "0.23.0" on "linux/amd64": `, `"0.22.0" on "linux/amd64" in the last list`}},
		{"a store that gets another platform", func(list *catalog.List) { list.Stores[1].Platform = "linux/riscv64" },
			[]string{`store "0.22.0" on "linux/riscv64": `, `"0.22.0" on "linux/arm64" in the last list`}},
		{"a store with a letter in its version", func(list *catalog.List) { list.Stores[0].Version = "v0.22.0" },
			[]string{`store "v0.22.0"`, "version"}},
		{"a store with nothing after the plus", func(list *catalog.List) { list.Stores[0].Version = "0.22.0+" },
			[]string{`store "0.22.0+"`, "version"}},
		{"a store with another sign in its platform", func(list *catalog.List) { list.Stores[0].Platform = "linux-amd64" },
			[]string{`"linux-amd64"`, "platform"}},
		{"a store without a checksum", func(list *catalog.List) { list.Stores[1].Checksum = "" },
			[]string{`store "0.22.0" on "linux/arm64"`, "checksum"}},
		{"a store without an archive", func(list *catalog.List) { list.Stores[1].Archive = catalog.Archive{} },
			[]string{`on "linux/arm64"`, "archive.url", "archive.size", "archive.unpacked_size", "archive.checksum"}},
	})
}

func TestAWrongPluginStopsTheList(t *testing.T) {
	t.Parallel()

	checkMistakesStopTheList(t, []listMistake{
		{"a plugin there twice", func(list *catalog.List) { list.Plugins = append(list.Plugins, list.Plugins[0]) },
			[]string{"cannot be signed:\nthe plugin \"events\": it is there twice"}},
		{"a plugin that is gone", func(list *catalog.List) { list.Plugins = list.Plugins[1:] },
			[]string{`plugin "events"`, "closed_reason"}},
		{"a closed plugin that is gone", func(list *catalog.List) { list.Plugins = list.Plugins[:1] },
			[]string{`plugin "gallery"`, "closed_reason"}},
		{"a closed plugin that opens", func(list *catalog.List) { list.Plugins[1].ClosedReason = "" },
			[]string{`plugin "gallery"`, "ReopenedIDs", "it lets strangers read drafts"}},
		{"an id with a path", func(list *catalog.List) {
			list.Plugins = append(list.Plugins, catalog.Plugin{ID: "../photos", ClosedReason: "it has no id"})
		}, []string{`plugin "../photos"`, "id"}},
		{"an open plugin without a version", func(list *catalog.List) { list.Plugins[0].Versions = nil },
			[]string{`plugin "events"`, "no version"}},
		{"an older version first", func(list *catalog.List) { list.Plugins[0].Versions[0].Version = "0.0.0" },
			[]string{`plugin "events"`, "0.0.1 comes after 0.0.0"}},
		{"a wrong version of a closed plugin", func(list *catalog.List) { list.Plugins[1].Versions[0].Version = "v1" },
			[]string{`plugin "gallery"`, `"v1"`}},
		{"a version without a date", func(list *catalog.List) { list.Plugins[0].Versions[0].PublishedAt = time.Time{} },
			[]string{`plugin "events"`, `version "0.0.2"`, "it has no published_at"}},
		{"a new version without a date", func(list *catalog.List) {
			plugin := newPlugin("photos", "Photos")
			plugin.Versions = []catalog.PluginVersion{newVersion("photos", "0.0.1", time.Time{}, list.Stores...)}
			list.Plugins = append(list.Plugins, plugin)
		}, []string{`plugin "photos"`, `version "0.0.1"`, "it has no published_at"}},
		{"a version of tomorrow", func(list *catalog.List) { list.Plugins[0].Versions[0].PublishedAt = january(11) },
			[]string{`plugin "events"`, `version "0.0.2"`, "2027-01-11T00:00:00Z is in the future"}},
		{"a version with another date", func(list *catalog.List) { list.Plugins[0].Versions[0].PublishedAt = january(5) },
			[]string{`plugin "events"`, `version "0.0.2"`, "2027-01-05", "2027-01-04"}},
	})
}

func TestAWrongDIDStopsTheList(t *testing.T) {
	t.Parallel()

	checkMistakesStopTheList(t, []listMistake{
		{"a did that changed", func(list *catalog.List) { list.Plugins[0].DID = "did:example:bookings" },
			[]string{`plugin "events": the did is "did:example:bookings", and has to stay "did:example:events"`}},
		{"a did that is gone", func(list *catalog.List) { list.Plugins[0].DID = "" },
			[]string{`plugin "events": the did is "", and has to stay "did:example:events"`}},
		{"the did of a plugin that closes and is gone", func(list *catalog.List) {
			list.Plugins[0] = catalog.Plugin{ID: "events", ClosedReason: "it sends mail to strangers"}
		}, []string{`plugin "events": the did is "", and has to stay "did:example:events"`}},
		{"a did of a wrong form", func(list *catalog.List) { list.Plugins[1].DID = "gallery" },
			[]string{`plugin "gallery": the did "gallery" is no decentralized identifier`}},
		{"one did for an open and a closed plugin", func(list *catalog.List) { list.Plugins[1].DID = "did:example:events" },
			[]string{`plugin "gallery": the did "did:example:events" is the one of the plugin "events"`}},
		{"one did in two spellings", func(list *catalog.List) { list.Plugins[1].DID = "did:example:EVENTS" },
			[]string{`plugin "gallery": the did "did:example:EVENTS" is the one of the plugin "events"`}},
		{"the did of a closed plugin for a new one", func(list *catalog.List) {
			plugin := newPlugin("photos", "Photos", "0.0.1")
			list.Plugins[1].DID, plugin.DID = "did:example:gallery", "did:example:gallery"
			list.Plugins = append(list.Plugins, plugin)
		}, []string{`plugin "photos": the did "did:example:gallery" is the one of the plugin "gallery"`}},
		{"the did of a listed plugin for a new one before it", func(list *catalog.List) {
			plugin := newPlugin("photos", "Photos", "0.0.1")
			plugin.DID = "did:example:events"
			list.Plugins = append([]catalog.Plugin{plugin}, list.Plugins...)
		}, []string{`plugin "photos": the did "did:example:events" is the one of the plugin "events"`}},
	})
}

func TestAWrongSourceStopsTheList(t *testing.T) {
	t.Parallel()

	checksum := checksumOf("source of events 0.0.1")
	checkMistakesStopTheList(t, []listMistake{
		{"a source that changed", func(list *catalog.List) {
			list.Plugins[0].Versions[1].Source = newArchive("other source")
		}, []string{`plugin "events": the version "0.0.1": the source.checksum is "` + checksumOf("other source")[:12] +
			`", and has to stay "` + checksum[:12] + `" as in the last list`}},
		{"a source that is gone", func(list *catalog.List) { list.Plugins[0].Versions[1].Source = catalog.Archive{} },
			[]string{`version "0.0.1": the source.checksum is "", and has to stay "` + checksum[:12] + `" as in the last list`}},
		{"a source that moved to an address without https", func(list *catalog.List) {
			list.Plugins[0].Versions[1].Source.URL = "http://example.com/events.zip"
		}, []string{`version "0.0.1": the source.url has to be an https address`}},
		{"a new version with only the address of its source", func(list *catalog.List) {
			list.Plugins[0].Versions = append([]catalog.PluginVersion{{
				Version: "0.0.3", PublishedAt: january(10), Source: catalog.Archive{URL: "https://example.com/events.zip"},
			}}, list.Plugins[0].Versions...)
		}, []string{`version "0.0.3": the source.checksum "" has to be 64`, "the source.size", "the source.unpacked_size"}},
		{"a source of a closed plugin without an address", func(list *catalog.List) {
			list.Plugins[1].Versions[0].Source.URL = ""
		}, []string{`plugin "gallery": the version "0.3.0": the source.url has to be an https address`}},
		{"a new version with the source of an older one", func(list *catalog.List) {
			newestVersion := newVersion("events", "0.0.3", january(10), list.Stores...)
			newestVersion.Source = list.Plugins[0].Versions[0].Source
			list.Plugins[0].Versions = append([]catalog.PluginVersion{newestVersion}, list.Plugins[0].Versions...)
		}, []string{"cannot be signed:\n" +
			`the plugin "events": the version "0.0.3" has the source of the version "0.0.2"`}},
		{"one source for two new versions", func(list *catalog.List) {
			plugin := newPlugin("photos", "Photos")
			plugin.Versions = []catalog.PluginVersion{
				newVersion("photos", "0.0.2", january(10)), newVersion("photos", "0.0.1", january(10)),
			}
			plugin.Versions[0].Source = plugin.Versions[1].Source
			list.Plugins = append(list.Plugins, plugin)
		}, []string{`plugin "photos": the version "0.0.1" has the source of the version "0.0.2"`}},
	})
}

func TestAWrongBuildStopsTheList(t *testing.T) {
	t.Parallel()

	checkMistakesStopTheList(t, []listMistake{
		{"a build that changed", func(list *catalog.List) {
			list.Plugins[0].Versions[1].Builds[0].Checksum = checksumOf("another build")
		}, []string{`plugin "events"`, `version "0.0.1"`, "build", checksumOf("another build")[:12]}},
		{"a build that gets another version", func(list *catalog.List) { list.Plugins[0].Versions[0].Version = "0.0.3" },
			[]string{`plugin "events": the version "0.0.3": the build for the store "`,
				`": its checksum is the one of the plugin "events": the version "0.0.2": the build for the store "`}},
		{"one build for two stores", func(list *catalog.List) {
			builds := list.Plugins[0].Versions[0].Builds
			builds[1].Checksum = builds[0].Checksum
		}, []string{`is the one of the plugin "events": the version "0.0.2": the build for the store "` +
			checksumOf("store of 0.22.0 on linux/amd64")[:12]}},
		{"one build for two new versions", func(list *catalog.List) {
			plugin := newPlugin("photos", "Photos")
			olderVersion := newVersion("photos", "0.0.1", january(10), list.Stores...)
			newestVersion := olderVersion
			newestVersion.Version = "0.0.2"
			plugin.Versions = []catalog.PluginVersion{newestVersion, olderVersion}
			list.Plugins = append(list.Plugins, plugin)
		}, []string{`plugin "photos": the version "0.0.1"`, `is the one of the plugin "photos": the version "0.0.2"`}},
		{"a build for no store", func(list *catalog.List) {
			list.Plugins[0].Versions[1].Builds[0].StoreChecksum = checksumOf("no store")
		}, []string{`version "0.0.1"`, checksumOf("no store")[:12], "no such store"}},
		{"a build there twice", func(list *catalog.List) {
			builds := list.Plugins[0].Versions[0].Builds
			builds[1].StoreChecksum = builds[0].StoreChecksum
		}, []string{`version "0.0.2"`, "twice"}},
		{"a build with a checksum in capitals", func(list *catalog.List) {
			build := &list.Plugins[0].Versions[0].Builds[0]
			build.Checksum = strings.ToUpper(build.Checksum)
		}, []string{`version "0.0.2"`, "checksum", "lower case"}},
		{"a build with an empty archive", func(list *catalog.List) {
			list.Plugins[0].Versions[0].Builds[0].Archive.Size = 0
		}, []string{`version "0.0.2"`, "archive.size"}},
		{"a build with an archive that unpacks to nothing", func(list *catalog.List) {
			list.Plugins[0].Versions[0].Builds[0].Archive.UnpackedSize = -1
		}, []string{`version "0.0.2"`, "archive.unpacked_size"}},
		{"a build with an archive without https", func(list *catalog.List) {
			list.Plugins[0].Versions[0].Builds[0].Archive.URL = "http://example.com/events.tar.gz"
		}, []string{`version "0.0.2"`, "archive.url", "https"}},
		{"a build of a closed plugin with a wrong archive", func(list *catalog.List) {
			list.Plugins[1].Versions[0].Builds[0].Archive.Checksum = "c1"
		}, []string{`plugin "gallery"`, `version "0.3.0"`, "archive.checksum"}},
	})
}

func TestEveryMistakeIsNamedAtOnce(t *testing.T) {
	t.Parallel()

	list := newNextList()
	list.Serial, list.Stores[0].Platform = 20, "linux"
	list.Plugins[0].Versions[0].Builds[0].Archive = catalog.Archive{}

	err := newSigner().CheckList(list, catalogtest.SignList(t, newLastList(), listKey), january(10))

	build := `the plugin "events": the version "0.0.2": the build for the store "` + list.Stores[0].Checksum[:12] + `": `
	checkErrorNames(t, err, "the serial 20", `the store "0.22.0" on "linux": `,
		build+"the archive.url", build+"the archive.size", build+"the archive.unpacked_size", build+"the archive.checksum")
}

func TestAChangeInTheLastListItselfIsFound(t *testing.T) {
	t.Parallel()

	list := newLastList()
	lastFile := catalogtest.SignList(t, list, listKey)
	list.Serial = 30
	list.Plugins[0].Versions[0].Builds[0].Checksum = checksumOf("another build")

	checkErrorNames(t, newSigner().CheckList(list, lastFile, january(10)), `plugin "events"`, "build")
}

func TestAPluginOpensAgainWhenTheSignerSaysSo(t *testing.T) {
	t.Parallel()

	lastFile := catalogtest.SignList(t, newLastList(), listKey)
	list := newNextList()
	list.Plugins[1].ClosedReason = ""
	signer := newSigner()
	signer.ReopenedIDs = []string{"gallery"}

	if err := signer.CheckList(list, lastFile, january(10)); err != nil {
		t.Errorf("CheckList() = %v for a plugin that opens again, want nil", err)
	}
}

func TestAnIDThatOpensNothingIsRejected(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"events", "photos", "gallery"} {
		signer := newSigner()
		signer.ReopenedIDs = []string{id}

		err := signer.CheckList(newNextList(), catalogtest.SignList(t, newLastList(), listKey), january(10))

		checkErrorNames(t, err, "ReopenedIDs", `"`+id+`"`)
	}
}

func TestTheFirstListOfARepositoryNamesNoPlugin(t *testing.T) {
	t.Parallel()

	firstList := newNextList()
	firstList.Plugins = nil

	for _, lastFile := range [][]byte{nil, {}} {
		if err := newSigner().CheckList(firstList, lastFile, january(10)); err != nil {
			t.Errorf("CheckList() = %v for a first list without a plugin, want nil", err)
		}
		checkErrorNames(t, newSigner().CheckList(newNextList(), lastFile, january(10)), "no last list")
	}
}

func TestTheLastListHasToBeASignedOne(t *testing.T) {
	t.Parallel()

	for name, lastFile := range map[string][]byte{
		"signed by another key":    catalogtest.SignList(t, newLastList(), otherKey),
		"that is a timestamp file": signText(timestampText(t, nil, nil), listKey),
		"broken off":               catalogtest.SignList(t, newLastList(), listKey)[:200],
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			checkErrorNames(t, newSigner().CheckList(newNextList(), lastFile, january(10)), "catalog: the last list file: ")
		})
	}
}

func TestAnExpiredListCanBeFollowed(t *testing.T) {
	t.Parallel()

	expiredList := newLastList()
	expiredList.Expires = january(9)

	err := newSigner().CheckList(newNextList(), catalogtest.SignList(t, expiredList, listKey), january(10))

	if err != nil {
		t.Errorf("CheckList() = %v after an expired list, want nil", err)
	}
}

func TestAVersionWithoutADateInTheLastListGetsOne(t *testing.T) {
	t.Parallel()

	lastList := newLastList()
	lastList.Plugins[0].Versions[0].PublishedAt = time.Time{}

	err := newSigner().CheckList(newNextList(), catalogtest.SignList(t, lastList, listKey), january(10))

	if err != nil {
		t.Errorf("CheckList() = %v for a version that gets its first date, want nil", err)
	}
}

func TestAVersionWithoutASourceInTheLastListGetsOne(t *testing.T) {
	t.Parallel()

	lastList := newLastList()
	lastList.Plugins[0].Versions[0].Source = catalog.Archive{}

	err := newSigner().CheckList(newNextList(), catalogtest.SignList(t, lastList, listKey), january(10))

	if err != nil {
		t.Errorf("CheckList() = %v for a version that gets its first source, want nil", err)
	}
}

func TestAProgramReadsWhatTheSignerSigns(t *testing.T) {
	t.Parallel()

	lastFile := catalogtest.SignList(t, newLastList(), listKey)

	file, err := newSigner().SignList(newNextList(), lastFile, january(10), listKey)

	if want := catalogtest.SignList(t, newNextList(), listKey); err != nil || !bytes.Equal(file, want) {
		t.Errorf("SignList() = %q, %v, want %q", file, err, want)
	}
}

func TestOnlyAListTheProgramsAcceptIsSigned(t *testing.T) {
	t.Parallel()

	lastFile := catalogtest.SignList(t, newLastList(), listKey)
	listSize := int64(len(catalogtest.SignList(t, newNextList(), listKey)))
	signer := newSigner()

	file, err := signer.SignList(newNextList(), lastFile, january(10), timestampKey)
	checkErrorNames(t, err, "catalog: ", "signature")
	if file != nil {
		t.Errorf("SignList() = %q with a key no program trusts, want no file", file)
	}

	signer.MaxListSize = listSize - 1
	file, err = signer.SignList(newNextList(), lastFile, january(10), listKey)
	checkErrorNames(t, err, "catalog: ", fmt.Sprintf("the list file has %d bytes", listSize))
	checkErrorNames(t, signer.CheckList(newNextList(), lastFile, january(10)), err.Error())
	if file != nil {
		t.Errorf("SignList() = %q for a list too large, want no file", file)
	}

	signer.MaxListSize = listSize
	if _, err = signer.SignList(newNextList(), lastFile, january(10), listKey); err != nil {
		t.Errorf("SignList() = %v for a list of the accepted size, want nil", err)
	}
}

func TestNoTimestampFileNamesAListTooLarge(t *testing.T) {
	t.Parallel()

	listFile := catalogtest.SignList(t, newNextList(), listKey)
	signer := newSigner()

	signer.MaxListSize = int64(len(listFile))
	if _, err := signer.SignTimestamp(listFile, january(20), timestampKey); err != nil {
		t.Errorf("SignTimestamp() = %v for a list of the accepted size, want nil", err)
	}

	signer.MaxListSize--
	file, err := signer.SignTimestamp(listFile, january(20), timestampKey)
	checkErrorNames(t, err, fmt.Sprintf("catalog: the list file has %d bytes", len(listFile)))
	if file != nil {
		t.Errorf("SignTimestamp() = %q for a list too large, want no file", file)
	}
}

func TestAnEmptySignerSignsNoList(t *testing.T) {
	t.Parallel()

	firstList := catalog.List{Serial: 30, Expires: january(31)}

	file, err := catalog.Signer{}.SignList(firstList, nil, january(10), listKey)

	if err == nil || file != nil {
		t.Errorf("SignList() = %q, %v, want an error", file, err)
	}
}
