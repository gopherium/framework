// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/catalog"
)

// rulesWorld is the repository of one scenario and what it answered an author.
type rulesWorld struct {
	rules         catalog.Rules
	listedPlugins []catalog.Plugin
	// template has the fields of every new plugin but its id, its name and its versions.
	template catalog.Plugin
	err      error
}

// newRulesWorld returns the world of one scenario.
func newRulesWorld() *rulesWorld {
	return &rulesWorld{
		rules: catalog.Rules{MaxIDLength: 38, MaxDIDLength: 32, MaxNameLength: 50, MaxDescriptionLength: 140},
		template: catalog.Plugin{
			Description: "Does one thing.", License: "MIT", SourceURL: "https://example.com/source",
			Authors:          []catalog.Author{{Name: "Maria Perez"}},
			SecurityContacts: []catalog.SecurityContact{{URL: "https://example.com/security"}},
		},
	}
}

// newPlugin returns the plugin id called name with versions, the newest first.
func (w *rulesWorld) newPlugin(id, name string, versions ...string) catalog.Plugin {
	plugin := w.template
	plugin.ID, plugin.Name = id, name
	for _, version := range versions {
		plugin.Versions = append(plugin.Versions, catalog.PluginVersion{Version: version})
	}
	return plugin
}

// offerPlugin offers the plugin id called name, where name can have escapes such as \u0415.
func (w *rulesWorld) offerPlugin(id, name string) error {
	unquotedName, err := strconv.Unquote(`"` + name + `"`)
	if err != nil {
		return err
	}
	w.err = w.rules.CheckPlugin(w.newPlugin(id, unquotedName, "0.0.1"), w.listedPlugins)
	return nil
}

// offerVersions offers the plugin id with versions, which a comma separates.
func (w *rulesWorld) offerVersions(id, versions string) {
	w.err = w.rules.CheckPlugin(w.newPlugin(id, "Gallery", strings.Split(versions, ", ")...), w.listedPlugins)
}

// offerChange offers the listed plugin id again after change.
func (w *rulesWorld) offerChange(id string, change func(plugin *catalog.Plugin)) error {
	list := catalog.List{Plugins: w.listedPlugins}
	plugin, err := list.Plugin(id)
	if err != nil {
		return err
	}
	change(&plugin)
	w.err = w.rules.CheckPlugin(plugin, w.listedPlugins)
	return nil
}

// checkErrorNames checks that err has each text in quotes of quotedTexts.
func checkErrorNames(err error, quotedTexts string) error {
	if err == nil {
		return errors.New("there is no error")
	}
	for _, match := range quotedPattern.FindAllStringSubmatch(quotedTexts, -1) {
		if !strings.Contains(err.Error(), match[1]) {
			return fmt.Errorf("the error does not name %q: %w", match[1], err)
		}
	}
	return nil
}

// bindRulesSteps binds the steps of rules.feature.
func bindRulesSteps(sc *godog.ScenarioContext, w *rulesWorld) {
	sc.Step(`^a repository that lists the plugin "([^"]*)" called "([^"]*)"$`, func(id, name string) {
		w.listedPlugins = []catalog.Plugin{w.newPlugin(id, name, "0.0.1")}
	})
	sc.Step(`^it reserves the id "([^"]*)" and the name "([^"]*)"$`, func(id, name string) {
		w.rules.ReservedIDs, w.rules.ReservedNames = []string{id}, []string{name}
	})
	sc.Step(`^it takes the licenses "([^"]*)" and "([^"]*)"$`, func(license, otherLicense string) {
		w.rules.AllowedLicenses = []string{license, otherLicense}
	})
	sc.Step(`^the repository now takes only the license "([^"]*)" and names of (\d+) characters$`,
		func(license string, maxLength int) {
			w.rules.AllowedLicenses, w.rules.MaxNameLength = []string{license}, maxLength
		})
	sc.Step(`^"events" has the license "([^"]*)"$`, func(license string) { w.listedPlugins[0].License = license })
	sc.Step(`^"events" has the DID "([^"]*)"$`, func(did string) { w.listedPlugins[0].DID = did })
	sc.Step(`^"events" was closed because "([^"]*)"$`, func(reason string) { w.listedPlugins[0].ClosedReason = reason })
	sc.Step(`^an author's plugin has the license "([^"]*)" and the source address "([^"]*)"$`,
		func(license, address string) { w.template.License, w.template.SourceURL = license, address })
	sc.Step(`^an author's plugin has the authors "([^"]*)" and "([^"]*)"$`, func(name, otherName string) {
		w.template.Authors = []catalog.Author{{Name: name}, {Name: otherName}}
	})
	sc.Step(`^an author's plugin has no security contact$`, func() { w.template.SecurityContacts = nil })
	sc.Step(`^an author's plugin has the DID "([^"]*)"$`, func(did string) { w.template.DID = did })
	sc.Step(`^an author offers the plugin "([^"]*)" called "([^"]*)"$`, w.offerPlugin)
	sc.Step(`^an author offers the plugin "([^"]*)" with the versions "([^"]*)"$`, w.offerVersions)
	sc.Step(`^the author of "([^"]*)" offers the version (\S+)$`, func(id, version string) error {
		return w.offerChange(id, func(plugin *catalog.Plugin) {
			plugin.Versions = append([]catalog.PluginVersion{{Version: version}}, plugin.Versions...)
		})
	})
	sc.Step(`^the author of "([^"]*)" changes their address to "([^"]*)"$`, func(id, address string) error {
		return w.offerChange(id, func(plugin *catalog.Plugin) {
			plugin.Authors = []catalog.Author{{Name: plugin.Authors[0].Name, URL: address}}
		})
	})
	sc.Step(`^the author of "([^"]*)" changes its DID to "([^"]*)"$`, func(id, did string) error {
		return w.offerChange(id, func(plugin *catalog.Plugin) { plugin.DID = did })
	})
	sc.Step(`^it is accepted$`, func() error { return w.err })
	sc.Step(`^it is not accepted, because of (.*)$`, func(quotedTexts string) error {
		return checkErrorNames(w.err, quotedTexts)
	})
}
