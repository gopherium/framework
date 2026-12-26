// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"os"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

const (
	// wipTag marks a scenario the run leaves out unless DBKIT_BDD_WIP is set.
	wipTag = "@wip"
	// postgresOnlyTag marks a scenario the SQLite run leaves out.
	postgresOnlyTag = "@postgres-only"
)

// runFeature runs the scenarios of the feature at path, leaving out those of skippedTags and the wip ones.
func runFeature(t *testing.T, path string, initialize func(*godog.ScenarioContext), skippedTags ...string) {
	t.Helper()
	if os.Getenv("DBKIT_BDD_WIP") == "" {
		skippedTags = append(skippedTags, wipTag)
	}
	filters := make([]string, 0, len(skippedTags))
	for _, tag := range skippedTags {
		filters = append(filters, "~"+tag)
	}
	suite := godog.TestSuite{
		ScenarioInitializer: initialize,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{path},
			Tags:     strings.Join(filters, " && "),
			Strict:   true,
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Error("the feature did not pass")
	}
}

func TestRolledBackTransactionsOnSQLite(t *testing.T) {
	runFeature(t, "rolled-back-transactions.feature", initializeRolledBackTransactions(t))
}

func TestVersionStatementsOnPostgreSQL(t *testing.T) {
	runFeature(t, "version-statements.feature", initializeVersionStatements(t, postgresEngine{}))
}

func TestVersionStatementsOnSQLite(t *testing.T) {
	runFeature(t, "version-statements.feature", initializeVersionStatements(t, sqliteEngine{}), postgresOnlyTag)
}
