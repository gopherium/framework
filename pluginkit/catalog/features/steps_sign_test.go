// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/catalog"
	"github.com/gopherium/framework/pluginkit/catalog/catalogtest"
)

// signWorld is the last and the next list of one scenario, and the file the signer made of the next one.
type signWorld struct {
	t      *testing.T
	now    time.Time
	signer catalog.Signer
	// lastFile is the last list as it arrived, and nextList what the repository signs now.
	lastFile []byte
	nextList catalog.List
	nextFile []byte
	err      error
}

// newSignWorld returns the world of one scenario, whose web server is gone after t.
func newSignWorld(t *testing.T) *signWorld {
	return &signWorld{t: t, signer: catalog.Signer{
		ListKeys: []ed25519.PublicKey{listKey.Public().(ed25519.PublicKey)}, MaxListSize: 1 << 20,
	}}
}

// setDateAndValidity makes it date, and lets a list be valid for days.
func (w *signWorld) setDateAndValidity(date string, days int) (err error) {
	w.signer.MaxValidity = time.Duration(days) * 24 * time.Hour
	w.now, err = time.Parse(time.DateOnly, date)
	return err
}

// hexChecksum returns the SHA-256 of text in hex.
func hexChecksum(text string) string {
	checksum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(checksum[:])
}

// newSignableVersion returns version of the plugin id with its source and a build for the store of storeChecksum.
func newSignableVersion(id, version, storeChecksum string) catalog.PluginVersion {
	return catalog.PluginVersion{
		Version: version, PublishedAt: time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC),
		Source: newSignableArchive("source-" + id + version),
		Builds: []catalog.Build{{
			StoreChecksum: storeChecksum, Checksum: hexChecksum(id + version), Archive: newSignableArchive(id + version),
		}},
	}
}

// newSignableArchive returns the archive of the file called name.
func newSignableArchive(name string) catalog.Archive {
	return catalog.Archive{
		URL: "https://example.com/" + name + ".tar.gz", Size: 1, UnpackedSize: 2, Checksum: hexChecksum(name + ".tar.gz"),
	}
}

// newSignableList returns the list of serial with the open plugin openID and the closed plugin closedID.
func newSignableList(serial int64, openID, closedID string) catalog.List {
	store := catalog.Store{
		Version: "0.22.0", Platform: "linux/amd64", Checksum: hexChecksum("store"), Archive: newSignableArchive("store"),
	}
	return catalog.List{
		Serial: serial, Expires: time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC), Stores: []catalog.Store{store},
		Plugins: []catalog.Plugin{
			{ID: openID, Versions: []catalog.PluginVersion{newSignableVersion(openID, "0.0.1", store.Checksum)}},
			{ID: closedID, ClosedReason: "it lets strangers read drafts",
				Versions: []catalog.PluginVersion{newSignableVersion(closedID, "0.3.0", store.Checksum)}},
		},
	}
}

// addLastList signs the last list of serial and makes the next one with the same plugins.
func (w *signWorld) addLastList(serial int64, openID, closedID string) {
	w.lastFile = catalogtest.SignList(w.t, newSignableList(serial, openID, closedID), listKey)
	w.nextList = newSignableList(serial+10, openID, closedID)
}

// checkLastStore checks that the last list has the store of version.
func (w *signWorld) checkLastStore(version string) error {
	lastList, err := catalog.ReadList(w.lastFile, w.signer.ListKeys)
	if err != nil {
		return err
	}
	_, err = lastList.Store(version, "linux/amd64")
	return err
}

// nextPlugin returns the plugin id of the next list, to change it.
func (w *signWorld) nextPlugin(id string) (*catalog.Plugin, error) {
	index := slices.IndexFunc(w.nextList.Plugins, func(plugin catalog.Plugin) bool { return plugin.ID == id })
	if index < 0 {
		return nil, fmt.Errorf("the next list has no plugin %q", id)
	}
	return &w.nextList.Plugins[index], nil
}

// addVersion adds version of the plugin id to the next list, as the newest one.
func (w *signWorld) addVersion(version, id string) error {
	plugin, err := w.nextPlugin(id)
	if err != nil {
		return err
	}
	newestVersion := newSignableVersion(id, version, w.nextList.Stores[0].Checksum)
	plugin.Versions = slices.Insert(plugin.Versions, 0, newestVersion)
	return nil
}

// setClosedReason closes the plugin id in the next list for reason, or opens it for none.
func (w *signWorld) setClosedReason(id, reason string) error {
	plugin, err := w.nextPlugin(id)
	if err != nil {
		return err
	}
	plugin.ClosedReason = reason
	return nil
}

// changeBuild gives the first build of the plugin id another checksum in the next list.
func (w *signWorld) changeBuild(id string) error {
	plugin, err := w.nextPlugin(id)
	if err != nil {
		return err
	}
	plugin.Versions[0].Builds[0].Checksum = hexChecksum("another build")
	return nil
}

// changeSource gives the first version of the plugin id another source checksum in the next list.
func (w *signWorld) changeSource(id string) error {
	plugin, err := w.nextPlugin(id)
	if err != nil {
		return err
	}
	plugin.Versions[0].Source.Checksum = hexChecksum("another source")
	return nil
}

// setDID gives the plugin id the DID did in the next list.
func (w *signWorld) setDID(id, did string) error {
	plugin, err := w.nextPlugin(id)
	if err != nil {
		return err
	}
	plugin.DID = did
	return nil
}

// setLastDID gives the plugin id the DID did in the last list, and signs that list again.
func (w *signWorld) setLastDID(id, did string) error {
	lastList, err := catalog.ReadList(w.lastFile, w.signer.ListKeys)
	if err != nil {
		return err
	}
	for i := range lastList.Plugins {
		if lastList.Plugins[i].ID == id {
			lastList.Plugins[i].DID = did
		}
	}
	w.lastFile = catalogtest.SignList(w.t, *lastList, listKey)
	return nil
}

// nextVersion returns version of the plugin id in the next list, to change it.
func (w *signWorld) nextVersion(version, id string) (*catalog.PluginVersion, error) {
	plugin, err := w.nextPlugin(id)
	if err != nil {
		return nil, err
	}
	for i := range plugin.Versions {
		if plugin.Versions[i].Version == version {
			return &plugin.Versions[i], nil
		}
	}
	return nil, fmt.Errorf("the next list has no version %s of %q", version, id)
}

// renameVersion calls version of the plugin id newVersion in the next list, with the builds it has.
func (w *signWorld) renameVersion(version, id, newVersion string) error {
	pluginVersion, err := w.nextVersion(version, id)
	if err != nil {
		return err
	}
	pluginVersion.Version = newVersion
	return nil
}

// reuseSource gives version of the plugin id the source of otherVersion in the next list.
func (w *signWorld) reuseSource(version, id, otherVersion string) error {
	pluginVersion, err := w.nextVersion(version, id)
	if err != nil {
		return err
	}
	otherPluginVersion, err := w.nextVersion(otherVersion, id)
	if err != nil {
		return err
	}
	pluginVersion.Source = otherPluginVersion.Source
	return nil
}

// removePlugin takes the plugin id off the next list.
func (w *signWorld) removePlugin(id string) {
	w.nextList.Plugins = slices.DeleteFunc(w.nextList.Plugins, func(plugin catalog.Plugin) bool { return plugin.ID == id })
}

// setSerialAndExpiry gives the next list serial and makes it valid until date.
func (w *signWorld) setSerialAndExpiry(serial int64, date string) (err error) {
	w.nextList.Serial = serial
	w.nextList.Expires, err = time.Parse(time.DateOnly, date)
	return err
}

// signNextList signs the next list with key.
func (w *signWorld) signNextList(key ed25519.PrivateKey) {
	w.nextFile, w.err = w.signer.SignList(w.nextList, w.lastFile, w.now, key)
}

// fetchNextList returns the next list as a program gets it from a web server that last gave it the list lastSerial.
func (w *signWorld) fetchNextList(ctx context.Context, lastSerial int64) (*catalog.List, error) {
	if w.err != nil {
		return nil, w.err
	}
	timestampFile, err := w.signer.SignTimestamp(w.nextFile, w.now.AddDate(0, 0, 7), timestampKey)
	if err != nil {
		return nil, err
	}
	server := httptest.NewServer(http.FileServerFS(fstest.MapFS{
		catalog.TimestampPath:               {Data: timestampFile},
		catalog.ListPath(w.nextList.Serial): {Data: w.nextFile},
	}))
	defer server.Close()
	address, err := url.Parse(server.URL)
	if err != nil {
		return nil, err
	}
	repository := catalog.Repository{
		Address: address, Client: server.Client(), MaxListSize: w.signer.MaxListSize, ListKeys: w.signer.ListKeys,
		TimestampKeys: []ed25519.PublicKey{timestampKey.Public().(ed25519.PublicKey)},
	}
	return repository.FetchList(ctx, lastSerial, w.now)
}

// checkNewestVersion checks that a program that last read the list lastSerial finds version of the plugin id.
func (w *signWorld) checkNewestVersion(ctx context.Context, lastSerial int64, version, id string) error {
	list, err := w.fetchNextList(ctx, lastSerial)
	if err != nil {
		return err
	}
	newestVersion, _, err := list.NewestBuild(id, list.Stores[0].Checksum)
	if err == nil && newestVersion != version {
		err = fmt.Errorf("the program finds the version %s", newestVersion)
	}
	return err
}

// checkClosed checks that a program that last read the list lastSerial is told why the plugin id was closed.
func (w *signWorld) checkClosed(ctx context.Context, lastSerial int64, id, reason string) error {
	list, err := w.fetchNextList(ctx, lastSerial)
	if err != nil {
		return err
	}
	_, _, err = list.NewestBuild(id, list.Stores[0].Checksum)
	if !errors.Is(err, catalog.ErrPluginClosed) {
		return fmt.Errorf("the program gets the error %w, want %w", err, catalog.ErrPluginClosed)
	}
	return checkErrorNames(err, `"`+id+`" "`+reason+`"`)
}

// checkDID checks that a program that last read the list lastSerial reads the DID did of the plugin id.
func (w *signWorld) checkDID(ctx context.Context, lastSerial int64, did, id string) error {
	list, err := w.fetchNextList(ctx, lastSerial)
	if err != nil {
		return err
	}
	plugin, err := list.Plugin(id)
	if err == nil && plugin.DID != did {
		err = fmt.Errorf("the program reads the DID %q", plugin.DID)
	}
	return err
}

// bindSignSteps binds the steps of sign.feature.
func bindSignSteps(sc *godog.ScenarioContext, w *signWorld) {
	sc.Step(`^it is (\S+), and a list can be valid for (\d+) days$`, w.setDateAndValidity)
	sc.Step(`^the last list has the serial (\d+), the open plugin "([^"]*)" and the closed plugin "([^"]*)"$`,
		w.addLastList)
	sc.Step(`^the next list adds the version (\S+) of "([^"]*)"$`, w.addVersion)
	sc.Step(`^the next list closes "([^"]*)" because "([^"]*)"$`, w.setClosedReason)
	sc.Step(`^the next list opens "([^"]*)"$`, func(id string) error { return w.setClosedReason(id, "") })
	sc.Step(`^the next list does not name "([^"]*)"$`, w.removePlugin)
	sc.Step(`^the next list has another checksum for the build of "([^"]*)"$`, w.changeBuild)
	sc.Step(`^the next list has another checksum for the source of "([^"]*)"$`, w.changeSource)
	sc.Step(`^the next list gives the version (\S+) of "([^"]*)" the source of the version (\S+)$`, w.reuseSource)
	sc.Step(`^the next list gives "([^"]*)" the DID "([^"]*)"$`, w.setDID)
	sc.Step(`^the last list gives "([^"]*)" the DID "([^"]*)"$`, w.setLastDID)
	sc.Step(`^the next list calls the version (\S+) of "([^"]*)" (\S+)$`, w.renameVersion)
	sc.Step(`^the last list has the store of the version (\S+)$`, w.checkLastStore)
	sc.Step(`^the next list gives the same store the version (\S+)$`, func(version string) {
		w.nextList.Stores[0].Version = version
	})
	sc.Step(`^the next list has the serial (\d+) and is valid until (\S+)$`, w.setSerialAndExpiry)
	sc.Step(`^the repository says that "([^"]*)" opens again$`, func(id string) { w.signer.ReopenedIDs = []string{id} })
	sc.Step(`^the last list did not arrive$`, func() { w.lastFile = nil })
	sc.Step(`^somebody else signed the last list$`, func() {
		w.lastFile = catalogtest.SignList(w.t, newSignableList(20, "events", "gallery"), otherKey)
	})
	sc.Step(`^the programs read a list of at most (\d+) bytes$`, func(size int64) { w.signer.MaxListSize = size })
	sc.Step(`^the next list is checked$`, func() { w.err = w.signer.CheckList(w.nextList, w.lastFile, w.now) })
	sc.Step(`^the next list is signed$`, func() { w.signNextList(listKey) })
	sc.Step(`^the next list is signed with the timestamp key$`, func() { w.signNextList(timestampKey) })
	sc.Step(`^a program that last read the list (\d+) finds the version (\S+) of "([^"]*)"$`, w.checkNewestVersion)
	sc.Step(`^a program that last read the list (\d+) reads the DID "([^"]*)" of "([^"]*)"$`, w.checkDID)
	sc.Step(`^a program that last read the list (\d+) is told that "([^"]*)" was closed because "([^"]*)"$`, w.checkClosed)
	sc.Step(`^it is not signed, because of (.*)$`, func(quotedTexts string) error {
		if w.nextFile != nil {
			return errors.New("it was signed")
		}
		return checkErrorNames(w.err, quotedTexts)
	})
}
