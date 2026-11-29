// SPDX-License-Identifier: Apache-2.0

package plugintest

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

// testBudget is the step budget the tests of one call hand outcomeOf.
const testBudget = 50 * time.Millisecond

// textPanicError is an error whose Error panics with the error's text.
type textPanicError string

// Error panics with the error's text.
func (e textPanicError) Error() string {
	panic(string(e))
}

// selfPanicError is an error whose Error panics with the error itself.
type selfPanicError struct{}

// Error panics with the error itself.
func (selfPanicError) Error() string {
	panic(selfPanicError{})
}

func TestOutcomeOfAnswersWhatACallReturnedWithinTheStepBudget(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		outcome := outcomeOf("the first Start", testBudget, func(context.Context) (int, error) {
			return 42, nil
		})

		if outcome != (callOutcome[int]{answer: 42}) {
			t.Errorf("outcome = %+v, want the answer 42 and no problem", outcome)
		}
	})
}

func TestOutcomeOfNamesTheErrorOrThePanicThatEndedACall(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		call func(context.Context) (int, error)
		want string
	}{
		"an error beside an answer": {
			func(context.Context) (int, error) { return 42, errors.New("no route table") },
			"the first Start answered the error: no route table",
		},
		"a panic": {
			func(context.Context) (int, error) { panic("boom") },
			"the first Start panicked: boom",
		},
		"a panic with an error": {
			func(context.Context) (int, error) { panic(errors.New("boom")) },
			"the first Start panicked: boom",
		},
		"a panic with nil": {
			func(context.Context) (int, error) { panic(nil) },
			"the first Start panicked: " + new(runtime.PanicNilError).Error(),
		},
		"an error whose text panics": {
			func(context.Context) (int, error) { return 0, textPanicError("bad text") },
			"the first Start panicked: bad text",
		},
		"a panic whose text panics too": {
			func(context.Context) (int, error) { panic(selfPanicError{}) },
			"the first Start panicked: plugintest.selfPanicError whose text panicked",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				outcome := outcomeOf("the first Start", testBudget, tc.call)

				if outcome != (callOutcome[int]{problem: tc.want}) {
					t.Errorf("outcome = %+v, want no answer and the problem %q", outcome, tc.want)
				}
			})
		})
	}
}

func TestOutcomeOfCutsACallThatDoesNotReturnWithinTheStepBudget(t *testing.T) {
	t.Parallel()

	tests := map[time.Duration]string{
		50 * time.Millisecond:   "the first Start did not return within 50ms",
		time.Second:             "the first Start did not return within 1s",
		1500 * time.Millisecond: "the first Start did not return within 1.5s",
	}
	for stepBudget, want := range tests {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				t.Cleanup(func() { close(release) })
				callTime := time.Now()

				outcome := outcomeOf("the first Start", stepBudget, func(context.Context) (int, error) {
					<-release
					return 42, nil
				})

				if waitTime := time.Since(callTime); waitTime != stepBudget {
					t.Errorf("outcomeOf waited %v, want the step budget %v", waitTime, stepBudget)
				}
				if outcome != (callOutcome[int]{problem: want, isOverBudget: true}) {
					t.Errorf("outcome = %+v, want no answer, the problem %q and the budget passed", outcome, want)
				}
			})
		})
	}
}
