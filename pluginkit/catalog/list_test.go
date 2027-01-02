// SPDX-License-Identifier: Apache-2.0

package catalog_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gopherium/framework/pluginkit/catalog"
)

// january returns the start of a day in January 2027.
func january(day int) time.Time { return time.Date(2027, time.January, day, 0, 0, 0, 0, time.UTC) }

// newBuild returns a build for the store of storeChecksum with an archive of its own.
func newBuild(pluginVersion, storeChecksum string) catalog.Build {
	return catalog.Build{
		StoreChecksum: storeChecksum,
		Checksum:      "checksum of " + pluginVersion + " for " + storeChecksum,
		Archive: catalog.Archive{
			URL:  "https://example.com/events-" + pluginVersion + "-" + storeChecksum + ".tar.gz",
			Size: 71680, UnpackedSize: 217088, Checksum: "checksum of the archive",
		},
	}
}

// newList returns a list with two stores, an open plugin with two versions and a closed one.
func newList() catalog.List {
	return catalog.List{
		Serial: 20, Expires: january(31),
		Stores: []catalog.Store{
			{Version: "0.21.0", Platform: "linux/amd64", Checksum: "store-21"},
			{Version: "0.22.0", Platform: "linux/amd64", Checksum: "store-22"},
			{Version: "0.22.0", Platform: "linux/arm64", Checksum: "store-22-arm"},
		},
		Plugins: []catalog.Plugin{
			{
				ID: "gallery", DID: "did:example:gallery", Name: "Gallery", ClosedReason: "it lets strangers read drafts",
				Versions: []catalog.PluginVersion{{Version: "0.3.0", Builds: []catalog.Build{newBuild("0.3.0", "store-22")}}},
			},
			{
				ID: "events", DID: "did:example:events", Name: "Events", Description: "Takes reservations.",
				Authors:          []catalog.Author{{Name: "Maria Perez", URL: "https://example.com/maria"}},
				SecurityContacts: []catalog.SecurityContact{{URL: "https://example.com/maria/security"}},
				License:          "Apache-2.0", SourceURL: "https://example.com/maria/events",
				Versions: []catalog.PluginVersion{
					{Version: "0.0.2", PublishedAt: january(2), Builds: []catalog.Build{newBuild("0.0.2", "store-22")}},
					{Version: "0.0.1", PublishedAt: january(1),
						Builds: []catalog.Build{newBuild("0.0.1", "store-22"), newBuild("0.0.1", "store-21")}},
				},
			},
		},
	}
}

func TestAPluginIsFoundByItsIDEvenWhenItWasClosed(t *testing.T) {
	t.Parallel()

	list := newList()
	for _, want := range list.Plugins {
		if plugin, err := list.Plugin(want.ID); err != nil || !reflect.DeepEqual(plugin, want) {
			t.Errorf("Plugin(%q) = %+v, %v, want %+v", want.ID, plugin, err, want)
		}
	}
}

func TestAPluginThatIsNotListedIsNotFound(t *testing.T) {
	t.Parallel()

	list := newList()
	plugin, err := list.Plugin("feed")

	if !errors.Is(err, catalog.ErrPluginNotListed) || !reflect.DeepEqual(plugin, catalog.Plugin{}) {
		t.Errorf("Plugin(feed) = %+v, %v, want no plugin and %v", plugin, err, catalog.ErrPluginNotListed)
	}
	checkErrorNames(t, err, "feed")
}

func TestTheStoreOfAProgramIsFoundByItsVersionAndPlatform(t *testing.T) {
	t.Parallel()

	list := newList()
	for _, want := range list.Stores {
		if store, err := list.Store(want.Version, want.Platform); err != nil || store != want {
			t.Errorf("Store(%q, %q) = %+v, %v, want %+v", want.Version, want.Platform, store, err, want)
		}
	}
}

func TestAProgramWithoutAStoreIsToldSo(t *testing.T) {
	t.Parallel()

	list := newList()
	for _, program := range [][2]string{{"0.21.0", "linux/arm64"}, {"0.20.0", "linux/amd64"}} {
		store, err := list.Store(program[0], program[1])

		if !errors.Is(err, catalog.ErrStoreNotListed) || store != (catalog.Store{}) {
			t.Errorf("Store(%q, %q) = %+v, %v, want no store and %v", program[0], program[1], store, err,
				catalog.ErrStoreNotListed)
		}
		checkErrorNames(t, err, program[0], program[1])
	}
}

func TestTheNewestVersionThatFitsTheStoreIsFound(t *testing.T) {
	t.Parallel()

	list := newList()
	for storeChecksum, wantVersion := range map[string]string{"store-22": "0.0.2", "store-21": "0.0.1"} {
		version, build, err := list.NewestBuild("events", storeChecksum)

		if err != nil || version != wantVersion {
			t.Errorf("NewestBuild(events, %q) = %q, %v, want %q", storeChecksum, version, err, wantVersion)
		}
		if want := newBuild(wantVersion, storeChecksum); build != want {
			t.Errorf("NewestBuild(events, %q) = %+v, want %+v", storeChecksum, build, want)
		}
	}
}

func TestTheListSaysWhyThereIsNoBuild(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, id, storeChecksum string
		want                    error
		wantTexts               []string
	}{
		{"the plugin is not listed", "feed", "store-22", catalog.ErrPluginNotListed, []string{"feed"}},
		{"the plugin is closed", "gallery", "store-22", catalog.ErrPluginClosed,
			[]string{"gallery", "it lets strangers read drafts"}},
		{"no version fits", "events", "store-22-arm", catalog.ErrNoFittingVersion, []string{"events", "store-22-arm"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			list := newList()
			version, build, err := list.NewestBuild(tc.id, tc.storeChecksum)

			if version != "" || build != (catalog.Build{}) {
				t.Errorf("NewestBuild(%q, %q) = %q, %+v, want no build", tc.id, tc.storeChecksum, version, build)
			}
			if !errors.Is(err, tc.want) {
				t.Errorf("NewestBuild(%q, %q) = %v, want %v", tc.id, tc.storeChecksum, err, tc.want)
			}
			checkErrorNames(t, err, tc.wantTexts...)
		})
	}
}

// checkErrorNames checks that err holds each of texts.
func checkErrorNames(t *testing.T, err error, texts ...string) {
	t.Helper()
	if err == nil || slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(err.Error(), text) }) {
		t.Errorf("the error is %v, want it to name each of %q", err, texts)
	}
}
