// SPDX-License-Identifier: Apache-2.0

package migrationstoretest

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/gopherium/framework/pluginkit"
)

// failureRecorder is a [testing.TB] that keeps each failure it is told about and goes on.
type failureRecorder struct {
	testing.TB
	failures []string
}

// Helper marks nothing.
func (r *failureRecorder) Helper() {}

// Errorf keeps the failure.
func (r *failureRecorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

// Fatalf keeps the failure and returns, where a real test would stop.
func (r *failureRecorder) Fatalf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

// Context returns a context that never ends.
func (r *failureRecorder) Context() context.Context {
	return context.Background()
}

// unreadableStore is a store that cannot read its versions.
type unreadableStore struct {
	pluginkit.MigrationStore
}

// Versions answers the store's failure.
func (unreadableStore) Versions(context.Context) (map[string]string, error) {
	return nil, errors.New("connection dropped")
}

// storeIgnoringNewIDs is a store that records a version only for an id it already holds.
type storeIgnoringNewIDs struct{ *Memory }

// Record keeps version only when the store already holds the id.
func (s storeIgnoringNewIDs) Record(ctx context.Context, id, version string) error {
	if versions, _ := s.Versions(ctx); versions[id] == "" {
		return nil
	}
	return s.Memory.Record(ctx, id, version)
}

// storeKeepingGreatestVersion is a store that keeps, for each id, the version that sorts last as text.
type storeKeepingGreatestVersion struct{ *Memory }

// Record keeps version only when no version held for the id sorts after it.
func (s storeKeepingGreatestVersion) Record(ctx context.Context, id, version string) error {
	if versions, _ := s.Versions(ctx); versions[id] > version {
		return nil
	}
	return s.Memory.Record(ctx, id, version)
}

// storeUpdatingEveryVersion is a store whose record of an id it holds sets every version it holds.
type storeUpdatingEveryVersion struct{ *Memory }

// Record adds an id the store does not hold, and otherwise sets every version held to version.
func (s storeUpdatingEveryVersion) Record(ctx context.Context, id, version string) error {
	if _, isHeld := s.versions[id]; !isHeld {
		return s.Memory.Record(ctx, id, version)
	}
	for key := range s.versions {
		s.versions[key] = version
	}
	return nil
}

// storeKeepingLastPluginOnly is a store that forgets every other plugin at each record.
type storeKeepingLastPluginOnly struct{ *Memory }

// Record replaces every version held with the one of the plugin id.
func (s *storeKeepingLastPluginOnly) Record(_ context.Context, id, version string) error {
	s.Memory = NewMemory(map[string]string{id: version})
	return nil
}

// storeSharingItsMap is a store whose Versions answers the map it keeps, not a copy.
type storeSharingItsMap struct{ *Memory }

// Versions answers the map the store keeps.
func (s storeSharingItsMap) Versions(context.Context) (map[string]string, error) {
	return s.versions, nil
}

func TestEachContractCheckCatchesAStoreThatBreaksIt(t *testing.T) {
	checks := contractChecks()
	storesByCheck := map[string]pluginkit.MigrationStore{
		"an empty store answers no version":                             NewMemory(map[string]string{"feed": "3:2c26b46b"}),
		"recording a plugin it never saw keeps its version":             storeIgnoringNewIDs{NewMemory(nil)},
		"recording a plugin again keeps the last version":               storeKeepingGreatestVersion{NewMemory(nil)},
		"recording a plugin keeps every other version":                  &storeKeepingLastPluginOnly{NewMemory(nil)},
		"recording a plugin again keeps every other version":            storeUpdatingEveryVersion{NewMemory(nil)},
		"a change to the versions it answered changes nothing it keeps": storeSharingItsMap{NewMemory(nil)},
	}
	if len(storesByCheck) != len(checks) {
		t.Fatalf("%d broken stores for %d checks, want one for each check", len(storesByCheck), len(checks))
	}

	for name, store := range storesByCheck {
		t.Run(name, func(t *testing.T) {
			r := &failureRecorder{}

			checks[name](r, store)

			if len(r.failures) == 0 {
				t.Errorf("the check passed a store that breaks it")
			}
		})
	}
}

func TestFailOnWriteErrorReportsTheWriteTheStoreRejected(t *testing.T) {
	r := &failureRecorder{}

	failOnWriteError(r, errors.New("connection dropped"))

	if len(r.failures) != 1 || r.failures[0] != "the store rejected a write: connection dropped" {
		t.Errorf("failures = %q, want the rejected write", r.failures)
	}
}

func TestCheckVersionsReportsAStoreThatCannotRead(t *testing.T) {
	r := &failureRecorder{}

	checkVersions(r, unreadableStore{}, nil)

	if len(r.failures) != 1 || r.failures[0] != "the store could not read its versions: connection dropped" {
		t.Errorf("failures = %q, want the failed read", r.failures)
	}
}

func TestCheckVersionsReportsVersionsThatDiffer(t *testing.T) {
	r := &failureRecorder{}
	store := NewMemory(map[string]string{"events": "1:9f86d081"})

	checkVersions(r, store, map[string]string{"events": "2:fcde2b2e"})

	if len(r.failures) != 1 {
		t.Errorf("failures = %q, want one naming the versions that differ", r.failures)
	}
}
