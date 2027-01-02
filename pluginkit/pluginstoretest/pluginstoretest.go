// SPDX-License-Identifier: Apache-2.0

// Package pluginstoretest checks that a [pluginkit.PluginStore] keeps the contract a boot relies on.
package pluginstoretest

import (
	"context"
	"maps"
	"sync"
	"testing"

	"github.com/gopherium/framework/pluginkit"
)

// Run runs every case of the contract, each on a new empty store from newStore.
func Run(t *testing.T, newStore func(t *testing.T) pluginkit.PluginStore) {
	t.Helper()
	for name, check := range contractChecks() {
		t.Run(name, func(t *testing.T) {
			check(t, newStore(t))
		})
	}
}

// contractCheck checks one promise of the contract on a new empty store.
type contractCheck func(t testing.TB, store pluginkit.PluginStore)

// contractChecks returns the checks of the contract, by name.
func contractChecks() map[string]contractCheck {
	checks := map[string]contractCheck{
		"an empty store holds no record": func(t testing.TB, store pluginkit.PluginStore) {
			checkRecords(t, store)
		},
		"one read answers every plugin by its id": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			failOnWriteError(t, store.Pause(t.Context(), "feed", pluginkit.StepStart, "no route table"))
			checkRecords(t, store, activeRecord("events"), pausedRecord(pluginkit.Failure{
				ID: "feed", Step: pluginkit.StepStart, Reason: "no route table",
			}))
		},
	}
	maps.Copy(checks, activationChecks())
	maps.Copy(checks, pauseChecks())
	return checks
}

// activationChecks returns the checks of Activate and Deactivate, by name.
func activationChecks() map[string]contractCheck {
	return map[string]contractCheck{
		"activating a plugin it never saw records it active": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			checkRecords(t, store, activeRecord("events"))
		},
		"activating an active plugin keeps it active": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			checkRecords(t, store, activeRecord("events"))
		},
		"activating an inactive plugin records it active": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Deactivate(t.Context(), "events"))
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			checkRecords(t, store, activeRecord("events"))
		},
		"activating a paused plugin clears its step and its error": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			checkRecords(t, store, activeRecord("events"))
		},
		"activating a plugin keeps every other record": func(t testing.TB, store pluginkit.PluginStore) {
			otherRecords := recordOtherPlugins(t, store)
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			checkRecords(t, store, append(otherRecords, activeRecord("events"))...)
		},
		"deactivating a plugin it never saw records it inactive": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Deactivate(t.Context(), "events"))
			checkRecords(t, store, inactiveRecord("events"))
		},
		"deactivating an active plugin records it inactive": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			failOnWriteError(t, store.Deactivate(t.Context(), "events"))
			checkRecords(t, store, inactiveRecord("events"))
		},
		"deactivating an inactive plugin keeps it inactive": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Deactivate(t.Context(), "events"))
			failOnWriteError(t, store.Deactivate(t.Context(), "events"))
			checkRecords(t, store, inactiveRecord("events"))
		},
		"deactivating a paused plugin clears its step and its error": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			failOnWriteError(t, store.Deactivate(t.Context(), "events"))
			checkRecords(t, store, inactiveRecord("events"))
		},
		"deactivating a plugin keeps every other record": func(t testing.TB, store pluginkit.PluginStore) {
			otherRecords := recordOtherPlugins(t, store)
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			failOnWriteError(t, store.Deactivate(t.Context(), "events"))
			checkRecords(t, store, append(otherRecords, inactiveRecord("events"))...)
		},
	}
}

// pauseChecks returns the checks of Pause, by name.
func pauseChecks() map[string]contractCheck {
	return map[string]contractCheck{
		"pausing a plugin it never saw records its step and its error": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			checkRecords(t, store, pausedRecord(pluginkit.Failure{
				ID: "events", Step: pluginkit.StepRegister, Reason: "a setting is missing",
			}))
		},
		"pausing an active plugin keeps its failure": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			checkRecords(t, store, pausedRecord(pluginkit.Failure{
				ID: "events", Step: pluginkit.StepRegister, Reason: "a setting is missing",
			}))
		},
		"pausing an inactive plugin records its step and its error": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Deactivate(t.Context(), "events"))
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			checkRecords(t, store, pausedRecord(pluginkit.Failure{
				ID: "events", Step: pluginkit.StepRegister, Reason: "a setting is missing",
			}))
		},
		"pausing a paused plugin keeps the newer step and the newer error": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepStart, "no route table"))
			checkRecords(t, store, pausedRecord(pluginkit.Failure{
				ID: "events", Step: pluginkit.StepStart, Reason: "no route table",
			}))
		},
		"pausing a paused plugin with the same failure keeps it": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			checkRecords(t, store, pausedRecord(pluginkit.Failure{
				ID: "events", Step: pluginkit.StepRegister, Reason: "a setting is missing",
			}))
		},
		"pausing a plugin keeps every other record": func(t testing.TB, store pluginkit.PluginStore) {
			otherRecords := recordOtherPlugins(t, store)
			failOnWriteError(t, store.Activate(t.Context(), "events"))
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.StepRegister, "a setting is missing"))
			checkRecords(t, store, append(otherRecords, pausedRecord(pluginkit.Failure{
				ID: "events", Step: pluginkit.StepRegister, Reason: "a setting is missing",
			}))...)
		},
		"a step word the store never saw is kept as written": func(t testing.TB, store pluginkit.PluginStore) {
			failOnWriteError(t, store.Pause(t.Context(), "events", pluginkit.Step("crash"), "the site stopped answering"))
			checkRecords(t, store, pausedRecord(pluginkit.Failure{
				ID: "events", Step: "crash", Reason: "the site stopped answering",
			}))
		},
	}
}

// activeRecord returns the record of an active plugin id.
func activeRecord(id string) pluginkit.PluginRecord {
	return pluginkit.PluginRecord{ID: id, State: pluginkit.PluginActive}
}

// inactiveRecord returns the record of an inactive plugin id.
func inactiveRecord(id string) pluginkit.PluginRecord {
	return pluginkit.PluginRecord{ID: id, State: pluginkit.PluginInactive}
}

// pausedRecord returns the record of the plugin the failure names, paused at its step with its reason as the error.
func pausedRecord(failure pluginkit.Failure) pluginkit.PluginRecord {
	return pluginkit.PluginRecord{
		ID: failure.ID, State: pluginkit.PluginPaused, Step: failure.Step, LastError: failure.Reason,
	}
}

// recordsByID returns records keyed by plugin id.
func recordsByID(records []pluginkit.PluginRecord) map[string]pluginkit.PluginRecord {
	byID := make(map[string]pluginkit.PluginRecord, len(records))
	for _, record := range records {
		byID[record.ID] = record
	}
	return byID
}

// recordOtherPlugins records an active, a paused and an inactive plugin in store, and returns their records.
func recordOtherPlugins(t testing.TB, store pluginkit.PluginStore) []pluginkit.PluginRecord {
	t.Helper()
	failOnWriteError(t, store.Activate(t.Context(), "gallery"))
	failOnWriteError(t, store.Pause(t.Context(), "feed", pluginkit.StepStart, "no route table"))
	failOnWriteError(t, store.Deactivate(t.Context(), "news"))
	return []pluginkit.PluginRecord{
		activeRecord("gallery"),
		pausedRecord(pluginkit.Failure{ID: "feed", Step: pluginkit.StepStart, Reason: "no route table"}),
		inactiveRecord("news"),
	}
}

// failOnWriteError stops t when the store rejected a write.
func failOnWriteError(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("the store rejected a write: %v", err)
	}
}

// checkRecords checks that store holds exactly records.
func checkRecords(t testing.TB, store pluginkit.PluginStore, records ...pluginkit.PluginRecord) {
	t.Helper()
	got, err := store.Records(t.Context())
	if err != nil {
		t.Fatalf("the store could not read its records: %v", err)
		return
	}
	if want := recordsByID(records); !maps.Equal(got, want) {
		t.Errorf("records = %+v, want %+v", got, want)
	}
}

// Memory is a [pluginkit.PluginStore] kept in memory, safe for concurrent use.
type Memory struct {
	mu      sync.Mutex
	records map[string]pluginkit.PluginRecord
}

// NewMemory returns a store in memory holding records.
func NewMemory(records ...pluginkit.PluginRecord) *Memory {
	return &Memory{records: recordsByID(records)}
}

// Records returns a copy of every record held.
func (m *Memory) Records(context.Context) (map[string]pluginkit.PluginRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.records), nil
}

// Activate marks the plugin id active and clears its step and its error.
func (m *Memory) Activate(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.records[id] = activeRecord(id)
	return nil
}

// Deactivate marks the plugin id inactive and clears its step and its error.
func (m *Memory) Deactivate(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.records[id] = inactiveRecord(id)
	return nil
}

// Pause marks the plugin id paused at step with reason, keeping the step beside the error.
func (m *Memory) Pause(_ context.Context, id string, step pluginkit.Step, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.records[id] = pausedRecord(pluginkit.Failure{ID: id, Step: step, Reason: reason})
	return nil
}
