// SPDX-License-Identifier: Apache-2.0

package migrationstoretest_test

import (
	"fmt"
	"maps"
	"sync"
	"testing"

	"github.com/gopherium/framework/pluginkit"
	"github.com/gopherium/framework/pluginkit/migrationstoretest"
)

func TestMemoryKeepsTheMigrationStoreContract(t *testing.T) {
	migrationstoretest.Run(t, func(*testing.T) pluginkit.MigrationStore { return migrationstoretest.NewMemory(nil) })
}

func TestNewMemoryHoldsTheVersionsItIsGiven(t *testing.T) {
	versionsGiven := map[string]string{"events": "1:9f86d081", "feed": "3:2c26b46b"}

	got, err := migrationstoretest.NewMemory(versionsGiven).Versions(t.Context())

	if err != nil || !maps.Equal(got, versionsGiven) {
		t.Errorf("Versions() = %v, %v, want %v", got, err, versionsGiven)
	}
}

func TestNewMemoryKeepsItsOwnCopyOfTheVersionsItIsGiven(t *testing.T) {
	versionsGiven := map[string]string{"events": "1:9f86d081"}
	store := migrationstoretest.NewMemory(versionsGiven)

	versionsGiven["events"] = "2:fcde2b2e"
	got, _ := store.Versions(t.Context())

	if got["events"] != "1:9f86d081" {
		t.Errorf("Versions() after a change to the seeded map = %v, want events still at 1:9f86d081", got)
	}
}

func TestMemoryRecordsFromSeveralGoroutinesAtOnce(t *testing.T) {
	store := migrationstoretest.NewMemory(nil)
	var group sync.WaitGroup

	for index := range 8 {
		group.Go(func() {
			id := fmt.Sprintf("plugin-%d", index)
			if err := store.Record(t.Context(), id, "1:9f86d081"); err != nil {
				t.Errorf("Record(%q) = %v, want nil", id, err)
			}
			if _, err := store.Versions(t.Context()); err != nil {
				t.Errorf("Versions() = %v, want nil", err)
			}
		})
	}
	group.Wait()

	if got, _ := store.Versions(t.Context()); len(got) != 8 {
		t.Errorf("Versions() = %v, want the 8 recorded plugins", got)
	}
}
