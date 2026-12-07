// Package fault matches error causes supplied by replaceable dependencies.
package fault

import "errors"

// Is keeps errors.Is semantics for wrapped and joined errors. An external
// matcher that panics cannot turn a rejected operation into a handler panic.
func Is(err, target error) (matched bool) {
	defer func() {
		if recover() != nil {
			matched = false
		}
	}()
	return errors.Is(err, target)
}

// As obtains a typed cause without formatting the error. An external As or
// Unwrap method may panic even after assigning its destination.
func As[T error](err error) (value T, matched bool) {
	defer func() {
		if recover() != nil {
			var zero T
			value, matched = zero, false
		}
	}()
	return errors.AsType[T](err)
}
