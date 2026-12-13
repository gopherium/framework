// SPDX-License-Identifier: Apache-2.0

// Package migrationstoretest checks that a [pluginkit.MigrationStore] keeps the contract a host relies on.
package migrationstoretest

import (
	"context"
	"maps"
	"sync"
	"testing"

	"github.com/gopherium/framework/pluginkit"
)

// Run runs every case of the contract, each on a new empty store from newStore.
func Run(t *testing.T, newStore func(t *testing.T) pluginkit.MigrationStore) {
	t.Helper()
	for name, check := range contractChecks() {
		t.Run(name, func(t *testing.T) {
			check(t, newStore(t))
		})
	}
}

// contractChecks returns the checks of the contract, by name.
func contractChecks() map[string]func(t testing.TB, store pluginkit.MigrationStore) {
	return map[string]func(t testing.TB, store pluginkit.MigrationStore){
		"an empty store answers no version": func(t testing.TB, store pluginkit.MigrationStore) {
			checkVersions(t, store, nil)
		},
		"recording a plugin it never saw keeps its version": func(t testing.TB, store pluginkit.MigrationStore) {
			failOnWriteError(t, store.Record(t.Context(), "events", "1:9f86d081"))
			checkVersions(t, store, map[string]string{"events": "1:9f86d081"})
		},
		"recording a plugin again keeps the last version": func(t testing.TB, store pluginkit.MigrationStore) {
			failOnWriteError(t, store.Record(t.Context(), "events", "9:2c26b46b"))
			failOnWriteError(t, store.Record(t.Context(), "events", "10:fcde2b2e"))
			checkVersions(t, store, map[string]string{"events": "10:fcde2b2e"})
		},
		"recording a plugin keeps every other version": func(t testing.TB, store pluginkit.MigrationStore) {
			failOnWriteError(t, store.Record(t.Context(), "feed", "3:2c26b46b"))
			failOnWriteError(t, store.Record(t.Context(), "events", "1:9f86d081"))
			checkVersions(t, store, map[string]string{"events": "1:9f86d081", "feed": "3:2c26b46b"})
		},
		"recording a plugin again keeps every other version": func(t testing.TB, store pluginkit.MigrationStore) {
			failOnWriteError(t, store.Record(t.Context(), "events", "1:9f86d081"))
			failOnWriteError(t, store.Record(t.Context(), "feed", "3:2c26b46b"))
			failOnWriteError(t, store.Record(t.Context(), "events", "2:fcde2b2e"))
			checkVersions(t, store, map[string]string{"events": "2:fcde2b2e", "feed": "3:2c26b46b"})
		},
		"a change to the versions it answered changes nothing it keeps": func(t testing.TB, store pluginkit.MigrationStore) {
			failOnWriteError(t, store.Record(t.Context(), "events", "1:9f86d081"))
			delete(versionsOf(t, store), "events")
			checkVersions(t, store, map[string]string{"events": "1:9f86d081"})
		},
	}
}

// failOnWriteError stops t when the store rejected a write.
func failOnWriteError(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("the store rejected a write: %v", err)
	}
}

// versionsOf returns every version store answers, stopping t when it cannot read them.
func versionsOf(t testing.TB, store pluginkit.MigrationStore) map[string]string {
	t.Helper()
	versions, err := store.Versions(t.Context())
	if err != nil {
		t.Fatalf("the store could not read its versions: %v", err)
	}
	return versions
}

// checkVersions checks that store answers exactly versions.
func checkVersions(t testing.TB, store pluginkit.MigrationStore, versions map[string]string) {
	t.Helper()
	if got := versionsOf(t, store); !maps.Equal(got, versions) {
		t.Errorf("versions = %v, want %v", got, versions)
	}
}

// Memory is a [pluginkit.MigrationStore] kept in memory, safe for concurrent use.
type Memory struct {
	mu       sync.Mutex
	versions map[string]string
}

// NewMemory returns a store in memory holding a copy of versions, keyed by plugin id.
func NewMemory(versions map[string]string) *Memory {
	versionsByID := make(map[string]string, len(versions))
	maps.Copy(versionsByID, versions)
	return &Memory{versions: versionsByID}
}

// Versions returns a copy of every version held, keyed by plugin id.
func (m *Memory) Versions(context.Context) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.versions), nil
}

// Record keeps version as the one the plugin id has now applied.
func (m *Memory) Record(_ context.Context, id, version string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.versions[id] = version
	return nil
}
