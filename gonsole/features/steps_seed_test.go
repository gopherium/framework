// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/gonsole"
)

// seedWorld is the state of one seed scenario.
type seedWorld struct {
	mailRelaySetting string
	environment      map[string]string
	appliedSteps     []string
	hasSeedHookRun   bool
	exitCode         int
	standardOutput   strings.Builder
	errorOutput      strings.Builder
}

// seedWorldKey carries a scenario's seed state in its context.
type seedWorldKey struct{}

// seedWorldOf returns the seed state of the scenario ctx belongs to.
func seedWorldOf(ctx context.Context) *seedWorld {
	return ctx.Value(seedWorldKey{}).(*seedWorld)
}

// program returns the program of the scenario, with one schema step and a seed hook that note they ran.
func (w *seedWorld) program() gonsole.Program {
	return gonsole.Program{
		Name:             "myapp",
		Env:              gonsole.Env{Prefix: "MYAPP_", Getenv: func(key string) string { return w.environment[key] }},
		Database:         "DATABASE_URL",
		MailRelaySetting: w.mailRelaySetting,
		Migrations: []gonsole.Step{{Name: "accounts", Run: func(context.Context, string) error {
			w.appliedSteps = append(w.appliedSteps, "accounts")
			return nil
		}}},
		Seed: func(context.Context, gonsole.Call) error {
			w.hasSeedHookRun = true
			return nil
		},
	}
}

// useProgramWithMailRelaySetting makes the scenario's program name setting as its mail relay setting.
func useProgramWithMailRelaySetting(ctx context.Context, setting string) {
	seedWorldOf(ctx).mailRelaySetting = setting
}

// useProgramWithoutMailRelaySetting makes the scenario's program name no mail relay setting.
func useProgramWithoutMailRelaySetting(ctx context.Context) {
	seedWorldOf(ctx).mailRelaySetting = ""
}

// setEnvironmentVariable sets the variable key to value in the scenario's environment.
func setEnvironmentVariable(ctx context.Context, value, key string) {
	seedWorldOf(ctx).environment[key] = value
}

// runCommandLine runs the scenario's program over the words of line and keeps its exit code and output.
func runCommandLine(ctx context.Context, line string) {
	w := seedWorldOf(ctx)
	w.exitCode = w.program().Run(ctx, strings.Fields(line), strings.NewReader(""), &w.standardOutput, &w.errorOutput)
}

// checkExitCode checks that the command exited with code.
func checkExitCode(ctx context.Context, code int) error {
	if got := seedWorldOf(ctx).exitCode; got != code {
		return fmt.Errorf("exit code = %d, want %d", got, code)
	}
	return nil
}

// checkErrorOutputIs checks that the error output is exactly line and its newline.
func checkErrorOutputIs(ctx context.Context, line string) error {
	if got := seedWorldOf(ctx).errorOutput.String(); got != line+"\n" {
		return fmt.Errorf("error output = %q, want %q", got, line+"\n")
	}
	return nil
}

// checkErrorOutputHoldsLine checks that one line of the error output is line.
func checkErrorOutputHoldsLine(ctx context.Context, line string) error {
	got := seedWorldOf(ctx).errorOutput.String()
	if !slices.Contains(strings.Split(got, "\n"), line) {
		return fmt.Errorf("error output = %q, want a line %q", got, line)
	}
	return nil
}

// checkOutputIs checks that the output is exactly line and its newline.
func checkOutputIs(ctx context.Context, line string) error {
	if got := seedWorldOf(ctx).standardOutput.String(); got != line+"\n" {
		return fmt.Errorf("output = %q, want %q", got, line+"\n")
	}
	return nil
}

// checkOutputIsEmpty checks that the command wrote nothing to its output.
func checkOutputIsEmpty(ctx context.Context) error {
	if got := seedWorldOf(ctx).standardOutput.String(); got != "" {
		return fmt.Errorf("output = %q, want none", got)
	}
	return nil
}

// checkOutputHolds checks that the output holds text.
func checkOutputHolds(ctx context.Context, text string) error {
	if got := seedWorldOf(ctx).standardOutput.String(); !strings.Contains(got, text) {
		return fmt.Errorf("output = %q, want it to hold %q", got, text)
	}
	return nil
}

// checkNoSchemaStepRan checks that the command applied no schema step.
func checkNoSchemaStepRan(ctx context.Context) error {
	if steps := seedWorldOf(ctx).appliedSteps; len(steps) != 0 {
		return fmt.Errorf("applied the schema steps %q, want none", steps)
	}
	return nil
}

// checkSchemaStepRan checks that the command applied the schema step name.
func checkSchemaStepRan(ctx context.Context, name string) error {
	if steps := seedWorldOf(ctx).appliedSteps; !slices.Contains(steps, name) {
		return fmt.Errorf("applied the schema steps %q, want %q among them", steps, name)
	}
	return nil
}

// checkSeedHookRan checks that the command ran the program's seed hook.
func checkSeedHookRan(ctx context.Context) error {
	if !seedWorldOf(ctx).hasSeedHookRun {
		return errors.New("the seed hook did not run")
	}
	return nil
}

// checkSeedHookDidNotRun checks that the command left the program's seed hook alone.
func checkSeedHookDidNotRun(ctx context.Context) error {
	if seedWorldOf(ctx).hasSeedHookRun {
		return errors.New("the seed hook ran")
	}
	return nil
}

// initializeSeed adds the steps of the seed feature, each scenario with its own world and a database address set.
func initializeSeed(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w := &seedWorld{environment: map[string]string{"MYAPP_DATABASE_URL": "postgres://localhost/myapp"}}
		return context.WithValue(ctx, seedWorldKey{}, w), nil
	})
	sc.Step(`^a program whose mail relay setting is "([^"]*)"$`, useProgramWithMailRelaySetting)
	sc.Step(`^a program with no mail relay setting$`, useProgramWithoutMailRelaySetting)
	sc.Step(`^the environment holds "([^"]*)" in "([^"]*)"$`, setEnvironmentVariable)
	sc.Step(`^the operator runs "([^"]*)"$`, runCommandLine)
	sc.Step(`^the command exits with code (\d+)$`, checkExitCode)
	sc.Step(`^the error output is "([^"]*)"$`, checkErrorOutputIs)
	sc.Step(`^the error output holds the line "([^"]*)"$`, checkErrorOutputHoldsLine)
	sc.Step(`^the output is "([^"]*)"$`, checkOutputIs)
	sc.Step(`^the output is empty$`, checkOutputIsEmpty)
	sc.Step(`^the output holds "([^"]*)"$`, checkOutputHolds)
	sc.Step(`^no schema step ran$`, checkNoSchemaStepRan)
	sc.Step(`^the schema step "([^"]*)" ran$`, checkSchemaStepRan)
	sc.Step(`^the seed hook ran$`, checkSeedHookRan)
	sc.Step(`^the seed hook did not run$`, checkSeedHookDidNotRun)
}
