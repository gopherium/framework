// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"os"
	"testing"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit/link/internal/linktest"
)

// wipTag selects the scenarios no code makes pass yet.
const wipTag = "@wip"

func TestMain(m *testing.M) {
	os.Exit(linktest.Run(m.Run))
}

// runFeature runs one feature file as its own suite and rejects undefined steps.
func runFeature(t *testing.T, path string) {
	t.Helper()
	tags := "~" + wipTag
	if os.Getenv("LINK_BDD_WIP") != "" {
		tags = ""
	}
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := newWorld(t)
			bindStoreSteps(sc, w)
			bindCompileSteps(sc, w)
			bindLinkSteps(sc, w)
			bindSharedSteps(sc, w)
		},
		Options: &godog.Options{
			Format:   "pretty",
			Output:   t.Output(),
			Paths:    []string{path},
			Tags:     tags,
			Strict:   true,
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Error("the feature did not pass")
	}
}

func TestMachine(t *testing.T) {
	runFeature(t, "machine.feature")
}

func TestStore(t *testing.T) {
	t.Parallel()
	runFeature(t, "store.feature")
}

func TestCompile(t *testing.T) {
	t.Parallel()
	runFeature(t, "compile.feature")
}

func TestLink(t *testing.T) {
	t.Parallel()
	runFeature(t, "link.feature")
}
