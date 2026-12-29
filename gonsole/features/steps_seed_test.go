// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/cucumber/godog"
)

// useProgramWithMailRelaySetting makes the scenario's program name setting as its mail relay setting.
func useProgramWithMailRelaySetting(ctx context.Context, setting string) {
	worldOf(ctx).mailRelaySetting = setting
}

// useProgramWithoutMailRelaySetting makes the scenario's program name no mail relay setting.
func useProgramWithoutMailRelaySetting(ctx context.Context) {
	worldOf(ctx).mailRelaySetting = ""
}

// setEnvironmentVariable sets the variable key to value in the scenario's environment.
func setEnvironmentVariable(ctx context.Context, value, key string) {
	worldOf(ctx).environment[key] = value
}

// checkErrorOutputIs checks that the error output is exactly line and its newline.
func checkErrorOutputIs(ctx context.Context, line string) error {
	if got := worldOf(ctx).errorOutput.String(); got != line+"\n" {
		return fmt.Errorf("error output = %q, want %q", got, line+"\n")
	}
	return nil
}

// checkNoSchemaStepRan checks that the command applied no schema step.
func checkNoSchemaStepRan(ctx context.Context) error {
	if steps := worldOf(ctx).appliedSteps; len(steps) != 0 {
		return fmt.Errorf("applied the schema steps %q, want none", steps)
	}
	return nil
}

// checkSchemaStepRan checks that the command applied the schema step name.
func checkSchemaStepRan(ctx context.Context, name string) error {
	if steps := worldOf(ctx).appliedSteps; !slices.Contains(steps, name) {
		return fmt.Errorf("applied the schema steps %q, want %q among them", steps, name)
	}
	return nil
}

// checkSeedHookRan checks that the command ran the program's seed hook.
func checkSeedHookRan(ctx context.Context) error {
	if !worldOf(ctx).hasSeedHookRun {
		return errors.New("the seed hook did not run")
	}
	return nil
}

// checkSeedHookDidNotRun checks that the command left the program's seed hook alone.
func checkSeedHookDidNotRun(ctx context.Context) error {
	if worldOf(ctx).hasSeedHookRun {
		return errors.New("the seed hook ran")
	}
	return nil
}

// initializeSeed adds the steps of the seed feature to the shared ones.
func initializeSeed(sc *godog.ScenarioContext) {
	initializeShared(sc)
	sc.Step(`^a program whose mail relay setting is "([^"]*)"$`, useProgramWithMailRelaySetting)
	sc.Step(`^a program with no mail relay setting$`, useProgramWithoutMailRelaySetting)
	sc.Step(`^the environment holds "([^"]*)" in "([^"]*)"$`, setEnvironmentVariable)
	sc.Step(`^the error output is "([^"]*)"$`, checkErrorOutputIs)
	sc.Step(`^no schema step ran$`, checkNoSchemaStepRan)
	sc.Step(`^the schema step "([^"]*)" ran$`, checkSchemaStepRan)
	sc.Step(`^the seed hook ran$`, checkSeedHookRan)
	sc.Step(`^the seed hook did not run$`, checkSeedHookDidNotRun)
}
