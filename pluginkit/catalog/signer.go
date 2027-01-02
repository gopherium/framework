// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"cmp"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// listedIDPattern matches an id that is safe in a path, those of older rules too.
var listedIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// storeVersionPattern matches a version of a program, such as 0.22.0, 0.23.0-rc.1 or 0.22.0+build.7.
var storeVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`)

// platformPattern matches what a program runs on, such as linux/amd64.
var platformPattern = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9]+$`)

// Signer checks and signs the files of one repository, a list against the last one alone. An empty one signs nothing.
type Signer struct {
	// ListKeys are the public keys that the programs trust to sign a list.
	ListKeys []ed25519.PublicKey
	// MaxListSize is the most bytes a list file can have.
	MaxListSize int64
	// MaxValidity is the longest time from now to the expiry of a list.
	MaxValidity time.Duration
	// ReopenedIDs are the plugins that were closed in the last list and are open in the next one.
	ReopenedIDs []string
}

// CheckList returns every mistake in list, which follows the list file lastFile, or no file when it is the first list.
func (s Signer) CheckList(list List, lastFile []byte, now time.Time) error {
	_, err := s.checkAndEncodeList(list, lastFile, now)
	return err
}

// SignList returns the list file of list, signed with key, once CheckList finds no mistake and a program can read it.
func (s Signer) SignList(list List, lastFile []byte, now time.Time, key ed25519.PrivateKey) ([]byte, error) {
	data, err := s.checkAndEncodeList(list, lastFile, now)
	if err != nil {
		return nil, err
	}
	file := signData(data, key)
	if _, err := ReadList(file, s.ListKeys); err != nil {
		return nil, err
	}
	return file, nil
}

// SignTimestamp returns the timestamp file, signed with key, that names listFile as the newest one until expires.
func (s Signer) SignTimestamp(listFile []byte, expires time.Time, key ed25519.PrivateKey) ([]byte, error) {
	list, err := ReadList(listFile, s.ListKeys)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(timestampContent{
		fileHeader: timestampHeader, Serial: list.Serial, Expires: expires,
		Size: int64(len(listFile)), Checksum: checksumOf(listFile),
	})
	if err := cmp.Or(s.checkFileSize(len(listFile)), err); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	return signData(data, key), nil
}

// checkAndEncodeList returns the content of the list file of list, once list has no mistake after lastFile.
func (s Signer) checkAndEncodeList(list List, lastFile []byte, now time.Time) ([]byte, error) {
	lastList, err := s.readLastList(lastFile)
	if err != nil {
		return nil, err
	}
	data, encodingErr := json.Marshal(listContent{fileHeader: listHeader, List: list})
	err = errors.Join(
		encodingErr, s.checkFileSize(signatureLineSize+len(data)),
		s.checkSerialAndExpiry(list, lastList.Serial, now), checkFirstList(list, lastFile),
		checkStores(list.Stores, lastList.Stores), checkPlugins(list, lastList.Plugins, now),
		checkChecksumsNotReused(list.Plugins, lastList.Plugins),
		s.checkLastPlugins(list.Plugins, lastList.Plugins), s.checkReopenedIDs(list.Plugins, lastList.Plugins),
	)
	if err != nil {
		return nil, fmt.Errorf("catalog: the list cannot be signed:\n%w", err)
	}
	return data, nil
}

// checkFileSize returns an error when a list file of size bytes is too large.
func (s Signer) checkFileSize(size int) error {
	if int64(size) > s.MaxListSize {
		return fmt.Errorf("the list file has %d bytes, and can have at most %d bytes", size, s.MaxListSize)
	}
	return nil
}

// readLastList returns the list of lastFile, or an empty one for no file.
func (s Signer) readLastList(lastFile []byte) (List, error) {
	if len(lastFile) == 0 {
		return List{}, nil
	}
	var lastList listContent
	if err := readSignedFile(lastFile, s.ListKeys, listHeader, &lastList); err != nil {
		return List{}, fmt.Errorf("catalog: the last list file: %w", err)
	}
	return lastList.List, nil
}

// checkSerialAndExpiry returns an error for a serial no program or later list could use, and for a wrong expiry.
func (s Signer) checkSerialAndExpiry(list List, lastSerial int64, now time.Time) error {
	errs := []error{checkExpiry(list.Expires, now)}
	if list.Serial <= lastSerial {
		errs = append(errs, fmt.Errorf("the serial %d has to be above %d, the one of the last list", list.Serial, lastSerial))
	}
	if list.Serial > now.Unix() {
		errs = append(errs, fmt.Errorf("the serial %d has to be at most %d, the Unix time of now", list.Serial, now.Unix()))
	}
	if latest := now.Add(s.MaxValidity); list.Expires.After(latest) {
		errs = append(errs, fmt.Errorf("the expiry %s has to be at most %s",
			list.Expires.UTC().Format(time.RFC3339), latest.UTC().Format(time.RFC3339)))
	}
	return errors.Join(errs...)
}

// checkFirstList returns an error for a list with plugins that has no lastFile before it.
func checkFirstList(list List, lastFile []byte) error {
	if len(lastFile) == 0 && len(list.Plugins) > 0 {
		return errors.New("there is no last list file, and the first list of a repository can name no plugin")
	}
	return nil
}

// checkStores returns what is wrong with each of stores, which follow lastStores.
func checkStores(stores, lastStores []Store) error {
	var errs []error
	for i, store := range stores {
		var onceErr error
		if slices.ContainsFunc(stores[:i], func(other Store) bool {
			return other.Checksum == store.Checksum || isForSameProgram(other, store)
		}) {
			onceErr = errors.New("it is there twice")
		}
		errs = append(errs, labelErrors(fmt.Sprintf("the store %q on %q", store.Version, store.Platform), onceErr,
			checkVersionAndPlatform(store), checkSameProgram(store, lastStores),
			field{"checksum", store.Checksum}.checkChecksum(), checkArchive("archive", store.Archive)))
	}
	return errors.Join(errs...)
}

// isForSameProgram reports whether store and otherStore are for one version of the program on one platform.
func isForSameProgram(store, otherStore Store) bool {
	return store.Version == otherStore.Version && store.Platform == otherStore.Platform
}

// checkSameProgram returns an error when lastStores has the checksum of store for another version or platform.
func checkSameProgram(store Store, lastStores []Store) error {
	index := slices.IndexFunc(lastStores, func(lastStore Store) bool { return lastStore.Checksum == store.Checksum })
	if index < 0 || isForSameProgram(store, lastStores[index]) {
		return nil
	}
	return fmt.Errorf("its checksum %.12q is the one of the store %q on %q in the last list",
		store.Checksum, lastStores[index].Version, lastStores[index].Platform)
}

// checkVersionAndPlatform returns an error when no program could name the version and the platform of store.
func checkVersionAndPlatform(store Store) error {
	if storeVersionPattern.MatchString(store.Version) && platformPattern.MatchString(store.Platform) {
		return nil
	}
	return errors.New("it has to have a version such as 0.22.0 and a platform such as linux/amd64")
}

// checkPlugins returns what is wrong with each plugin of list, which has the stores of its builds, after lastPlugins.
func checkPlugins(list List, lastPlugins []Plugin, now time.Time) error {
	var errs []error
	for i, plugin := range list.Plugins {
		lastPlugin := pluginOf(lastPlugins, plugin.ID)
		pluginErrs := []error{checkVersions(plugin), checkSourcesNotReused(plugin, lastPlugin)}
		if plugin.DID != lastPlugin.DID {
			pluginErrs = append(pluginErrs, checkDID(plugin, lastPlugin.DID, slices.Concat(lastPlugins, list.Plugins[:i])))
		}
		if !listedIDPattern.MatchString(plugin.ID) {
			pluginErrs = append(pluginErrs, errors.New("its id can only have lower case letters, digits and hyphens, "+
				"and has to start with a letter"))
		}
		if pluginOf(list.Plugins[:i], plugin.ID).ID != "" {
			pluginErrs = append(pluginErrs, errors.New("it is there twice"))
		}
		for _, pluginVersion := range plugin.Versions {
			lastVersion := versionOf(lastPlugin, pluginVersion.Version)
			pluginErrs = append(pluginErrs, labelErrors(fmt.Sprintf("the version %q", pluginVersion.Version),
				checkPublishedAt(pluginVersion.PublishedAt, lastVersion.PublishedAt, now),
				checkSource(pluginVersion.Source, lastVersion.Source),
				checkBuilds(pluginVersion.Builds, lastVersion.Builds, list.Stores)))
		}
		errs = append(errs, labelErrors(fmt.Sprintf("the plugin %q", plugin.ID), pluginErrs...))
	}
	return errors.Join(errs...)
}

// versionOf returns version of plugin, or an empty one.
func versionOf(plugin Plugin, version string) PluginVersion {
	index := slices.IndexFunc(plugin.Versions, func(pluginVersion PluginVersion) bool {
		return pluginVersion.Version == version
	})
	if index < 0 {
		return PluginVersion{}
	}
	return plugin.Versions[index]
}

// checkPublishedAt returns an error when publishedAt is empty, ahead of now, or not the one the last list has.
func checkPublishedAt(publishedAt, lastPublishedAt, now time.Time) error {
	switch {
	case publishedAt.IsZero():
		return errors.New("it has no published_at")
	case publishedAt.After(now):
		return fmt.Errorf("its published_at %s is in the future", publishedAt.UTC().Format(time.RFC3339))
	case !lastPublishedAt.IsZero() && !publishedAt.Equal(lastPublishedAt):
		return fmt.Errorf("its published_at is %s, and has to stay %s as in the last list",
			publishedAt.UTC().Format(time.RFC3339), lastPublishedAt.UTC().Format(time.RFC3339))
	}
	return nil
}

// checkSource returns what is wrong with source, which was lastSource in the last list, and accepts an empty first one.
func checkSource(source, lastSource Archive) error {
	var errs []error
	if lastSource.Checksum != "" && source.Checksum != lastSource.Checksum {
		errs = append(errs, fmt.Errorf("the source.checksum is %.12q, and has to stay %.12q as in the last list",
			source.Checksum, lastSource.Checksum))
	}
	if source != (Archive{}) {
		errs = append(errs, checkArchive("source", source))
	}
	return errors.Join(errs...)
}

// checkSourcesNotReused returns an error for each version of plugin with the source of another one, a last one too.
func checkSourcesNotReused(plugin, lastPlugin Plugin) error {
	versionsByChecksum := map[string]string{}
	for _, lastVersion := range lastPlugin.Versions {
		versionsByChecksum[lastVersion.Source.Checksum] = lastVersion.Version
	}
	var errs []error
	for _, pluginVersion := range plugin.Versions {
		checksum := pluginVersion.Source.Checksum
		firstVersion := cmp.Or(versionsByChecksum[checksum], pluginVersion.Version)
		if checksum != "" && firstVersion != pluginVersion.Version {
			errs = append(errs, fmt.Errorf("the version %q has the source of the version %q",
				pluginVersion.Version, firstVersion))
		}
		versionsByChecksum[checksum] = firstVersion
	}
	return errors.Join(errs...)
}

// checkBuilds returns what is wrong with each of builds, which are for stores and were lastBuilds in the last list.
func checkBuilds(builds, lastBuilds []Build, stores []Store) error {
	var errs []error
	for i, build := range builds {
		buildErrs := []error{field{"checksum", build.Checksum}.checkChecksum(), checkArchive("archive", build.Archive)}
		isForSameStore := func(other Build) bool { return other.StoreChecksum == build.StoreChecksum }
		if !slices.ContainsFunc(stores, func(store Store) bool { return store.Checksum == build.StoreChecksum }) {
			buildErrs = append(buildErrs, errors.New("the list has no such store"))
		}
		if slices.ContainsFunc(builds[:i], isForSameStore) {
			buildErrs = append(buildErrs, errors.New("it is there twice"))
		}
		index := slices.IndexFunc(lastBuilds, isForSameStore)
		if index >= 0 && lastBuilds[index].Checksum != build.Checksum {
			buildErrs = append(buildErrs, fmt.Errorf("its checksum is %.12q, and has to stay %.12q as in the last list",
				build.Checksum, lastBuilds[index].Checksum))
		}
		errs = append(errs, labelErrors(fmt.Sprintf("the build for the store %.12q", build.StoreChecksum), buildErrs...))
	}
	return errors.Join(errs...)
}

// labeledBuild is the checksum of a build with a label that names its plugin, its version and its store.
type labeledBuild struct {
	label, checksum string
}

// labeledBuildsOf returns each build of plugins with its label.
func labeledBuildsOf(plugins []Plugin) []labeledBuild {
	var builds []labeledBuild
	for _, plugin := range plugins {
		for _, pluginVersion := range plugin.Versions {
			for _, build := range pluginVersion.Builds {
				builds = append(builds, labeledBuild{
					label: fmt.Sprintf("the plugin %q: the version %q: the build for the store %.12q",
						plugin.ID, pluginVersion.Version, build.StoreChecksum),
					checksum: build.Checksum,
				})
			}
		}
	}
	return builds
}

// checkChecksumsNotReused returns an error for each build of plugins with the checksum of another one, a last one too.
func checkChecksumsNotReused(plugins, lastPlugins []Plugin) error {
	labels := map[string]string{}
	for _, lastBuild := range labeledBuildsOf(lastPlugins) {
		labels[lastBuild.checksum] = lastBuild.label
	}
	var errs []error
	for _, build := range labeledBuildsOf(plugins) {
		label := cmp.Or(labels[build.checksum], build.label)
		if label != build.label {
			errs = append(errs, fmt.Errorf("%s: its checksum is the one of %s", build.label, label))
		}
		labels[build.checksum] = label
	}
	return errors.Join(errs...)
}

// checkArchive returns what keeps a program from downloading and checking archive, the field of the list called name.
func checkArchive(name string, archive Archive) error {
	errs := []error{
		field{name + ".url", archive.URL}.checkURL(), field{name + ".checksum", archive.Checksum}.checkChecksum(),
	}
	if archive.Size <= 0 {
		errs = append(errs, fmt.Errorf("the %s.size has to be above zero", name))
	}
	if archive.UnpackedSize <= 0 {
		errs = append(errs, fmt.Errorf("the %s.unpacked_size has to be above zero", name))
	}
	return errors.Join(errs...)
}

// checkLastPlugins returns an error for each of lastPlugins that is missing in plugins, or opens again by accident.
func (s Signer) checkLastPlugins(plugins, lastPlugins []Plugin) error {
	var errs []error
	for _, lastPlugin := range lastPlugins {
		plugin := pluginOf(plugins, lastPlugin.ID)
		switch {
		case plugin.ID == "":
			errs = append(errs, fmt.Errorf("the plugin %q is missing, and has to stay on the list with a closed_reason",
				lastPlugin.ID))
		case lastPlugin.ClosedReason != "" && plugin.ClosedReason == "" && !slices.Contains(s.ReopenedIDs, plugin.ID):
			errs = append(errs, fmt.Errorf("the plugin %q was closed, and only opens again with its id in ReopenedIDs: %s",
				plugin.ID, lastPlugin.ClosedReason))
		}
	}
	return errors.Join(errs...)
}

// checkReopenedIDs returns an error for each of the ReopenedIDs that is not closed in lastPlugins and open in plugins.
func (s Signer) checkReopenedIDs(plugins, lastPlugins []Plugin) error {
	var errs []error
	for _, id := range s.ReopenedIDs {
		if pluginOf(lastPlugins, id).ClosedReason == "" || pluginOf(plugins, id).ClosedReason != "" {
			errs = append(errs, fmt.Errorf("the id %q in ReopenedIDs has to be closed in the last list and open now", id))
		}
	}
	return errors.Join(errs...)
}

// labelErrors returns errs as one error with label in front of each line, or nil when each of errs is nil.
func labelErrors(label string, errs ...error) error {
	joinedErr := errors.Join(errs...)
	if joinedErr == nil {
		return nil
	}
	return errors.New(label + ": " + strings.ReplaceAll(joinedErr.Error(), "\n", "\n"+label+": "))
}
