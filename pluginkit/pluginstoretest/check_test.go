// SPDX-License-Identifier: Apache-2.0

package pluginstoretest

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

// unreadableStore is a store that cannot read its records.
type unreadableStore struct {
	pluginkit.PluginStore
}

// Records answers the store's failure.
func (unreadableStore) Records(context.Context) (map[string]pluginkit.PluginRecord, error) {
	return nil, errors.New("connection dropped")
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
