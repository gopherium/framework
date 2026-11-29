// SPDX-License-Identifier: Apache-2.0

// Package anyvalue answers whether a value of any type holds nothing and the text it prints as.
package anyvalue

import (
	"fmt"
	"reflect"
)

// IsNil reports whether value holds nothing: a nil interface, pointer, map, slice, channel or function.
func IsNil(value any) bool {
	reflectValue := reflect.ValueOf(value)
	switch reflectValue.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Chan, reflect.Func:
		return reflectValue.IsNil()
	default:
		return false
	}
}

// Text returns value as fmt.Sprint prints it, or its type when printing it panics.
func Text(value any) (text string) {
	defer func() {
		if recover() != nil {
			text = fmt.Sprintf("%T whose text panicked", value)
		}
	}()
	return fmt.Sprint(value)
}
