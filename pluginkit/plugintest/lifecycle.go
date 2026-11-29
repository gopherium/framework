// SPDX-License-Identifier: Apache-2.0

package plugintest

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/gopherium/framework/pluginkit"
	"github.com/gopherium/framework/pluginkit/internal/anyvalue"
)

const (
	// fixRegisterFailure is the fix of a Register that answered an error or panicked.
	fixRegisterFailure = "Return the plugin from Register with no error, and leave work that can fail to Start."
	// fixNoPlugin is the fix of a Register that answered no plugin.
	fixNoPlugin = "Return the plugin Register builds."
	// fixRegisterTime is the fix of a Register that did not return within the step budget.
	fixRegisterTime = "Keep Register to building the plugin, and open connections or read data in Start."
	// fixRoutesBeforeStart is the fix of a Routes or a PublicPaths that broke its promise before Start.
	fixRoutesBeforeStart = "Build the handler and the paths in Register, " +
		"so Routes and PublicPaths answer whether or not Start ran."
	// fixStopWithoutStart is the fix of a Stop that broke its promise on a plugin that never started.
	fixStopWithoutStart = "Let Stop release only what Start opened, and return nil when Start never ran."
	// fixStartStopAgain is the fix of a Start or a Stop that broke its promise in the Start, Stop, Start, Stop run.
	fixStartStopAgain = "Let Start open again what Stop released, " +
		"and let each call return by the time its context ends."
	// fixStopTwice is the fix of a second Stop that broke its promise after one Start.
	fixStopTwice = "Let a second Stop find nothing left to release and return nil."
)

// checks are the checks of the plugin contract in order, each run on a new plugin whose Register kept its promises.
var checks = []func(plugin pluginkit.Plugin, stepBudget time.Duration) []Finding{
	noFindingsPastRegister, routesBeforeStartFindings, publicPathsBeforeStartFindings, stopWithoutStartFindings,
	startStopAgainFindings, stopTwiceFindings,
}

// LifecycleFindings registers a new plugin from newDeps for each check and returns each promise it breaks, once.
func LifecycleFindings[D any, P pluginkit.Plugin](
	registration pluginkit.Registration[D, P], newDeps func() D, stepBudget time.Duration,
) []Finding {
	var findings []Finding
	for _, check := range checks {
		plugin, registerFinding := newPlugin(registration, newDeps(), stepBudget)
		if registerFinding != nil {
			return append(findings, *registerFinding)
		}
		findings = appendOnce(findings, check(plugin, stepBudget))
	}
	return findings
}

// appendOnce appends to findings each finding of checkFindings that findings does not hold yet.
func appendOnce(findings, checkFindings []Finding) []Finding {
	for _, checkFinding := range checkFindings {
		if !slices.Contains(findings, checkFinding) {
			findings = append(findings, checkFinding)
		}
	}
	return findings
}

// registerAnswer is what one Register answered: the plugin, nil when it answered none, and the id it calls itself.
type registerAnswer struct {
	plugin pluginkit.Plugin
	id     string
}

// newPlugin registers a new plugin from deps, answering it, or the finding of the first promise its Register broke.
func newPlugin[D any, P pluginkit.Plugin](
	registration pluginkit.Registration[D, P], deps D, stepBudget time.Duration,
) (pluginkit.Plugin, *Finding) {
	outcome := outcomeOf("Register", stepBudget, registerCall(registration.Register, deps))
	return outcome.answer.plugin, registerFindingOf(outcome, registration.ID)
}

// registerCall returns the call that registers a plugin from deps and reads the id that plugin calls itself.
func registerCall[D any, P pluginkit.Plugin](
	register func(D) (P, error), deps D,
) func(context.Context) (registerAnswer, error) {
	return func(context.Context) (registerAnswer, error) {
		plugin, err := register(deps)
		if err != nil {
			return registerAnswer{}, err
		}
		if anyvalue.IsNil(plugin) {
			return registerAnswer{}, nil
		}
		return registerAnswer{plugin: plugin, id: plugin.ID()}, nil
	}
}

// registerFindingOf returns the finding of the first promise a Register with outcome broke, or nil when it kept each.
func registerFindingOf(outcome callOutcome[registerAnswer], manifestID string) *Finding {
	switch {
	case outcome.isOverBudget:
		return &Finding{Rule: RuleRegisterTime, Problem: outcome.problem, Fix: fixRegisterTime}
	case outcome.problem != "":
		return &Finding{Rule: RuleRegister, Problem: outcome.problem, Fix: fixRegisterFailure}
	case outcome.answer.plugin == nil:
		return &Finding{Rule: RuleRegister, Problem: "Register answered no plugin", Fix: fixNoPlugin}
	case outcome.answer.id != manifestID:
		return &Finding{
			Rule:    RuleRegister,
			Problem: fmt.Sprintf("Register answered a plugin that calls itself %q, not %q", outcome.answer.id, manifestID),
			Fix:     fmt.Sprintf("Make ID return %q, the id in plugin.json.", manifestID),
		}
	default:
		return nil
	}
}

// noFindingsPastRegister is the part of the register check after Register, and answers no finding.
func noFindingsPastRegister(pluginkit.Plugin, time.Duration) []Finding {
	return nil
}

// routesBeforeStartFindings returns the finding of a Routes that breaks its promise before Start.
func routesBeforeStartFindings(plugin pluginkit.Plugin, stepBudget time.Duration) []Finding {
	provider, ok := plugin.(pluginkit.RouteProvider)
	if !ok {
		return nil
	}
	return findingsOf(RuleRoutesBeforeStart, fixRoutesBeforeStart, routesBeforeStartProblem(provider, stepBudget))
}

// publicPathsBeforeStartFindings returns the finding of a PublicPaths that breaks its promise before Start.
func publicPathsBeforeStartFindings(plugin pluginkit.Plugin, stepBudget time.Duration) []Finding {
	provider, ok := plugin.(pluginkit.PublicPathProvider)
	if !ok {
		return nil
	}
	return findingsOf(RuleRoutesBeforeStart, fixRoutesBeforeStart, publicPathsBeforeStartProblem(provider, stepBudget))
}

// routesBeforeStartProblem calls Routes before any Start and returns the promise it broke, or "".
func routesBeforeStartProblem(provider pluginkit.RouteProvider, stepBudget time.Duration) string {
	outcome := outcomeOf("Routes before Start", stepBudget, func(context.Context) (http.Handler, error) {
		return provider.Routes(), nil
	})
	if outcome.problem != "" {
		return outcome.problem
	}
	if anyvalue.IsNil(outcome.answer) {
		return "Routes before Start answered no handler"
	}
	return ""
}

// publicPathsBeforeStartProblem calls PublicPaths before any Start and returns the promise it broke, or "".
func publicPathsBeforeStartProblem(provider pluginkit.PublicPathProvider, stepBudget time.Duration) string {
	return outcomeOf("PublicPaths before Start", stepBudget, func(context.Context) ([]string, error) {
		return provider.PublicPaths(), nil
	}).problem
}

// stopWithoutStartFindings returns the finding of a Stop that breaks its promise on a plugin that never started.
func stopWithoutStartFindings(plugin pluginkit.Plugin, stepBudget time.Duration) []Finding {
	stopCall := lifecycleCall{name: "Stop before any Start", method: plugin.Stop}
	return findingsOf(RuleStopWithoutStart, fixStopWithoutStart, stopCall.problem(stepBudget))
}

// startStopAgainFindings starts, stops, starts and stops a plugin, returning the finding of the first call that fails.
func startStopAgainFindings(plugin pluginkit.Plugin, stepBudget time.Duration) []Finding {
	calls := []lifecycleCall{
		{name: "the first Start", method: plugin.Start},
		{name: "the first Stop", method: plugin.Stop},
		{name: "the second Start", method: plugin.Start},
		{name: "the second Stop", method: plugin.Stop},
	}
	return findingsOf(RuleStartStopAgain, fixStartStopAgain, firstProblemOf(calls, stepBudget))
}

// stopTwiceFindings starts a plugin and stops it twice, naming a failing Start or first Stop under start-stop-again.
func stopTwiceFindings(plugin pluginkit.Plugin, stepBudget time.Duration) []Finding {
	callsBeforeSecondStop := []lifecycleCall{
		{name: "the first Start", method: plugin.Start},
		{name: "the first Stop", method: plugin.Stop},
	}
	if problem := firstProblemOf(callsBeforeSecondStop, stepBudget); problem != "" {
		return findingsOf(RuleStartStopAgain, fixStartStopAgain, problem)
	}
	secondStop := lifecycleCall{name: "the second of two Stops", method: plugin.Stop}
	return findingsOf(RuleStopTwice, fixStopTwice, secondStop.problem(stepBudget))
}

// firstProblemOf makes calls in order until one breaks its promise, and returns that promise, or "" when none breaks.
func firstProblemOf(calls []lifecycleCall, stepBudget time.Duration) string {
	for _, call := range calls {
		if problem := call.problem(stepBudget); problem != "" {
			return problem
		}
	}
	return ""
}

// lifecycleCall is one Start or Stop a check makes, with the name its problem gives it.
type lifecycleCall struct {
	name   string
	method func(ctx context.Context) error
}

// problem calls the Start or Stop with a context that ends at stepBudget and returns the promise it broke, or "".
func (c lifecycleCall) problem(stepBudget time.Duration) string {
	return outcomeOf(c.name, stepBudget, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, c.method(ctx)
	}).problem
}

// findingsOf returns a finding under rule with fix for each problem that is not empty, in order.
func findingsOf(rule, fix string, problems ...string) []Finding {
	var findings []Finding
	for _, problem := range problems {
		if problem != "" {
			findings = append(findings, Finding{Rule: rule, Problem: problem, Fix: fix})
		}
	}
	return findings
}
