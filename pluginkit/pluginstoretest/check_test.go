// SPDX-License-Identifier: Apache-2.0

package pluginstoretest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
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

// unreadableStore is a store that cannot read its records.
type unreadableStore struct {
	pluginkit.PluginStore
}

// Records answers the store's failure.
func (unreadableStore) Records(context.Context) (map[string]pluginkit.PluginRecord, error) {
	return nil, errors.New("connection dropped")
}

// faultyStore is a store in memory whose fault changes the records after each write.
type faultyStore struct {
	*Memory
	fault func(before, after map[string]pluginkit.PluginRecord)
}

// Activate activates id, then applies the fault.
func (s faultyStore) Activate(ctx context.Context, id string) error {
	return s.writeWithFault(func() error { return s.Memory.Activate(ctx, id) })
}

// Deactivate deactivates id, then applies the fault.
func (s faultyStore) Deactivate(ctx context.Context, id string) error {
	return s.writeWithFault(func() error { return s.Memory.Deactivate(ctx, id) })
}

// Pause pauses id at step with reason, then applies the fault.
func (s faultyStore) Pause(ctx context.Context, id string, step pluginkit.Step, reason string) error {
	return s.writeWithFault(func() error { return s.Memory.Pause(ctx, id, step, reason) })
}

// writeWithFault runs write, then applies the fault to the records it left.
func (s faultyStore) writeWithFault(write func() error) error {
	before := maps.Clone(s.records)
	err := write()
	s.fault(before, s.records)
	return err
}

// dropNewRecords removes each record the store did not hold before the write.
func dropNewRecords(before, after map[string]pluginkit.PluginRecord) {
	maps.DeleteFunc(after, func(id string, _ pluginkit.PluginRecord) bool {
		_, ok := before[id]
		return !ok
	})
}

// dropUnchangedRecords removes each record the write left as it was.
func dropUnchangedRecords(before, after map[string]pluginkit.PluginRecord) {
	maps.DeleteFunc(after, func(id string, record pluginkit.PluginRecord) bool { return before[id] == record })
}

// restoreOldRecords gives each record the store held before the write its old content back.
func restoreOldRecords(before, after map[string]pluginkit.PluginRecord) {
	maps.Copy(after, before)
}

// restoreOldFailures gives each record the store held before the write its old step and error back.
func restoreOldFailures(before, after map[string]pluginkit.PluginRecord) {
	for id, oldRecord := range before {
		record := after[id]
		record.Step, record.LastError = oldRecord.Step, oldRecord.LastError
		after[id] = record
	}
}

// clearUnknownSteps removes the step of each record whose step no boot names.
func clearUnknownSteps(_, after map[string]pluginkit.PluginRecord) {
	bootSteps := []pluginkit.Step{pluginkit.StepRegister, pluginkit.StepMigrate, pluginkit.StepRecord, pluginkit.StepStart}
	for id, record := range after {
		if !slices.Contains(bootSteps, record.Step) {
			record.Step = ""
			after[id] = record
		}
	}
}

// updateEveryRecord gives every record the state, step and error the write gave to one the store held before.
func updateEveryRecord(before, after map[string]pluginkit.PluginRecord) {
	for id, oldRecord := range before {
		updatedRecord := after[id]
		if updatedRecord == oldRecord {
			continue
		}
		for otherID := range after {
			updatedRecord.ID = otherID
			after[otherID] = updatedRecord
		}
		return
	}
}

func TestEachContractCheckCatchesAStoreThatBreaksIt(t *testing.T) {
	checks := contractChecks()
	storesByCheck := map[string]pluginkit.PluginStore{
		"an empty store holds no record":                                   NewMemory(activeRecord("feed")),
		"one read answers every plugin by its id":                          faultyStore{NewMemory(), dropUnchangedRecords},
		"activating a plugin it never saw records it active":               faultyStore{NewMemory(), dropNewRecords},
		"activating an active plugin keeps it active":                      faultyStore{NewMemory(), dropUnchangedRecords},
		"activating an inactive plugin records it active":                  faultyStore{NewMemory(), restoreOldRecords},
		"activating a paused plugin clears its step and its error":         faultyStore{NewMemory(), restoreOldFailures},
		"activating a plugin keeps every other record":                     faultyStore{NewMemory(), updateEveryRecord},
		"deactivating a plugin it never saw records it inactive":           faultyStore{NewMemory(), dropNewRecords},
		"deactivating an active plugin records it inactive":                faultyStore{NewMemory(), restoreOldRecords},
		"deactivating an inactive plugin keeps it inactive":                faultyStore{NewMemory(), dropUnchangedRecords},
		"deactivating a paused plugin clears its step and its error":       faultyStore{NewMemory(), restoreOldFailures},
		"deactivating a plugin keeps every other record":                   faultyStore{NewMemory(), updateEveryRecord},
		"pausing a plugin it never saw records its step and its error":     faultyStore{NewMemory(), dropNewRecords},
		"pausing an active plugin keeps its failure":                       faultyStore{NewMemory(), restoreOldFailures},
		"pausing an inactive plugin records its step and its error":        faultyStore{NewMemory(), restoreOldRecords},
		"pausing a paused plugin keeps the newer step and the newer error": faultyStore{NewMemory(), restoreOldFailures},
		"pausing a paused plugin with the same failure keeps it":           faultyStore{NewMemory(), dropUnchangedRecords},
		"pausing a plugin keeps every other record":                        faultyStore{NewMemory(), updateEveryRecord},
		"a step word the store never saw is kept as written":               faultyStore{NewMemory(), clearUnknownSteps},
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

func TestCheckRecordsReportsAStoreThatCannotRead(t *testing.T) {
	r := &failureRecorder{}

	checkRecords(r, unreadableStore{})

	if len(r.failures) != 1 || r.failures[0] != "the store could not read its records: connection dropped" {
		t.Errorf("failures = %q, want the failed read", r.failures)
	}
}

func TestCheckRecordsReportsRecordsThatDiffer(t *testing.T) {
	r := &failureRecorder{}
	store := NewMemory(pluginkit.PluginRecord{ID: "events", State: pluginkit.PluginActive})

	checkRecords(r, store, pluginkit.PluginRecord{ID: "events", State: pluginkit.PluginPaused})

	if len(r.failures) != 1 {
		t.Errorf("failures = %q, want one naming the records that differ", r.failures)
	}
}
