// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"context"
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/gonsole"
)

// useProgramWithOptionalArgument gives the program a command that takes arg and optionalArg and prints what it got.
func useProgramWithOptionalArgument(ctx context.Context, name, arg, optionalArg string) {
	worldOf(ctx).commands = []gonsole.Command{{
		Name: name, Summary: "print the arguments", Args: []string{arg}, OptionalArgs: []string{optionalArg},
		Run: func(_ context.Context, call gonsole.Call) error {
			_, err := fmt.Fprintln(call.Stdout, name, strings.Join(call.Args, " "))
			return err
		},
	}}
}

// initializeArguments adds the steps of the arguments feature to the shared ones.
func initializeArguments(sc *godog.ScenarioContext) {
	initializeShared(sc)
	sc.Step(`^a program whose command "([^"]*)" takes the argument "([^"]*)" and the optional argument "([^"]*)"$`,
		useProgramWithOptionalArgument)
}
