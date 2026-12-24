// SPDX-License-Identifier: Apache-2.0

package sqlite

import (
	"testing"

	"github.com/pressly/goose/v3/database"
)

func TestMustPanicsOnTheErrorOfAStoreWithNoTable(t *testing.T) {
	t.Parallel()

	defer func() {
		if r := recover(); r == nil {
			t.Error("must() returned, want a panic with the error of a store with no table")
		}
	}()

	must(database.NewStore(database.DialectSQLite3, ""))
}

func TestMustReturnsTheValueWithNoError(t *testing.T) {
	t.Parallel()

	if got := must(2, nil); got != 2 {
		t.Errorf("must() = %d, want 2", got)
	}
}
