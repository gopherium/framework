// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// newIDPattern matches words of lower case letters and digits that one hyphen joins, with a letter first.
var newIDPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// versionPattern matches three numbers that dots join, none with a zero in front.
var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// didPattern matches a decentralized identifier as the W3C defines it, such as did:web:example.com.
var didPattern = regexp.MustCompile(`^did:[a-z0-9]+:(:*([A-Za-z0-9._-]|%[0-9A-Fa-f]{2}))+$`)

// Rules is what a repository asks of a plugin, apart from its sources and builds. Empty Rules let no new plugin pass.
type Rules struct {
	// ReservedIDs and ReservedNames are what no new plugin can be called, such as the plugins a program has built in.
	ReservedIDs, ReservedNames []string
	// AllowedLicenses are the SPDX identifiers of the licenses a plugin can have.
	AllowedLicenses []string
	// MaxIDLength, MaxDIDLength and MaxDescriptionLength are the most characters these texts can have.
	MaxIDLength, MaxDIDLength, MaxDescriptionLength int
	// MaxNameLength is the most characters the name of a plugin or of an author can have.
	MaxNameLength int
}

// CheckPlugin returns every rule plugin breaks, and accepts each field that is the same in listedPlugins.
func (r Rules) CheckPlugin(plugin Plugin, listedPlugins []Plugin) error {
	listedPlugin := pluginOf(listedPlugins, plugin.ID)
	isNew := listedPlugin.ID == ""
	errs := []error{checkVersions(plugin), checkNotClosed(listedPlugin)}
	for _, check := range []struct {
		isChanged bool
		err       error
	}{
		{isNew, r.checkID(plugin.ID, listedPlugins)},
		{plugin.DID != listedPlugin.DID, field{"did", plugin.DID}.checkLength(r.MaxDIDLength)},
		{plugin.DID != listedPlugin.DID, checkDID(plugin, listedPlugin.DID, listedPlugins)},
		{plugin.Name != listedPlugin.Name, r.checkName(plugin, listedPlugins)},
		{plugin.Description != listedPlugin.Description,
			field{"description", plugin.Description}.checkText(r.MaxDescriptionLength)},
		{!slices.Equal(plugin.Authors, listedPlugin.Authors), r.checkAuthors(plugin.Authors, listedPlugin.Authors)},
		{!slices.Equal(plugin.SecurityContacts, listedPlugin.SecurityContacts),
			checkSecurityContacts(plugin.SecurityContacts, listedPlugin.SecurityContacts)},
		{plugin.License != listedPlugin.License, r.checkLicense(plugin.License)},
		{plugin.SourceURL != listedPlugin.SourceURL, field{"source_url", plugin.SourceURL}.checkURL()},
	} {
		if isNew || check.isChanged {
			errs = append(errs, check.err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("catalog: the plugin %q cannot be listed:\n%w", plugin.ID, err)
	}
	return nil
}

// checkID returns what is wrong with id, the one of a new plugin beside listedPlugins.
func (r Rules) checkID(id string, listedPlugins []Plugin) error {
	var errs []error
	if !newIDPattern.MatchString(id) {
		errs = append(errs, fmt.Errorf("the id %q has to be words of lower case letters and digits joined by one hyphen, "+
			"and start with a letter", id))
	}
	takenIDs := slices.Clone(r.ReservedIDs)
	for _, listedPlugin := range listedPlugins {
		takenIDs = append(takenIDs, listedPlugin.ID)
	}
	idField := field{"id", id}
	return errors.Join(append(errs, idField.checkLength(r.MaxIDLength), idField.checkNotTaken(takenIDs))...)
}

// checkName returns what is wrong with the name of plugin beside the other listedPlugins.
func (r Rules) checkName(plugin Plugin, listedPlugins []Plugin) error {
	nameField := field{"name", plugin.Name}
	errs := []error{nameField.checkText(r.MaxNameLength)}
	if strings.ContainsFunc(plugin.Name, func(character rune) bool { return character > unicode.MaxASCII }) {
		errs = append(errs, fmt.Errorf("the name %+q can only have letters, digits and signs of ASCII", plugin.Name))
	}
	takenNames := slices.Clone(r.ReservedNames)
	for _, listedPlugin := range listedPlugins {
		if listedPlugin.ID != plugin.ID {
			takenNames = append(takenNames, listedPlugin.Name)
		}
	}
	return errors.Join(append(errs, nameField.checkNotTaken(takenNames))...)
}

// checkAuthors returns what is wrong with authors, and accepts each name and each address that listedAuthors have.
func (r Rules) checkAuthors(authors, listedAuthors []Author) error {
	if len(authors) == 0 {
		return errors.New("there is no author")
	}
	var errs []error
	for i, author := range authors {
		var nameErr, urlErr error
		if !slices.ContainsFunc(listedAuthors, func(other Author) bool { return other.Name == author.Name }) {
			nameErr = field{"name", author.Name}.checkText(r.MaxNameLength)
		}
		if !slices.ContainsFunc(listedAuthors, func(other Author) bool { return other.URL == author.URL }) {
			urlErr = field{"url", author.URL}.checkOptionalURL()
		}
		errs = append(errs, labelErrors(fmt.Sprintf("the author %d", i+1), nameErr, urlErr))
	}
	return errors.Join(errs...)
}

// checkSecurityContacts returns what is wrong with contacts, and accepts each one that listedContacts have.
func checkSecurityContacts(contacts, listedContacts []SecurityContact) error {
	if len(contacts) == 0 {
		return errors.New("there is no security contact, a page that says how to report a security problem")
	}
	var errs []error
	for i, contact := range contacts {
		if !slices.Contains(listedContacts, contact) {
			errs = append(errs, labelErrors(fmt.Sprintf("the security contact %d", i+1), field{"url", contact.URL}.checkURL()))
		}
	}
	return errors.Join(errs...)
}

// checkLicense returns an error when license is not exactly one of the allowed ones.
func (r Rules) checkLicense(license string) error {
	if slices.Contains(r.AllowedLicenses, license) {
		return nil
	}
	return fmt.Errorf("the license %q has to be exactly one of: %s", license, strings.Join(r.AllowedLicenses, ", "))
}

// pluginOf returns the plugin id of plugins, or an empty one.
func pluginOf(plugins []Plugin, id string) Plugin {
	list := List{Plugins: plugins}
	plugin, _ := list.Plugin(id)
	return plugin
}

// checkNotClosed returns an error when plugin was closed.
func checkNotClosed(plugin Plugin) error {
	if plugin.ClosedReason == "" {
		return nil
	}
	return fmt.Errorf("the id %q stays taken, because the plugin was closed: %s", plugin.ID, plugin.ClosedReason)
}

// checkDID returns what is wrong with the DID of plugin, which was listedDID before, beside the other ones of plugins.
func checkDID(plugin Plugin, listedDID string, plugins []Plugin) error {
	var errs []error
	if listedDID != "" && plugin.DID != listedDID {
		errs = append(errs, fmt.Errorf("the did is %+q, and has to stay %q", plugin.DID, listedDID))
	}
	if plugin.DID == "" {
		return errors.Join(errs...)
	}
	if !didPattern.MatchString(plugin.DID) {
		errs = append(errs, fmt.Errorf("the did %+q is no decentralized identifier such as did:web:example.com", plugin.DID))
	}
	index := slices.IndexFunc(plugins, func(other Plugin) bool {
		return strings.EqualFold(other.DID, plugin.DID) && other.ID != plugin.ID
	})
	if index >= 0 {
		errs = append(errs, fmt.Errorf("the did %+q is the one of the plugin %q", plugin.DID, plugins[index].ID))
	}
	return errors.Join(errs...)
}

// checkVersions returns what is wrong with the versions of plugin, and accepts a closed plugin that has none.
func checkVersions(plugin Plugin) error {
	if len(plugin.Versions) == 0 && plugin.ClosedReason == "" {
		return errors.New("there is no version")
	}
	var errs []error
	previousVersion := ""
	for _, pluginVersion := range plugin.Versions {
		version := pluginVersion.Version
		if !versionPattern.MatchString(version) {
			errs = append(errs, fmt.Errorf("the version %q has to be three numbers joined by dots, such as 1.4.0", version))
			continue
		}
		if previousVersion != "" && compareVersions(previousVersion, version) <= 0 {
			errs = append(errs, fmt.Errorf("the version %s comes after %s, and has to be there once with the newest first",
				version, previousVersion))
		}
		previousVersion = version
	}
	return errors.Join(errs...)
}

// compareVersions returns -1 when version is older than otherVersion, 0 when they are the same, and 1 when it is newer.
func compareVersions(version, otherVersion string) int {
	return slices.CompareFunc(strings.Split(version, "."), strings.Split(otherVersion, "."),
		func(number, otherNumber string) int {
			return cmp.Or(cmp.Compare(len(number), len(otherNumber)), cmp.Compare(number, otherNumber))
		})
}
