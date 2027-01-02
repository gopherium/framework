// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/catalog"
)

// searchWorld is the list of one scenario and the plugins a person found in it.
type searchWorld struct {
	list    catalog.List
	plugins []catalog.Plugin
}

// addPlugins lists a plugin for each row of table: id, name, authors, which a comma separates, and description.
func (w *searchWorld) addPlugins(table *godog.Table) {
	for _, row := range table.Rows[1:] {
		plugin := catalog.Plugin{ID: row.Cells[0].Value, Name: row.Cells[1].Value, Description: row.Cells[3].Value}
		for authorName := range strings.SplitSeq(row.Cells[2].Value, ", ") {
			plugin.Authors = append(plugin.Authors, catalog.Author{Name: authorName})
		}
		w.list.Plugins = append(w.list.Plugins, plugin)
	}
}

// closePlugin closes the listed plugin id for reason.
func (w *searchWorld) closePlugin(id, reason string) {
	for i := range w.list.Plugins {
		if w.list.Plugins[i].ID == id {
			w.list.Plugins[i].ClosedReason = reason
		}
	}
}

// checkNoBuild checks that the listed plugin id has no build for a program.
func (w *searchWorld) checkNoBuild(id string) error {
	_, _, err := w.list.NewestBuild(id, hexChecksum("store"))
	if !errors.Is(err, catalog.ErrNoFittingVersion) {
		return fmt.Errorf("the program gets the error %w, want %w", err, catalog.ErrNoFittingVersion)
	}
	return nil
}

// checkPlugins checks that the person sees the plugins whose ids are in quotes, in that order.
func (w *searchWorld) checkPlugins(quotedIDs string) error {
	var got, want []string
	for _, plugin := range w.plugins {
		got = append(got, plugin.ID)
	}
	for _, match := range quotedPattern.FindAllStringSubmatch(quotedIDs, -1) {
		want = append(want, match[1])
	}
	if !slices.Equal(got, want) {
		return fmt.Errorf("they see %q, want %q", got, want)
	}
	return nil
}

// bindSearchSteps binds the steps of search.feature.
func bindSearchSteps(sc *godog.ScenarioContext, w *searchWorld) {
	sc.Step(`^a list with the plugins$`, w.addPlugins)
	sc.Step(`^"([^"]*)" was closed because "([^"]*)"$`, w.closePlugin)
	sc.Step(`^"([^"]*)" has no build for the program$`, w.checkNoBuild)
	sc.Step(`^a person searches for "([^"]*)"$`, func(search string) {
		w.plugins = w.list.Search(catalog.Query{Search: search})
	})
	sc.Step(`^a person looks for the author "([^"]*)"$`, func(author string) {
		w.plugins = w.list.Search(catalog.Query{Author: author})
	})
	sc.Step(`^a person searches for "([^"]*)" by the author "([^"]*)"$`, func(search, author string) {
		w.plugins = w.list.Search(catalog.Query{Search: search, Author: author})
	})
	sc.Step(`^they see (no plugin|"[^"]*"|".*" in that order)$`, w.checkPlugins)
}
