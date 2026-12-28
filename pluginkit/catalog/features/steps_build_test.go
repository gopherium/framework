// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"errors"
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/catalog"
)

// buildWorld is the list of one scenario and what a program found in it.
type buildWorld struct {
	list    catalog.List
	version string
	build   catalog.Build
	err     error
}

// storeChecksumOf returns the checksum the test gives the store of a program.
func storeChecksumOf(program, platform string) string {
	return "store of " + program + " on " + platform
}

// addStores lists a store for each row of table: program, platform.
func (w *buildWorld) addStores(table *godog.Table) {
	for _, row := range table.Rows[1:] {
		program, platform := row.Cells[0].Value, row.Cells[1].Value
		w.list.Stores = append(w.list.Stores, catalog.Store{
			Version: program, Platform: platform, Checksum: storeChecksumOf(program, platform),
		})
	}
}

// addPlugin lists the plugin id with a build for each row of table: version, program, platform.
func (w *buildWorld) addPlugin(id string, table *godog.Table) {
	plugin := catalog.Plugin{ID: id}
	for _, row := range table.Rows[1:] {
		version := row.Cells[0].Value
		if count := len(plugin.Versions); count == 0 || plugin.Versions[count-1].Version != version {
			plugin.Versions = append(plugin.Versions, catalog.PluginVersion{Version: version})
		}
		lastVersion := &plugin.Versions[len(plugin.Versions)-1]
		lastVersion.Builds = append(lastVersion.Builds, catalog.Build{
			StoreChecksum: storeChecksumOf(row.Cells[1].Value, row.Cells[2].Value),
		})
	}
	w.list.Plugins = append(w.list.Plugins, plugin)
}

// closePlugin closes the listed plugin id for reason.
func (w *buildWorld) closePlugin(id, reason string) {
	for i := range w.list.Plugins {
		if w.list.Plugins[i].ID == id {
			w.list.Plugins[i].ClosedReason = reason
		}
	}
}

// findBuild looks for the plugin id as a program on platform does.
func (w *buildWorld) findBuild(program, platform, id string) {
	var store catalog.Store
	if store, w.err = w.list.Store(program, platform); w.err == nil {
		w.version, w.build, w.err = w.list.NewestBuild(id, store.Checksum)
	}
}

// checkFoundVersion checks that the program found version compiled for program on platform.
func (w *buildWorld) checkFoundVersion(version, program, platform string) error {
	if w.err != nil {
		return w.err
	}
	if w.version != version || w.build.StoreChecksum != storeChecksumOf(program, platform) {
		return fmt.Errorf("it found the version %s for the %s", w.version, w.build.StoreChecksum)
	}
	return nil
}

// checkReason checks that the program found nothing for the reason want, with each of texts in the error.
func (w *buildWorld) checkReason(want error, texts ...string) error {
	if w.version != "" || w.build != (catalog.Build{}) {
		return fmt.Errorf("it found the version %q with the build %+v", w.version, w.build)
	}
	if !errors.Is(w.err, want) {
		return fmt.Errorf("the error is %w, want %w", w.err, want)
	}
	for _, text := range texts {
		if !strings.Contains(w.err.Error(), text) {
			return fmt.Errorf("the error does not name %q: %w", text, w.err)
		}
	}
	return nil
}

// bindBuildSteps binds the steps of build.feature.
func bindBuildSteps(sc *godog.ScenarioContext, w *buildWorld) {
	sc.Step(`^a list with the stores$`, w.addStores)
	sc.Step(`^the plugin "([^"]*)" with the builds$`, w.addPlugin)
	sc.Step(`^"([^"]*)" was closed because "([^"]*)"$`, w.closePlugin)
	sc.Step(`^a program (\S+) on (\S+) looks for "([^"]*)"$`, w.findBuild)
	sc.Step(`^it finds the version (\S+) compiled for (\S+) on (\S+)$`, w.checkFoundVersion)
	sc.Step(`^it finds nothing, because no version of "([^"]*)" fits it$`, func(id string) error {
		return w.checkReason(catalog.ErrNoFittingVersion, id)
	})
	sc.Step(`^it finds nothing, because "([^"]*)" is not on the list$`, func(id string) error {
		return w.checkReason(catalog.ErrPluginNotListed, id)
	})
	sc.Step(`^it finds nothing, because "([^"]*)" was closed: "([^"]*)"$`, func(id, reason string) error {
		return w.checkReason(catalog.ErrPluginClosed, id, reason)
	})
	sc.Step(`^it finds nothing, because the list has no store for (\S+) on (\S+)$`, func(program, platform string) error {
		return w.checkReason(catalog.ErrStoreNotListed, program, platform)
	})
}
