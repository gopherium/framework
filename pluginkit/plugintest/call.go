// SPDX-License-Identifier: Apache-2.0

package plugintest

import (
	"context"
	"time"

	"github.com/gopherium/framework/pluginkit/internal/anyvalue"
)

// callOutcome is how one call of plugin code ended: what it answered, or the problem that ended it.
type callOutcome[T any] struct {
	// answer is what the call returned beside a nil error, and its zero value after a problem.
	answer T
	// problem says how the call broke its promise, and is empty when it returned nil within the step budget.
	problem string
	// isOverBudget reports whether the call did not return within the step budget.
	isOverBudget bool
}

// outcomeOf runs call in a goroutine of its own with a context that ends at stepBudget, naming it name in a problem.
func outcomeOf[T any](name string, stepBudget time.Duration, call func(context.Context) (T, error)) callOutcome[T] {
	ctx, cancel := context.WithTimeout(context.Background(), stepBudget)
	defer cancel()
	overBudgetOutcome := callOutcome[T]{
		problem: name + " did not return within " + stepBudget.String(), isOverBudget: true,
	}
	outcomes := make(chan callOutcome[T], 1)
	go func() {
		outcomes <- outcomeAtReturn(ctx, outcomeWithRecover(ctx, name, call), overBudgetOutcome)
	}()
	select {
	case outcome := <-outcomes:
		return outcome
	case <-ctx.Done():
		return outcomeAtDeadline(outcomes, overBudgetOutcome)
	}
}

// outcomeAtReturn returns outcome, or overBudgetOutcome when ctx ended before the call that gave outcome returned.
func outcomeAtReturn[T any](ctx context.Context, outcome, overBudgetOutcome callOutcome[T]) callOutcome[T] {
	if ctx.Err() != nil {
		return overBudgetOutcome
	}
	return outcome
}

// outcomeAtDeadline returns the outcome the call already sent on outcomes, or overBudgetOutcome when it sent none.
func outcomeAtDeadline[T any](outcomes <-chan callOutcome[T], overBudgetOutcome callOutcome[T]) callOutcome[T] {
	select {
	case outcome := <-outcomes:
		return outcome
	default:
		return overBudgetOutcome
	}
}

// outcomeWithRecover makes call with ctx inside a recover and returns its answer, or the problem of its error or panic.
func outcomeWithRecover[T any](
	ctx context.Context, name string, call func(context.Context) (T, error),
) (outcome callOutcome[T]) {
	defer func() {
		if value := recover(); value != nil {
			outcome = callOutcome[T]{problem: name + " panicked: " + anyvalue.Text(value)}
		}
	}()
	answer, err := call(ctx)
	if err != nil {
		return callOutcome[T]{problem: name + " answered the error: " + err.Error()}
	}
	return callOutcome[T]{answer: answer}
}
