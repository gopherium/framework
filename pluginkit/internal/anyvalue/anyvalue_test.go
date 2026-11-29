// SPDX-License-Identifier: Apache-2.0

package anyvalue_test

import (
	"errors"
	"testing"

	"github.com/gopherium/framework/pluginkit/internal/anyvalue"
)

// selfPanicError is an error whose Error panics with the error itself.
type selfPanicError struct{}

// Error panics with the error itself.
func (selfPanicError) Error() string {
	panic(selfPanicError{})
}

func TestIsNilAnswersTrueForAValueThatHoldsNothing(t *testing.T) {
	t.Parallel()

	var nilPointer *int
	var nilError error
	tests := map[string]any{
		"a nil interface": nilError,
		"a nil pointer":   nilPointer,
		"a nil map":       map[string]int(nil),
		"a nil slice":     []int(nil),
		"a nil channel":   (chan int)(nil),
		"a nil function":  (func())(nil),
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if !anyvalue.IsNil(value) {
				t.Errorf("IsNil(%#v) = false, want true", value)
			}
		})
	}
}

func TestIsNilAnswersFalseForAValueThatHoldsSomething(t *testing.T) {
	t.Parallel()

	count := 1
	tests := map[string]any{
		"a pointer":  &count,
		"a map":      map[string]int{},
		"a slice":    []int{},
		"a channel":  make(chan int),
		"a function": func() {},
		"a struct":   struct{}{},
		"a zero":     0,
		"an error":   errors.New("no database"),
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if anyvalue.IsNil(value) {
				t.Errorf("IsNil(%#v) = true, want false", value)
			}
		})
	}
}

func TestTextAnswersWhatFmtPrints(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		value any
		want  string
	}{
		"a string": {"boom", "boom"},
		"an error": {errors.New("no database"), "no database"},
		"a number": {42, "42"},
		"nil":      {nil, "<nil>"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := anyvalue.Text(tc.value); got != tc.want {
				t.Errorf("Text(%#v) = %q, want %q", tc.value, got, tc.want)
			}
		})
	}
}

func TestTextAnswersTheTypeOfAValueWhoseTextPanics(t *testing.T) {
	t.Parallel()

	if got, want := anyvalue.Text(selfPanicError{}), "anyvalue_test.selfPanicError whose text panicked"; got != want {
		t.Errorf("Text(selfPanicError{}) = %q, want %q", got, want)
	}
}
