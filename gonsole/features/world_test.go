// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/gonsole"
)

// world is the state of one scenario.
type world struct {
	commands         []gonsole.Command
	mailRelaySetting string
	environment      map[string]string
	appliedSteps     []string
	hasSeedHookRun   bool
	exitCode         int
	standardOutput   strings.Builder
	errorOutput      strings.Builder
}

// worldKey carries the state of a scenario in its context.
type worldKey struct{}

// worldOf returns the state of the scenario ctx belongs to.
func worldOf(ctx context.Context) *world {
	return ctx.Value(worldKey{}).(*world)
}

// program returns the program of the scenario, with one schema step and a seed hook that note they ran.
func (w *world) program() gonsole.Program {
	return gonsole.Program{
		Name:             "myapp",
		Env:              gonsole.Env{Prefix: "MYAPP_", Getenv: func(key string) string { return w.environment[key] }},
		Database:         "DATABASE_URL",
		MailRelaySetting: w.mailRelaySetting,
		Commands:         w.commands,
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

// runCommandLine runs the scenario's program over the words of line and keeps its exit code and output.
func runCommandLine(ctx context.Context, line string) {
	w := worldOf(ctx)
	w.exitCode = w.program().Run(ctx, strings.Fields(line), strings.NewReader(""), &w.standardOutput, &w.errorOutput)
}

// checkExitCode checks that the command exited with code.
func checkExitCode(ctx context.Context, code int) error {
	if got := worldOf(ctx).exitCode; got != code {
		return fmt.Errorf("exit code = %d, want %d", got, code)
	}
	return nil
}

// checkErrorOutputHoldsLine checks that one line of the error output is line.
func checkErrorOutputHoldsLine(ctx context.Context, line string) error {
	got := worldOf(ctx).errorOutput.String()
	if !slices.Contains(strings.Split(got, "\n"), line) {
		return fmt.Errorf("error output = %q, want a line %q", got, line)
	}
	return nil
}

// checkOutputIs checks that the output is exactly line and its newline.
func checkOutputIs(ctx context.Context, line string) error {
	if got := worldOf(ctx).standardOutput.String(); got != line+"\n" {
		return fmt.Errorf("output = %q, want %q", got, line+"\n")
	}
	return nil
}

// checkOutputIsEmpty checks that the command wrote nothing to its output.
func checkOutputIsEmpty(ctx context.Context) error {
	if got := worldOf(ctx).standardOutput.String(); got != "" {
		return fmt.Errorf("output = %q, want none", got)
	}
	return nil
}

// checkOutputHolds checks that the output holds text.
func checkOutputHolds(ctx context.Context, text string) error {
	if got := worldOf(ctx).standardOutput.String(); !strings.Contains(got, text) {
		return fmt.Errorf("output = %q, want it to hold %q", got, text)
	}
	return nil
}

// initializeShared adds the steps every feature uses, each scenario with its own world and a database address set.
func initializeShared(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w := &world{environment: map[string]string{"MYAPP_DATABASE_URL": "postgres://localhost/myapp"}}
		return context.WithValue(ctx, worldKey{}, w), nil
	})
	sc.Step(`^the operator runs "([^"]*)"$`, runCommandLine)
	sc.Step(`^the command exits with code (\d+)$`, checkExitCode)
	sc.Step(`^the error output holds the line "([^"]*)"$`, checkErrorOutputHoldsLine)
	sc.Step(`^the output is "([^"]*)"$`, checkOutputIs)
	sc.Step(`^the output is empty$`, checkOutputIsEmpty)
	sc.Step(`^the output holds "([^"]*)"$`, checkOutputHolds)
}
