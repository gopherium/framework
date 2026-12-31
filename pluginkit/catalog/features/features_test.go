// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"testing"

	"github.com/cucumber/godog"
)

// runFeature runs one feature file as its own suite and rejects undefined steps.
func runFeature(t *testing.T, path string, bindSteps func(sc *godog.ScenarioContext)) {
	t.Helper()
	suite := godog.TestSuite{
		ScenarioInitializer: bindSteps,
		Options: &godog.Options{
			Format: "pretty", Output: t.Output(), Paths: []string{path}, Strict: true, TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Error("the feature did not pass")
	}
}

func TestList(t *testing.T) {
	t.Parallel()
	runFeature(t, "list.feature", func(sc *godog.ScenarioContext) { bindListSteps(sc, newRepositoryWorld(t)) })
}

func TestBuild(t *testing.T) {
	t.Parallel()
	runFeature(t, "build.feature", func(sc *godog.ScenarioContext) { bindBuildSteps(sc, &buildWorld{}) })
}

func TestRules(t *testing.T) {
	t.Parallel()
	runFeature(t, "rules.feature", func(sc *godog.ScenarioContext) { bindRulesSteps(sc, newRulesWorld()) })
}

func TestSign(t *testing.T) {
	t.Parallel()
	runFeature(t, "sign.feature", func(sc *godog.ScenarioContext) { bindSignSteps(sc, newSignWorld(t)) })
}

func TestSearch(t *testing.T) {
	t.Parallel()
	runFeature(t, "search.feature", func(sc *godog.ScenarioContext) { bindSearchSteps(sc, &searchWorld{}) })
}
